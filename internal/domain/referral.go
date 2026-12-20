package domain

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
)

// Referral rules. Changing a limit or the reward is an edit here only.
const (
	ReferralRewardPoints     = 10             // Chill Points to the referrer when a friend applies the code
	ReferralDailyLimit       = 5              // referrals a referrer may send per IST day
	ReferralMaxReminders     = 3              // reminders per referred friend, ever
	ReferralReminderGap      = 24 * time.Hour // minimum time between two reminders to the same friend
	InviteMaxFailuresPerDay  = 5              // wrong invite codes a user may try per IST day
	ReferralListLimit        = 200            // newest referrals shown on My referrals
	InviteCodeLength         = 8
	InviteCodeAlphabet       = "ABCDEFGHJKMNPQRSTUVWXYZ23456789" // no 0/O, 1/I/L: easy to read out from an SMS
	InviteLinkQueryParameter = "/?invite="
)

// PointsForReferral is the ledger reason for the referrer's reward.
const PointsForReferral PointsReason = "referral"

const (
	CodeInvalidMobile         Code = "INVALID_MOBILE"
	CodeReferSelf             Code = "REFER_SELF"
	CodeReferAlreadyMember    Code = "REFER_ALREADY_MEMBER"
	CodeReferAlreadyReferred  Code = "REFER_ALREADY_REFERRED"
	CodeReferDailyLimit       Code = "REFER_DAILY_LIMIT"
	CodeRemindTooSoon         Code = "REMIND_TOO_SOON"
	CodeRemindLimit           Code = "REMIND_LIMIT"
	CodeReferralNotFound      Code = "REFERRAL_NOT_FOUND"
	CodeInviteInvalid         Code = "INVITE_INVALID"
	CodeInviteNotForYou       Code = "INVITE_NOT_FOR_YOU"
	CodeInviteAlreadyApplied  Code = "INVITE_ALREADY_APPLIED"
	CodeInviteTooManyAttempts Code = "INVITE_TOO_MANY_ATTEMPTS"
)

// Referral errors carry the exact copy the web client shows. They are sentinels: compare with errors.Is.
var (
	ErrReferInvalidMobile    = Validation(CodeInvalidMobile, "Enter a valid 10-digit mobile number")
	ErrReferSelf             = Validation(CodeReferSelf, "You can't refer yourself")
	ErrReferAlreadyMember    = Conflict(CodeReferAlreadyMember, "This number is already part of the promo")
	ErrReferAlreadyReferred  = Conflict(CodeReferAlreadyReferred, "This number has already been referred")
	ErrReferDailyLimit       = RateLimited(CodeReferDailyLimit, fmt.Sprintf("You've reached today's limit of %d referrals. Come back tomorrow!", ReferralDailyLimit))
	ErrRemindTooSoon         = RateLimited(CodeRemindTooSoon, "You can send one reminder a day to each friend")
	ErrRemindLimit           = Conflict(CodeRemindLimit, "You've sent all reminders for this friend")
	ErrReferralNotFound      = newError(KindNotFound, CodeReferralNotFound, "Referral not found")
	ErrInviteInvalid         = Validation(CodeInviteInvalid, "This invite code isn't valid. Please check and try again.")
	ErrInviteNotForYou       = Validation(CodeInviteNotForYou, "This invite code wasn't sent to your number")
	ErrInviteAlreadyApplied  = Conflict(CodeInviteAlreadyApplied, "Invite code applied")
	ErrInviteTooManyAttempts = RateLimited(CodeInviteTooManyAttempts, "Too many attempts. Please try again tomorrow.")
	inviteFailuresThatCount  = []*Error{ErrInviteInvalid, ErrInviteNotForYou}
)

type ReferralStatus string

const (
	ReferralPending  ReferralStatus = "pending"
	ReferralAccepted ReferralStatus = "accepted"
)

// InviteCode is a referrer's one code, stored and compared in upper case.
type InviteCode string

func (c InviteCode) String() string { return string(c) }

// NewInviteCode draws InviteCodeLength characters uniformly from InviteCodeAlphabet.
func NewInviteCode() (InviteCode, error) {
	limit := big.NewInt(int64(len(InviteCodeAlphabet)))
	var b strings.Builder
	for range InviteCodeLength {
		n, err := rand.Int(rand.Reader, limit)
		if err != nil {
			return "", err
		}
		b.WriteByte(InviteCodeAlphabet[n.Int64()])
	}
	return InviteCode(b.String()), nil
}

// ParseInviteCode normalises a typed code (case and surrounding spaces don't matter) and checks its shape.
func ParseInviteCode(raw string) (InviteCode, error) {
	code := strings.ToUpper(strings.TrimSpace(raw))
	if len(code) != InviteCodeLength {
		return "", ErrInviteInvalid
	}
	for _, r := range code {
		if !strings.ContainsRune(InviteCodeAlphabet, r) {
			return "", ErrInviteInvalid
		}
	}
	return InviteCode(code), nil
}

// InviteLink is the page a referred friend opens: the site with the code in ?invite=.
func InviteLink(siteURL string, code InviteCode) string {
	return strings.TrimRight(siteURL, "/") + InviteLinkQueryParameter + code.String()
}

// ParseReferMobile is ParseMobile with the referral form's own error code and copy.
func ParseReferMobile(raw string) (Mobile, error) {
	m, err := ParseMobile(raw)
	if err != nil {
		return "", ErrReferInvalidMobile
	}
	return m, nil
}

