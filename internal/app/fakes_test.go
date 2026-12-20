package app

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/Infinite-Locus-Product/wiab-be/internal/app/port"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

// memData is an in-memory database. Values, not pointers, so a transaction can work on a copy and be rolled back.
type memData struct {
	users     map[string]domain.User
	referrals map[string]domain.Referral
	codes     map[string]domain.InviteCode // user ID -> code
	fails     []inviteFail
	points    []domain.PointsEntry
	balances  map[string]int
	boards    map[domain.DayRange][]domain.LeaderboardEntry // leaderboard top, by the exact days asked for
	awards    map[string]domain.Award
}

type inviteFail struct{ userID, day string }

func (d *memData) clone() *memData {
	return &memData{
		users: maps.Clone(d.users), referrals: maps.Clone(d.referrals), codes: maps.Clone(d.codes),
		fails: slices.Clone(d.fails), points: slices.Clone(d.points), balances: maps.Clone(d.balances),
		boards: maps.Clone(d.boards), awards: maps.Clone(d.awards),
	}
}

// memStore is a port.Store whose Atomic commits on success and rolls back on error, like the real one.
type memStore struct {
	mu   sync.Mutex
	data *memData
}

func newMemStore() *memStore {
	return &memStore{data: &memData{users: map[string]domain.User{}, referrals: map[string]domain.Referral{},
		codes: map[string]domain.InviteCode{}, balances: map[string]int{}, boards: map[domain.DayRange][]domain.LeaderboardEntry{},
		awards: map[string]domain.Award{}}}
}

func (s *memStore) Repos() port.Repositories { return reposFor(&memTx{store: s}) }

func (s *memStore) Atomic(_ context.Context, fn func(r port.Repositories) error) error {
	s.mu.Lock()
	work := s.data.clone()
	s.mu.Unlock()
	if err := fn(reposFor(&memTx{data: work})); err != nil {
		return err
	}
	s.mu.Lock()
	s.data = work
	s.mu.Unlock()
	return nil
}

// memTx reads and writes either a transaction's copy or, outside one, the committed data under the store's lock.
type memTx struct {
	store *memStore
	data  *memData
}

func (t *memTx) do(fn func(d *memData) error) error {
	if t.data != nil {
		return fn(t.data)
	}
	t.store.mu.Lock()
	defer t.store.mu.Unlock()
	return fn(t.store.data)
}

func reposFor(t *memTx) port.Repositories {
	return port.Repositories{Users: memUsers{t}, Referrals: memReferrals{t}, InviteCodes: memCodes{t},
		InviteFails: memFails{t}, Points: memPoints{t}, Leaderboard: memBoards{t}, Awards: memAwards{t}}
}

// ---- leaderboard

type memBoards struct{ t *memTx }

func (r memBoards) Top(_ context.Context, days domain.DayRange, limit int) ([]domain.LeaderboardEntry, error) {
	var out []domain.LeaderboardEntry
	err := r.t.do(func(d *memData) error {
		top := d.boards[days]
		out = slices.Clone(top[:min(limit, len(top))])
		return nil
	})
	return out, err
}

func (r memBoards) RankOf(_ context.Context, days domain.DayRange, userID string) (int, int, error) {
	rank, best := 0, 0
	err := r.t.do(func(d *memData) error {
		for _, e := range d.boards[days] {
			if e.UserID == userID {
				rank, best = e.Rank, e.BestScore
			}
		}
		return nil
	})
	return rank, best, err
}

// ---- users

type memUsers struct{ t *memTx }

func (r memUsers) GetByID(_ context.Context, id string) (*domain.User, error) {
	var out *domain.User
	err := r.t.do(func(d *memData) error {
		u, ok := d.users[id]
		if !ok {
			return domain.NotFound("user")
		}
		out = &u
		return nil
	})
	return out, err
}

func (r memUsers) GetOrCreate(_ context.Context, m domain.Mobile, now time.Time) (*domain.User, bool, error) {
	var out *domain.User
	created := false
	err := r.t.do(func(d *memData) error {
		for _, u := range d.users {
			if u.Mobile == m {
				out = &u
				return nil
			}
		}
		u := domain.User{ID: "user-" + string(m), Mobile: m, Status: domain.UserActive, CreatedAt: now, UpdatedAt: now}
		d.users[u.ID] = u
		out, created = &u, true
		return nil
	})
	return out, created, err
}

