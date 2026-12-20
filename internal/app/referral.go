package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/Infinite-Locus-Product/wiab-be/internal/app/port"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

// inviteCodeDraws is how many random codes are tried before giving up on a (vanishingly unlikely) run of collisions.
const inviteCodeDraws = 5

// ReferralConfig is the referral SMS copy and the site the invite link points at.
type ReferralConfig struct {
	SiteURL     string // e.g. https://example.com; the link is SiteURL + "/?invite=" + code
	InviteSMS   string // template with {name}, {link}, {code}
	ReminderSMS string
}

// ReferralService runs Refer a friend: one invite code per referrer, a daily limit, reminders and the reward.
type ReferralService struct {
	store   port.Store
	sms     port.ReferralSMSSender
	captcha port.CaptchaVerifier
	clock   port.Clock
	ids     port.IDGenerator
	cfg     ReferralConfig
	window  domain.SendWindow // when the invite and reminder (promotional) SMS may be delivered
	newCode func() (domain.InviteCode, error)
}

type ReferralOption func(*ReferralService)

// WithInviteCodeGenerator swaps the code generator; used by tests.
func WithInviteCodeGenerator(f func() (domain.InviteCode, error)) ReferralOption {
	return func(s *ReferralService) { s.newCode = f }
}

func NewReferralService(store port.Store, sms port.ReferralSMSSender, captcha port.CaptchaVerifier, clock port.Clock,
	ids port.IDGenerator, cfg ReferralConfig, opts ...ReferralOption) *ReferralService {
	s := &ReferralService{store: store, sms: sms, captcha: captcha, clock: clock, ids: ids, cfg: cfg,
		window: domain.PromoSMSWindow, newCode: domain.NewInviteCode}
	for _, o := range opts {
		o(s)
	}
	return s
}

// ReferralView is one row of My referrals.
type ReferralView struct {
	Referral  domain.Referral
	CanRemind bool
}

// AppliedInvite is the viewer's own invite, as a referred friend.
type AppliedInvite struct {
	Applied bool
	Code    domain.InviteCode
}

type ReferralOverview struct {
	Code           domain.InviteCode
	LeftToday      int
	UnseenAccepted int
	Invite         AppliedInvite
	Referrals      []ReferralView
}

// SMSScheduledAt is set when the SMS was handed over outside the promotional window: it is delivered then (9 AM IST).
type ReferResult struct {
	Code           domain.InviteCode
	SMSSent        bool
	SMSScheduledAt *time.Time
	LeftToday      int
	Referral       ReferralView
}

type RemindResult struct {
	SMSSent        bool
	SMSScheduledAt *time.Time
	Referral       ReferralView
}

// sendTime is when an SMS asked for now may go out: zero for now, else the window's next opening (also returned as
// the result's SMSScheduledAt).
func (s *ReferralService) sendTime(now time.Time) (time.Time, *time.Time) {
	at, later := s.window.NextSend(now)
	if !later {
		return time.Time{}, nil
	}
	return at, &at
}

// Overview is the Refer a friend card and My referrals list. It creates the viewer's code on first need.
func (s *ReferralService) Overview(ctx context.Context, userID string) (*ReferralOverview, error) {
	u, err := s.player(ctx, userID)
	if err != nil {
		return nil, err
	}
	code, err := s.ensureCode(ctx, userID)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	repos := s.store.Repos()
	sent, err := repos.Referrals.CountSentOn(ctx, userID, domain.ISTDay(now))
	if err != nil {
		return nil, err
	}
	unseen, err := repos.Referrals.CountUnseen(ctx, userID)
	if err != nil {
		return nil, err
	}
	list, err := repos.Referrals.ListByReferrer(ctx, userID, domain.ReferralListLimit)
	if err != nil {
		return nil, err
	}
	own, err := repos.Referrals.FindByMobile(ctx, u.Mobile)
	if err != nil {
		return nil, err
	}
	out := &ReferralOverview{Code: code, LeftToday: domain.LeftToday(sent), UnseenAccepted: unseen,
		Referrals: make([]ReferralView, len(list))}
	if own != nil && own.Status == domain.ReferralAccepted {
		out.Invite = AppliedInvite{Applied: true, Code: own.Code}
	}
	for i, r := range list {
		out.Referrals[i] = view(r, now)
	}
	return out, nil
}

