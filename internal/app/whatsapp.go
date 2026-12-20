package app

import (
	"context"
	"encoding/hex"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/Infinite-Locus-Product/wiab-be/internal/app/port"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

// Bot reply keys. The copy itself lives in content/wabot; a key per phase, plus one for numbers outside India.
const (
	WAReplyComingSoon = "coming_soon_reply"
	WAReplyLive       = "live_reply"
	WAReplyOver       = "over_reply"
	WAReplyNonIndian  = "non_indian_reply"
)

// waReplyByPhase picks the bot reply for a phase; a new phase is one entry here and one in the copy.
var waReplyByPhase = map[domain.WAPhase]string{
	domain.WAPhaseComingSoon: WAReplyComingSoon,
	domain.WAPhaseLive:       WAReplyLive,
	domain.WAPhaseOver:       WAReplyOver,
}

// Fixed analytics tags. The site reads the login token from the path and keeps the query for analytics.
const (
	waSiteLinkUTM  = "utm_source=whatsapp&utm_medium=bot"
	waLoginLinkUTM = "utm_source=whatsapp&utm_medium=bot&utm_campaign=wiab&utm_content=sso_success"
)

type WhatsAppConfig struct {
	SiteURL string // no trailing slash
	Window  domain.CampaignWindow
	// StoreContacts off: nothing about a contact is stored and every Indian number is "new" (a privacy switch without a deploy).
	StoreContacts bool
}

// WhatsAppService answers the Infobip WhatsApp journey: the bot reply, who the sender is, and Participate Now links
// that sign the user in on the site. It never sends messages itself; Infobip does.
type WhatsAppService struct {
	store    port.Store
	contacts port.WAContactStore
	links    port.LoginLinkStore
	copy     port.WABotCopy
	secrets  port.Secrets
	clock    port.Clock
	cfg      WhatsAppConfig
}

func NewWhatsAppService(store port.Store, contacts port.WAContactStore, links port.LoginLinkStore, copy port.WABotCopy,
	secrets port.Secrets, clock port.Clock, cfg WhatsAppConfig) *WhatsAppService {
	cfg.SiteURL = strings.TrimRight(cfg.SiteURL, "/")
	return &WhatsAppService{store: store, contacts: contacts, links: links, copy: copy, secrets: secrets, clock: clock, cfg: cfg}
}

// ---- WACampaign/Entry: the bot's reply

type WAReplyRequest struct {
	Mobile, Message, Language string
}

type WAReply struct {
	Phase        domain.WAPhase
	MessageKey   string
	Send         bool // false when the message is switched off in the copy
	Text         string
	ImageURL     string
	Link         string
	SourceID     string
	IndianNumber bool
	LaunchAt     time.Time
}

// Reply is the approved message for the current phase, with the site link carrying the message's source ID.
// Read-only: it stores nothing about the sender.
func (s *WhatsAppService) Reply(_ context.Context, req WAReplyRequest) WAReply {
	lang, ok := domain.ParseWALanguage(req.Language)
	if !ok {
		lang = domain.WALangEnglish
	}
	_, indian := domain.IndianWAMobile(req.Mobile)
	r := WAReply{
		Phase: s.cfg.Window.PhaseAt(s.clock.Now()), SourceID: domain.ExtractSourceID(req.Message),
		IndianNumber: indian, LaunchAt: s.cfg.Window.Start,
	}
	if !indian {
		r.MessageKey = WAReplyNonIndian
		text, _, enabled := s.copy.Reply(r.MessageKey, lang)
		r.Text, r.Send = s.fill(text, ""), enabled
		return r
	}
	r.MessageKey = waReplyByPhase[r.Phase]
	r.Link = s.siteLink(r.SourceID)
	text, image, enabled := s.copy.Reply(r.MessageKey, lang)
	r.Text, r.ImageURL, r.Send = s.fill(text, r.Link), image, enabled
	return r
}

// fill replaces {link} and {launch_date} in one pass, so copy or a source ID can't inject another placeholder.
func (s *WhatsAppService) fill(text, link string) string {
	return strings.NewReplacer("{link}", link, "{launch_date}", s.cfg.Window.Start.Format("2 Jan 2006")).Replace(text)
}

// siteLink keeps src first so it stays readable in the WhatsApp preview.
func (s *WhatsAppService) siteLink(sourceID string) string {
	return s.cfg.SiteURL + "/?src=" + url.QueryEscape(sourceID) + "&" + waSiteLinkUTM
}

// ---- wiab/wa/entry: who is this sender?

type WAContactRequest struct {
	Mobile, WAName, Message string
	Ad                      domain.WAAd
}

type WAContactResult struct {
	Status   domain.WAStatus
	Link     string // the plain site link; never a login link (this API takes the shared key)
	SourceID string
}

// Contact classifies an inbound message's sender and records the contact. On a store failure it still answers
// "new" with the link, and returns the error for the caller to log: a welcome beats silence in the chat.
func (s *WhatsAppService) Contact(ctx context.Context, req WAContactRequest) (WAContactResult, error) {
	r := WAContactResult{SourceID: domain.ExtractSourceID(req.Message)}
	mobile, indian := domain.IndianWAMobile(req.Mobile)
	if !indian {
		r.Status = domain.WAStatusNonIndian
		return r, nil
	}
	r.Link, r.Status = s.siteLink(r.SourceID), domain.WAStatusNew

	if s.cfg.StoreContacts {
		now := s.clock.Now()
		isNew, err := s.contacts.Touch(ctx, domain.WAContact{
			Mobile: mobile, WAName: domain.CleanWAName(req.WAName), FirstSourceID: r.SourceID, LastSourceID: r.SourceID,
			LastAd: req.Ad, Messages: 1, FirstSeenAt: now, LastSeenAt: now,
		})
		if err != nil {
			return r, err
		}
		if !isNew {
			r.Status = domain.WAStatusRepeat
		}
	}

	user, err := s.store.Repos().Users.FindByMobile(ctx, mobile)
	if err != nil {
		return r, err
	}
	if user != nil {
		r.Status = domain.WAStatusRegistered
	}
	return r, nil
}

// ---- wiab/wa/register and wiab/wa/link: Participate Now

type WARegisterRequest struct {
	Mobile, WAName, Language, Message string
	Consent                           bool
	Ad                                domain.WAAd
}

type WAAccountResult struct {
	Status domain.WAStatus
	Link   string // the one-time Participate Now link when registered
}

// Register creates the account for a WhatsApp user who said yes to consent (18+ and terms), or reuses the existing
// one, and returns a fresh Participate Now link that signs them straight in.
func (s *WhatsAppService) Register(ctx context.Context, req WARegisterRequest) (WAAccountResult, error) {
	if err := s.requireLive(); err != nil {
		return WAAccountResult{}, err
	}
	mobile, indian := domain.IndianWAMobile(req.Mobile)
	if !indian {
		return WAAccountResult{Status: domain.WAStatusNonIndian}, nil
	}
	if !req.Consent {
		return WAAccountResult{}, domain.Validation(domain.CodeConsentRequired, "consent must be true")
	}
	if _, ok := domain.ParseWALanguage(req.Language); !ok {
		return WAAccountResult{}, domain.Validation(domain.CodeInvalidLanguage, "language must be en or hi")
	}

	now := s.clock.Now()
	users := s.store.Repos().Users
	user, created, err := users.GetOrCreate(ctx, mobile, now)
	if err != nil {
		return WAAccountResult{}, err
	}
	if err := user.EnsureActive(); err != nil {
		return WAAccountResult{}, err
	}
	// As in TU x RJM, WhatsApp sign-up is complete: the link signs the user straight in, with no sign-up screen.
	if user.CompleteFromWhatsApp(s.waName(ctx, mobile, req.WAName), now) {
		if err := users.Save(ctx, user); err != nil {
			return WAAccountResult{}, err
		}
	}
	slog.InfoContext(ctx, "whatsapp register", "created", created, "source_id", domain.ExtractSourceID(req.Message),
		"has_ad", req.Ad.Present())
	return s.issueLink(ctx, user.ID)
}

// Link mints a fresh Participate Now link for a registered number, or answers "new" (no link) when there is no account.
func (s *WhatsAppService) Link(ctx context.Context, rawMobile string) (WAAccountResult, error) {
	if err := s.requireLive(domain.WAPhaseOver); err != nil {
		return WAAccountResult{}, err
	}
	mobile, indian := domain.IndianWAMobile(rawMobile)
	if !indian {
		return WAAccountResult{Status: domain.WAStatusNonIndian}, nil
	}
	user, err := s.store.Repos().Users.FindByMobile(ctx, mobile)
	if err != nil {
		return WAAccountResult{}, err
	}
	if user == nil {
		return WAAccountResult{Status: domain.WAStatusNew}, nil
	}
	if err := user.EnsureActive(); err != nil {
		return WAAccountResult{}, err
	}
	return s.issueLink(ctx, user.ID)
}

// requireLive refuses account calls outside the live phase (and any extra phases allowed, e.g. over for links to wins).
func (s *WhatsAppService) requireLive(also ...domain.WAPhase) error {
	phase := s.cfg.Window.PhaseAt(s.clock.Now())
	if phase == domain.WAPhaseLive {
		return nil
	}
	for _, p := range also {
		if phase == p {
			return nil
		}
	}
	return domain.Forbidden(domain.CodePhaseNotLive, "the campaign is not live")
}

// waName is the register call's WhatsApp name, else the one the contact came in with; "" when neither is usable.
// A failed lookup only loses the name.
func (s *WhatsAppService) waName(ctx context.Context, mobile domain.Mobile, given string) string {
	if name := domain.CleanWAName(given); name != "" {
		return name
	}
	c, err := s.contacts.Find(ctx, mobile)
	if err != nil {
		slog.WarnContext(ctx, "could not read the contact's WhatsApp name", "error", err)
		return ""
	}
	if c == nil {
		return ""
	}
	return c.WAName
}

// issueLink stores a single-use token (only its hash) and returns the Participate Now link: /login/<token>.
// The token is a path segment because WhatsApp template buttons reject "#".
func (s *WhatsAppService) issueLink(ctx context.Context, userID string) (WAAccountResult, error) {
	raw, err := s.secrets.Bytes(domain.LoginLinkTokenBytes)
	if err != nil {
		return WAAccountResult{}, domain.Internal("could not create login link", err)
	}
	token := hex.EncodeToString(raw)
	now := s.clock.Now()
	if err := s.links.Create(ctx, domain.LoginLink{
		TokenHash: s.secrets.Hash(token), UserID: userID, ExpiresAt: now.Add(domain.LoginLinkTTL), CreatedAt: now,
	}); err != nil {
		return WAAccountResult{}, err
	}
	return WAAccountResult{Status: domain.WAStatusRegistered, Link: s.cfg.SiteURL + "/login/" + token + "?" + waLoginLinkUTM}, nil
}
