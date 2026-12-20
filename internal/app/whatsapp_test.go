package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Infinite-Locus-Product/wiab-be/internal/app/port"
	"github.com/Infinite-Locus-Product/wiab-be/internal/content/wabot"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

// ---- fakes for the WhatsApp ports

type memContacts struct {
	mu      sync.Mutex
	byPhone map[domain.Mobile]domain.WAContact
	fail    error
}

func (m *memContacts) Touch(_ context.Context, c domain.WAContact) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return false, m.fail
	}
	old, seen := m.byPhone[c.Mobile]
	if seen {
		c.FirstSourceID, c.Messages, c.FirstSeenAt = old.FirstSourceID, old.Messages+1, old.FirstSeenAt
		if c.WAName == "" {
			c.WAName = old.WAName
		}
	}
	m.byPhone[c.Mobile] = c
	return !seen, nil
}

func (m *memContacts) Find(_ context.Context, mobile domain.Mobile) (*domain.WAContact, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.byPhone[mobile]
	if !ok {
		return nil, nil
	}
	return &c, nil
}

type memLinks struct {
	mu    sync.Mutex
	links map[string]domain.LoginLink
	used  map[string]bool
}

func (m *memLinks) Create(_ context.Context, l domain.LoginLink) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.links[l.TokenHash] = l
	return nil
}

func (m *memLinks) Consume(_ context.Context, hash string, now time.Time) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.links[hash]
	if !ok || m.used[hash] || !now.Before(l.ExpiresAt) {
		return "", nil
	}
	m.used[hash] = true
	return l.UserID, nil
}

type testSecrets struct{ n byte }

func (s *testSecrets) Random(n int) (string, error) {
	b, _ := s.Bytes(n)
	return hex.EncodeToString(b), nil
}

func (s *testSecrets) Bytes(n int) ([]byte, error) {
	s.n++
	b := make([]byte, n)
	for i := range b {
		b[i] = s.n
	}
	return b, nil
}

func (*testSecrets) Hash(v string) string {
	sum := sha256.Sum256([]byte(v))
	return hex.EncodeToString(sum[:])
}

// authStore adds refresh tokens to the in-memory store, so a login link can issue a full session.
type authStore struct {
	*memStore
	refresh *memRefresh
}

func (s authStore) Repos() port.Repositories {
	r := s.memStore.Repos()
	r.RefreshTokens = s.refresh
	return r
}

type memRefresh struct {
	mu     sync.Mutex
	tokens []port.RefreshToken
}

func (m *memRefresh) Create(_ context.Context, t *port.RefreshToken) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tokens = append(m.tokens, *t)
	return nil
}
func (*memRefresh) GetByHash(context.Context, string) (*port.RefreshToken, error) { return nil, nil }
func (*memRefresh) Revoke(context.Context, string, time.Time) error               { return nil }
func (*memRefresh) RevokeAllForUser(context.Context, string, time.Time) error     { return nil }

type fakeTokens struct{}

func (fakeTokens) Issue(subject string, _ port.TokenKind, _ time.Duration) (string, error) {
	return "access-" + subject, nil
}
func (fakeTokens) Parse(string) (port.Claims, error) { return port.Claims{}, nil }

// ---- harness

var waCampaignStart = time.Date(2026, 12, 20, 0, 0, 0, 0, domain.IST)

type waHarness struct {
	store    authStore
	contacts *memContacts
	links    *memLinks
	clock    *fakeClock
	secrets  *testSecrets
	svc      *WhatsAppService
}

func newWAHarness(t *testing.T, now time.Time, storeContacts bool) *waHarness {
	t.Helper()
	h := &waHarness{
		store: authStore{memStore: newMemStore(), refresh: &memRefresh{}}, contacts: &memContacts{byPhone: map[domain.Mobile]domain.WAContact{}},
		links: &memLinks{links: map[string]domain.LoginLink{}, used: map[string]bool{}}, clock: &fakeClock{now: now},
		secrets: &testSecrets{},
	}
	h.svc = NewWhatsAppService(h.store, h.contacts, h.links, wabot.Default(), h.secrets, h.clock, WhatsAppConfig{
		SiteURL: "https://wiab.example/", Window: domain.CampaignWindow{Start: waCampaignStart}, StoreContacts: storeContacts,
	})
	return h
}

func (h *waHarness) addUser(t *testing.T, u domain.User) {
	t.Helper()
	if err := h.store.Repos().Users.Save(context.Background(), &u); err != nil {
		t.Fatal(err)
	}
}

func (h *waHarness) auth() *AuthService {
	return NewAuthService(h.store, nil, fakeTokens{}, h.secrets, nil, h.clock, &seqIDs{},
		AuthConfig{AccessTTL: time.Hour, RefreshTTL: 24 * time.Hour}, WithLoginLinks(h.links))
}