func (r memUsers) FindByMobile(_ context.Context, m domain.Mobile) (*domain.User, error) {
	var out *domain.User
	err := r.t.do(func(d *memData) error {
		for _, u := range d.users {
			if u.Mobile == m {
				out = &u
			}
		}
		return nil
	})
	return out, err
}

func (r memUsers) EmailTaken(context.Context, string, string) (bool, error) { return false, nil }

func (r memUsers) Save(_ context.Context, u *domain.User) error {
	return r.t.do(func(d *memData) error { d.users[u.ID] = *u; return nil })
}

// ---- referrals

type memReferrals struct{ t *memTx }

func (r memReferrals) Create(_ context.Context, ref *domain.Referral) error {
	return r.t.do(func(d *memData) error {
		for _, x := range d.referrals {
			if x.Mobile == ref.Mobile {
				return domain.ErrReferAlreadyReferred
			}
		}
		d.referrals[ref.ID] = *ref
		return nil
	})
}

func (r memReferrals) GetForUpdate(_ context.Context, id, referrerID string) (*domain.Referral, error) {
	var out *domain.Referral
	err := r.t.do(func(d *memData) error {
		x, ok := d.referrals[id]
		if !ok || x.ReferrerID != referrerID {
			return domain.ErrReferralNotFound
		}
		out = &x
		return nil
	})
	return out, err
}

func (r memReferrals) FindByMobile(_ context.Context, m domain.Mobile) (*domain.Referral, error) {
	var out *domain.Referral
	err := r.t.do(func(d *memData) error {
		for _, x := range d.referrals {
			if x.Mobile == m {
				out = &x
			}
		}
		return nil
	})
	return out, err
}

func (r memReferrals) Save(_ context.Context, ref *domain.Referral) error {
	return r.t.do(func(d *memData) error { d.referrals[ref.ID] = *ref; return nil })
}

func (r memReferrals) ListByReferrer(_ context.Context, referrerID string, limit int) ([]*domain.Referral, error) {
	var out []*domain.Referral
	err := r.t.do(func(d *memData) error {
		for _, x := range d.referrals {
			if x.ReferrerID == referrerID {
				out = append(out, &x)
			}
		}
		slices.SortFunc(out, func(a, b *domain.Referral) int { return b.ReferredAt.Compare(a.ReferredAt) })
		out = out[:min(limit, len(out))]
		return nil
	})
	return out, err
}

func (r memReferrals) count(match func(domain.Referral) bool) (int, error) {
	n := 0
	err := r.t.do(func(d *memData) error {
		for _, x := range d.referrals {
			if match(x) {
				n++
			}
		}
		return nil
	})
	return n, err
}

func (r memReferrals) CountSentOn(_ context.Context, referrerID, day string) (int, error) {
	return r.count(func(x domain.Referral) bool { return x.ReferrerID == referrerID && x.Day == day })
}

func (r memReferrals) CountUnseen(_ context.Context, referrerID string) (int, error) {
	return r.count(func(x domain.Referral) bool {
		return x.ReferrerID == referrerID && x.Status == domain.ReferralAccepted && !x.ReferrerSeen
	})
}

func (r memReferrals) MarkSeen(_ context.Context, referrerID string) error {
	return r.t.do(func(d *memData) error {
		for id, x := range d.referrals {
			if x.ReferrerID == referrerID && x.Status == domain.ReferralAccepted {
				x.ReferrerSeen = true
				d.referrals[id] = x
			}
		}
		return nil
	})
}

// ---- invite codes

type memCodes struct{ t *memTx }

func (r memCodes) ForUser(_ context.Context, userID string) (domain.InviteCode, error) {
	var out domain.InviteCode
	err := r.t.do(func(d *memData) error { out = d.codes[userID]; return nil })
	return out, err
}

func (r memCodes) Insert(_ context.Context, userID string, code domain.InviteCode, _ time.Time) error {
	return r.t.do(func(d *memData) error {
		if _, has := d.codes[userID]; has || slices.Contains(slices.Collect(maps.Values(d.codes)), code) {
			return nil
		}
		d.codes[userID] = code
		return nil
	})
}

func (r memCodes) OwnerOf(_ context.Context, code domain.InviteCode) (string, error) {
	owner := ""
	err := r.t.do(func(d *memData) error {
		for u, c := range d.codes {
			if c == code {
				owner = u
			}
		}
		return nil
	})
	return owner, err
}