// Refer saves a referral of the friend's mobile and texts them the invite. A failed SMS keeps the referral
// (SMSSent=false) so the referrer can retry with a reminder.
func (s *ReferralService) Refer(ctx context.Context, userID, rawMobile, captchaToken, remoteIP string) (*ReferResult, error) {
	mobile, err := domain.ParseReferMobile(rawMobile)
	if err != nil {
		return nil, err
	}
	if err := s.captcha.Verify(ctx, captchaToken, port.CaptchaRefer, remoteIP); err != nil {
		return nil, err
	}
	u, err := s.player(ctx, userID)
	if err != nil {
		return nil, err
	}
	code, err := s.ensureCode(ctx, userID)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	var (
		ref  *domain.Referral
		sent int
	)
	err = s.store.Atomic(ctx, func(r port.Repositories) error {
		// The code row lock serialises this referrer's sends, so two at once can't both pass the daily limit.
		if err := r.InviteCodes.Lock(ctx, userID); err != nil {
			return err
		}
		if sent, err = r.Referrals.CountSentOn(ctx, userID, domain.ISTDay(now)); err != nil {
			return err
		}
		target, err := r.Users.FindByMobile(ctx, mobile)
		if err != nil {
			return err
		}
		existing, err := r.Referrals.FindByMobile(ctx, mobile)
		if err != nil {
			return err
		}
		check := domain.ReferCheck{Referrer: u.Mobile, Target: mobile, SentToday: sent,
			TargetRegistered: target != nil && target.ProfileCompleted, AlreadyReferred: existing != nil}
		if err := check.Validate(); err != nil {
			return err
		}
		ref = domain.NewReferral(s.ids.NewID(), userID, mobile, code, now)
		return r.Referrals.Create(ctx, ref)
	})
	if err != nil {
		return nil, err
	}
	sendAt, scheduled := s.sendTime(now)
	smsErr := s.sms.SendInvite(ctx, mobile, s.render(s.cfg.InviteSMS, u, code), sendAt)
	if smsErr != nil {
		slog.ErrorContext(ctx, "referral sms failed", "referral_id", ref.ID, "mobile", mobile.Masked(), "error", smsErr)
		scheduled = nil
	}
	return &ReferResult{Code: code, SMSSent: smsErr == nil, SMSScheduledAt: scheduled, LeftToday: domain.LeftToday(sent + 1),
		Referral: view(ref, now)}, nil
}