// MaskedIntl shows a mobile as the referral list does, e.g. +91-XXXXXX6246.
func (m Mobile) MaskedIntl() string {
	s := string(m)
	if len(s) != 10 {
		return "+91-XXXXXXXXXX"
	}
	return LogSafe("+91-XXXXXX" + s[6:])
}

// Referral is one friend's number sent an invite by a referrer. A number can be referred once, by anyone.
type Referral struct {
	ID             string
	ReferrerID     string
	Mobile         Mobile
	Code           InviteCode
	Status         ReferralStatus
	Day            string // IST day it was sent, for the daily limit
	ReferredAt     time.Time
	RefereeID      string
	AcceptedAt     *time.Time
	Points         int
	RemindersSent  int
	LastRemindedAt *time.Time
	ReferrerSeen   bool // false from acceptance until the referrer has seen the "+10" notice
}

// NewReferral starts a pending referral sent now.
func NewReferral(id, referrerID string, mobile Mobile, code InviteCode, now time.Time) *Referral {
	return &Referral{ID: id, ReferrerID: referrerID, Mobile: mobile, Code: code, Status: ReferralPending,
		Day: ISTDay(now), ReferredAt: now}
}

// ReferCheck is what the app knows about a proposed referral; Validate applies the rules in the order the user sees them.
type ReferCheck struct {
	Referrer         Mobile
	Target           Mobile
	SentToday        int
	TargetRegistered bool // a user with this mobile has finished sign up
	AlreadyReferred  bool
}

func (c ReferCheck) Validate() error {
	switch {
	case c.Target == c.Referrer:
		return ErrReferSelf
	case c.SentToday >= ReferralDailyLimit:
		return ErrReferDailyLimit
	case c.TargetRegistered:
		return ErrReferAlreadyMember
	case c.AlreadyReferred:
		return ErrReferAlreadyReferred
	}
	return nil
}

// LeftToday is how many referrals the referrer can still send today.
func LeftToday(sentToday int) int { return max(ReferralDailyLimit-sentToday, 0) }

// remindError is why a reminder can't go now, or nil.
func (r *Referral) remindError(now time.Time) error {
	switch {
	case r.Status != ReferralPending, r.RemindersSent >= ReferralMaxReminders:
		return ErrRemindLimit
	case r.LastRemindedAt != nil && now.Sub(*r.LastRemindedAt) < ReferralReminderGap:
		return ErrRemindTooSoon
	}
	return nil
}

// CanRemind reports whether the SEND REMINDER button should show.
func (r *Referral) CanRemind(now time.Time) bool { return r.remindError(now) == nil }

// CheckRemind rejects a reminder that breaks the per-friend limits.
func (r *Referral) CheckRemind(now time.Time) error { return r.remindError(now) }

// Reminded records a reminder that was delivered. A failed send is not recorded, so the user can try again.
func (r *Referral) Reminded(now time.Time) {
	r.RemindersSent++
	r.LastRemindedAt = &now
}

// MatchInvite checks a friend's code against the referral of their number. own is nil when nobody referred them;
// codeOwnerID is empty when the code belongs to nobody.
func MatchInvite(own *Referral, codeOwnerID string) error {
	switch {
	case own != nil && own.Status == ReferralAccepted:
		return ErrInviteAlreadyApplied
	case codeOwnerID == "":
		return ErrInviteInvalid
	case own == nil || own.ReferrerID != codeOwnerID:
		return ErrInviteNotForYou
	}
	return nil
}

// Accept completes the referral for the friend and earns the referrer the reward, unseen until they look.
func (r *Referral) Accept(refereeID string, now time.Time) error {
	if r.Status == ReferralAccepted {
		return ErrInviteAlreadyApplied
	}
	r.Status = ReferralAccepted
	r.RefereeID = refereeID
	r.AcceptedAt = &now
	r.Points = ReferralRewardPoints
	r.ReferrerSeen = false
	return nil
}

// RewardEntry is the referrer's ledger line for an accepted referral.
func (r *Referral) RewardEntry(id string, now time.Time) *PointsEntry {
	return &PointsEntry{ID: id, UserID: r.ReferrerID, Points: r.Points, Reason: PointsForReferral, RefID: r.ID,
		Day: ISTDay(now), CreatedAt: now}
}

// CheckInviteAttempts blocks applying codes after too many wrong ones today.
func CheckInviteAttempts(failuresToday int) error {
	if failuresToday >= InviteMaxFailuresPerDay {
		return ErrInviteTooManyAttempts
	}
	return nil
}

// IsInviteFailure reports whether err is a wrong code that counts toward the daily attempt limit.
func IsInviteFailure(err error) bool {
	for _, e := range inviteFailuresThatCount {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

// ReferralSMSVars fill a referral SMS template's {name}, {link} and {code}.
type ReferralSMSVars struct {
	Name string
	Link string
	Code InviteCode
}

// RenderReferralSMS fills the placeholders of a configured template.
func RenderReferralSMS(template string, v ReferralSMSVars) string {
	return strings.NewReplacer("{name}", v.Name, "{link}", v.Link, "{code}", v.Code.String()).Replace(template)
}

// ReferrerName is how a referrer is named in the friend's SMS: first name, else the masked mobile.
func (u *User) ReferrerName() string {
	if parts := strings.Fields(u.Name); len(parts) > 0 {
		return parts[0]
	}
	return u.Mobile.MaskedIntl()
}