func (r memCodes) Lock(_ context.Context, userID string) error {
	return r.t.do(func(d *memData) error {
		if _, ok := d.codes[userID]; !ok {
			return domain.NotFound("invite code")
		}
		return nil
	})
}

// ---- invite failures

type memFails struct{ t *memTx }

func (r memFails) Add(_ context.Context, userID, day string, _ time.Time) error {
	return r.t.do(func(d *memData) error { d.fails = append(d.fails, inviteFail{userID, day}); return nil })
}

func (r memFails) CountOn(_ context.Context, userID, day string) (int, error) {
	n := 0
	err := r.t.do(func(d *memData) error {
		for _, f := range d.fails {
			if f.userID == userID && f.day == day {
				n++
			}
		}
		return nil
	})
	return n, err
}

// ---- points

type memPoints struct{ t *memTx }

func (r memPoints) Add(_ context.Context, e *domain.PointsEntry) error {
	return r.t.do(func(d *memData) error {
		for _, x := range d.points {
			if x.RefID == e.RefID {
				return domain.Conflict(domain.CodeConflict, "points entry already exists")
			}
		}
		d.points = append(d.points, *e)
		d.balances[e.UserID] += e.Points
		return nil
	})
}

func (r memPoints) Balance(_ context.Context, userID string) (int, error) {
	n := 0
	err := r.t.do(func(d *memData) error { n = d.balances[userID]; return nil })
	return n, err
}

// ---- other ports

type fakeClock struct{ now time.Time }

func (c *fakeClock) Now() time.Time          { return c.now }
func (c *fakeClock) advance(d time.Duration) { c.now = c.now.Add(d) }

type seqIDs struct{ n int }

// NewID returns UUID-shaped IDs so they look like the real ones.
func (g *seqIDs) NewID() string {
	g.n++
	return fmt.Sprintf("00000000-0000-4000-8000-%012d", g.n)
}

type sentSMS struct {
	kind   string
	mobile domain.Mobile
	text   string
	sendAt time.Time
}

type fakeReferralSMS struct {
	sent []sentSMS
	fail error
}

func (f *fakeReferralSMS) SendInvite(_ context.Context, m domain.Mobile, text string, sendAt time.Time) error {
	return f.record("invite", m, text, sendAt)
}

func (f *fakeReferralSMS) SendReminder(_ context.Context, m domain.Mobile, text string, sendAt time.Time) error {
	return f.record("reminder", m, text, sendAt)
}

func (f *fakeReferralSMS) record(kind string, m domain.Mobile, text string, sendAt time.Time) error {
	if f.fail != nil {
		return f.fail
	}
	f.sent = append(f.sent, sentSMS{kind, m, text, sendAt})
	return nil
}

type fakeCaptcha struct {
	fail    error
	actions []port.CaptchaAction
}

func (f *fakeCaptcha) Verify(_ context.Context, _ string, action port.CaptchaAction, _ string) error {
	f.actions = append(f.actions, action)
	return f.fail
}

// ---- awards

type memAwards struct{ t *memTx }

func (r memAwards) Create(_ context.Context, a *domain.Award) error {
	return r.t.do(func(d *memData) error { d.awards[a.ID] = *a; return nil })
}

func (r memAwards) ListByUser(_ context.Context, userID string) ([]*domain.Award, error) {
	var out []*domain.Award
	err := r.t.do(func(d *memData) error {
		for _, a := range d.awards {
			if a.UserID == userID {
				out = append(out, &a)
			}
		}
		slices.SortFunc(out, func(a, b *domain.Award) int { return b.AwardedAt.Compare(a.AwardedAt) })
		return nil
	})
	return out, err
}

func (r memAwards) GetForUpdate(_ context.Context, id, userID string) (*domain.Award, error) {
	var out *domain.Award
	err := r.t.do(func(d *memData) error {
		a, ok := d.awards[id]
		if !ok || a.UserID != userID {
			return domain.NotFound("reward")
		}
		out = &a
		return nil
	})
	return out, err
}

func (r memAwards) Save(_ context.Context, a *domain.Award) error {
	return r.t.do(func(d *memData) error { d.awards[a.ID] = *a; return nil })
}

// memFiles is a port.FileStore in memory.
type memFiles struct {
	mu    sync.Mutex
	files map[string][]byte
}

func (f *memFiles) Put(_ context.Context, key string, data []byte, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.files == nil {
		f.files = map[string][]byte{}
	}
	f.files[key] = data
	return nil
}