// Remind texts a pending friend again, within the per-friend limits. Only a delivered reminder counts.
func (s *ReferralService) Remind(ctx context.Context, userID, referralID string) (*RemindResult, error) {
	u, err := s.player(ctx, userID)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	out := &RemindResult{}
	err = s.store.Atomic(ctx, func(r port.Repositories) error {
		// The row stays locked while the SMS goes out, so a double tap can't send two reminders.
		ref, err := r.Referrals.GetForUpdate(ctx, referralID, userID)
		if err != nil {
			return err
		}
		if err := ref.CheckRemind(now); err != nil {
			return err
		}
		sendAt, scheduled := s.sendTime(now)
		if smsErr := s.sms.SendReminder(ctx, ref.Mobile, s.render(s.cfg.ReminderSMS, u, ref.Code), sendAt); smsErr != nil {
			slog.ErrorContext(ctx, "referral reminder sms failed", "referral_id", ref.ID, "mobile", ref.Mobile.Masked(), "error", smsErr)
			out.Referral = view(ref, now)
			return nil
		}
		ref.Reminded(now)
		if err := r.Referrals.Save(ctx, ref); err != nil {
			return err
		}
		out.SMSSent, out.SMSScheduledAt, out.Referral = true, scheduled, view(ref, now)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Apply lets a signed-up friend apply their referrer's code from Profile.
func (s *ReferralService) Apply(ctx context.Context, userID, rawCode string) error {
	u, err := s.player(ctx, userID)
	if err != nil {
		return err
	}
	if err := s.CheckInviteAttempts(ctx, userID); err != nil {
		return err
	}
	err = s.store.Atomic(ctx, func(r port.Repositories) error { return s.ApplyInvite(ctx, r, u, rawCode) })
	s.RecordInviteFailure(ctx, userID, err)
	return err
}

// MarkSeen clears the referrer's "+10 Chill Points" notice.
func (s *ReferralService) MarkSeen(ctx context.Context, userID string) error {
	return s.store.Repos().Referrals.MarkSeen(ctx, userID)
}

// CheckInviteAttempts rejects a user who has tried too many wrong codes today.
func (s *ReferralService) CheckInviteAttempts(ctx context.Context, userID string) error {
	fails, err := s.store.Repos().InviteFails.CountOn(ctx, userID, domain.ISTDay(s.clock.Now()))
	if err != nil {
		return err
	}
	return domain.CheckInviteAttempts(fails)
}

// ApplyInvite applies a code for u inside the caller's transaction: the friend's referral is accepted and the
// referrer earns the reward. u must have finished sign up (sign up calls this right after completing the profile).
func (s *ReferralService) ApplyInvite(ctx context.Context, r port.Repositories, u *domain.User, rawCode string) error {
	if err := u.EnsureProfile(); err != nil {
		return err
	}
	own, err := r.Referrals.FindByMobile(ctx, u.Mobile)
	if err != nil {
		return err
	}
	owner := ""
	if code, parseErr := domain.ParseInviteCode(rawCode); parseErr == nil {
		if owner, err = r.InviteCodes.OwnerOf(ctx, code); err != nil {
			return err
		}
	}
	if err := domain.MatchInvite(own, owner); err != nil {
		return err
	}
	now := s.clock.Now()
	if err := own.Accept(u.ID, now); err != nil {
		return err
	}
	if err := r.Referrals.Save(ctx, own); err != nil {
		return err
	}
	return r.Points.Add(ctx, own.RewardEntry(s.ids.NewID(), now))
}

// RecordInviteFailure counts a wrong code toward today's limit. It runs outside the failed transaction, so the count
// survives its rollback; a failure to record is logged, not returned, so the user still sees the real reason.
func (s *ReferralService) RecordInviteFailure(ctx context.Context, userID string, err error) {
	if !domain.IsInviteFailure(err) {
		return
	}
	now := s.clock.Now()
	if addErr := s.store.Repos().InviteFails.Add(context.WithoutCancel(ctx), userID, domain.ISTDay(now), now); addErr != nil {
		slog.ErrorContext(ctx, "could not record a wrong invite code", "error", addErr)
	}
}

// player loads an active user who has finished sign up.
func (s *ReferralService) player(ctx context.Context, userID string) (*domain.User, error) {
	u, err := s.store.Repos().Users.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if err := u.EnsureActive(); err != nil {
		return nil, err
	}
	if err := u.EnsureProfile(); err != nil {
		return nil, err
	}
	return u, nil
}

// ensureCode returns the user's invite code, creating it on first need. Insert is a no-op on any conflict, so two
// first requests at once agree on one code, and a clash with someone else's code just draws again.
func (s *ReferralService) ensureCode(ctx context.Context, userID string) (domain.InviteCode, error) {
	codes := s.store.Repos().InviteCodes
	code, err := codes.ForUser(ctx, userID)
	if err != nil || code != "" {
		return code, err
	}
	for range inviteCodeDraws {
		candidate, err := s.newCode()
		if err != nil {
			return "", domain.Internal("could not generate an invite code", err)
		}
		if err := codes.Insert(ctx, userID, candidate, s.clock.Now()); err != nil {
			return "", err
		}
		if code, err = codes.ForUser(ctx, userID); err != nil || code != "" {
			return code, err
		}
	}
	return "", domain.Internal("could not allocate an unused invite code", nil)
}

func (s *ReferralService) render(template string, referrer *domain.User, code domain.InviteCode) string {
	return domain.RenderReferralSMS(template, domain.ReferralSMSVars{
		Name: referrer.ReferrerName(), Link: domain.InviteLink(s.cfg.SiteURL, code), Code: code,
	})
}

func view(r *domain.Referral, now time.Time) ReferralView {
	return ReferralView{Referral: *r, CanRemind: r.CanRemind(now)}
}