func tokenOf(t *testing.T, link string) string {
	t.Helper()
	_, after, ok := strings.Cut(link, "/login/")
	if !ok {
		t.Fatalf("not a login link: %q", link)
	}
	token, query, _ := strings.Cut(after, "?")
	if !strings.Contains(query, "utm_content=sso_success") {
		t.Errorf("link lacks the UTM tags: %q", link)
	}
	return token
}

var live = waCampaignStart.Add(48 * time.Hour)

// ---- Reply (WACampaign/Entry)

func TestWhatsAppReplyByPhase(t *testing.T) {
	cases := []struct {
		name    string
		now     time.Time
		mobile  string
		wantKey string
		link    bool
	}{
		{"coming soon", waCampaignStart.Add(-time.Hour), "919876543210", WAReplyComingSoon, true},
		{"live", live, "919876543210", WAReplyLive, true},
		{"non-Indian", live, "14155550123", WAReplyNonIndian, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newWAHarness(t, tc.now, true)
			r := h.svc.Reply(context.Background(), WAReplyRequest{Mobile: tc.mobile, Message: "Hi [WIAB-Q1]", Language: "fr"})
			if r.MessageKey != tc.wantKey || !r.Send || r.Text == "" {
				t.Fatalf("reply = %+v", r)
			}
			if tc.link {
				want := "https://wiab.example/?src=WIAB-Q1&utm_source=whatsapp&utm_medium=bot"
				if r.Link != want || !strings.Contains(r.Text, want) {
					t.Errorf("link = %q, text = %q; want %q in both", r.Link, r.Text, want)
				}
			} else if r.Link != "" || r.IndianNumber {
				t.Errorf("non-Indian reply carries a link: %+v", r)
			}
			if strings.Contains(r.Text, "{") {
				t.Errorf("unfilled placeholder in %q", r.Text)
			}
		})
	}
}

// ---- Contact (wiab/wa/entry)

func TestWhatsAppContactStatuses(t *testing.T) {
	h := newWAHarness(t, live, true)
	ctx := context.Background()
	req := WAContactRequest{Mobile: "919876543210", WAName: "Riya", Message: "Hi [WIAB-Q1]"}

	first, err := h.svc.Contact(ctx, req)
	if err != nil || first.Status != domain.WAStatusNew || first.SourceID != "WIAB-Q1" || first.Link == "" {
		t.Fatalf("first message = %+v, %v; want new with a link", first, err)
	}
	again, _ := h.svc.Contact(ctx, req)
	if again.Status != domain.WAStatusRepeat {
		t.Fatalf("second message status = %s, want repeat", again.Status)
	}
	h.addUser(t, domain.User{ID: "u1", Mobile: "9876543210", Status: domain.UserActive})
	registered, _ := h.svc.Contact(ctx, req)
	if registered.Status != domain.WAStatusRegistered || strings.Contains(registered.Link, "/login/") {
		t.Fatalf("registered = %+v; want registered with the plain site link", registered)
	}
	foreign, _ := h.svc.Contact(ctx, WAContactRequest{Mobile: "447700900123"})
	if foreign.Status != domain.WAStatusNonIndian || foreign.Link != "" {
		t.Fatalf("foreign = %+v", foreign)
	}
	if _, stored := h.contacts.byPhone["447700900123"]; stored {
		t.Error("a non-Indian number was stored")
	}
}

func TestWhatsAppContactStoreFailureStillWelcomes(t *testing.T) {
	h := newWAHarness(t, live, true)
	h.contacts.fail = errors.New("db down")
	r, err := h.svc.Contact(context.Background(), WAContactRequest{Mobile: "919876543210"})
	if err == nil || r.Status != domain.WAStatusNew || r.Link == "" {
		t.Fatalf("got %+v, %v; want new with link and the error", r, err)
	}
}

func TestWhatsAppContactStoreOff(t *testing.T) {
	h := newWAHarness(t, live, false)
	for range 2 {
		r, _ := h.svc.Contact(context.Background(), WAContactRequest{Mobile: "919876543210"})
		if r.Status != domain.WAStatusNew {
			t.Fatalf("status = %s, want new every time with the store off", r.Status)
		}
	}
	if len(h.contacts.byPhone) != 0 {
		t.Error("contact stored with the store off")
	}
}

// ---- Register / Link and the site's login-link exchange (the SSO flow)

func TestWhatsAppRegisterThenSignIn(t *testing.T) {
	h := newWAHarness(t, live, true)
	ctx := context.Background()
	_, _ = h.svc.Contact(ctx, WAContactRequest{Mobile: "919876543210", WAName: "Riya Sharma"})

	r, err := h.svc.Register(ctx, WARegisterRequest{Mobile: "+91 98765 43210", Consent: true, Language: "en"})
	if err != nil || r.Status != domain.WAStatusRegistered {
		t.Fatalf("register = %+v, %v", r, err)
	}
	if !strings.HasPrefix(r.Link, "https://wiab.example/login/") {
		t.Fatalf("link = %q", r.Link)
	}
	user, _ := h.store.Repos().Users.FindByMobile(ctx, "9876543210")
	if user == nil || user.Name != "Riya Sharma" || user.TermsAcceptedAt == nil || !user.ProfileCompleted ||
		user.Avatar != domain.WADefaultAvatar {
		t.Fatalf("user = %+v; want the contact's name, terms accepted, default avatar, sign-up complete", user)
	}

	auth := h.auth()
	token := tokenOf(t, r.Link)
	session, err := auth.LoginWithLink(ctx, token)
	if err != nil || session.User.ID != user.ID || session.IsNewUser || session.RefreshToken == "" {
		t.Fatalf("login with link = %+v, %v", session, err)
	}
	if _, err := auth.LoginWithLink(ctx, token); domain.AsError(err).Code != domain.CodeLinkInvalid {
		t.Fatalf("second use: err = %v, want %s", err, domain.CodeLinkInvalid)
	}
}

func TestWhatsAppLinkExpires(t *testing.T) {
	h := newWAHarness(t, live, true)
	h.addUser(t, domain.User{ID: "u1", Mobile: "9876543210", Name: "Kept Name", Status: domain.UserActive})
	r, err := h.svc.Link(context.Background(), "919876543210")
	if err != nil || r.Status != domain.WAStatusRegistered {
		t.Fatalf("link = %+v, %v", r, err)
	}
	h.clock.advance(domain.LoginLinkTTL)
	if _, err := h.auth().LoginWithLink(context.Background(), tokenOf(t, r.Link)); domain.AsError(err).Code != domain.CodeLinkInvalid {
		t.Fatalf("expired link: err = %v", err)
	}
}

func TestWhatsAppRegisterKeepsExistingName(t *testing.T) {
	h := newWAHarness(t, live, true)
	h.addUser(t, domain.User{ID: "u1", Mobile: "9876543210", Name: "Kept Name", Status: domain.UserActive})
	if _, err := h.svc.Register(context.Background(), WARegisterRequest{Mobile: "919876543210", Consent: true, WAName: "Other"}); err != nil {
		t.Fatal(err)
	}
	u, _ := h.store.Repos().Users.GetByID(context.Background(), "u1")
	if u.Name != "Kept Name" {
		t.Errorf("name = %q, want the existing one kept", u.Name)
	}
}

func TestWhatsAppAccountRefusals(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name string
		now  time.Time
		call func(s *WhatsAppService) (WAAccountResult, error)
		code domain.Code
		want domain.WAStatus
	}{
		{"no consent", live, func(s *WhatsAppService) (WAAccountResult, error) {
			return s.Register(ctx, WARegisterRequest{Mobile: "919876543210"})
		}, domain.CodeConsentRequired, ""},
		{"bad language", live, func(s *WhatsAppService) (WAAccountResult, error) {
			return s.Register(ctx, WARegisterRequest{Mobile: "919876543210", Consent: true, Language: "fr"})
		}, domain.CodeInvalidLanguage, ""},
		{"register before launch", waCampaignStart.Add(-time.Hour), func(s *WhatsAppService) (WAAccountResult, error) {
			return s.Register(ctx, WARegisterRequest{Mobile: "919876543210", Consent: true})
		}, domain.CodePhaseNotLive, ""},
		{"link before launch", waCampaignStart.Add(-time.Hour), func(s *WhatsAppService) (WAAccountResult, error) {
			return s.Link(ctx, "919876543210")
		}, domain.CodePhaseNotLive, ""},
		{"register non-Indian", live, func(s *WhatsAppService) (WAAccountResult, error) {
			return s.Register(ctx, WARegisterRequest{Mobile: "14155550123", Consent: true})
		}, "", domain.WAStatusNonIndian},
		{"link unknown number", live, func(s *WhatsAppService) (WAAccountResult, error) {
			return s.Link(ctx, "919876543210")
		}, "", domain.WAStatusNew},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newWAHarness(t, tc.now, true)
			r, err := tc.call(h.svc)
			if tc.code != "" {
				if domain.AsError(err).Code != tc.code {
					t.Fatalf("err = %v, want %s", err, tc.code)
				}
				return
			}
			if err != nil || r.Status != tc.want || r.Link != "" {
				t.Fatalf("got %+v, %v; want %s without a link", r, err, tc.want)
			}
		})
	}
}

func TestWhatsAppBlockedUserGetsNoLink(t *testing.T) {
	h := newWAHarness(t, live, true)
	h.addUser(t, domain.User{ID: "u1", Mobile: "9876543210", Status: domain.UserBlocked})
	if _, err := h.svc.Link(context.Background(), "919876543210"); domain.AsError(err).Code != domain.CodeAccountBlocked {
		t.Fatalf("err = %v, want blocked", err)
	}
}
