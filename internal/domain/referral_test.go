package domain

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReferralErrorsMatchTheContract(t *testing.T) {
	cases := []struct {
		err     *Error
		code    Code
		kind    Kind
		message string
	}{
		{ErrReferInvalidMobile, "INVALID_MOBILE", KindValidation, "Enter a valid 10-digit mobile number"},
		{ErrReferSelf, "REFER_SELF", KindValidation, "You can't refer yourself"},
		{ErrReferAlreadyMember, "REFER_ALREADY_MEMBER", KindConflict, "This number is already part of the promo"},
		{ErrReferAlreadyReferred, "REFER_ALREADY_REFERRED", KindConflict, "This number has already been referred"},
		{ErrReferDailyLimit, "REFER_DAILY_LIMIT", KindRateLimited, "You've reached today's limit of 5 referrals. Come back tomorrow!"},
		{ErrRemindTooSoon, "REMIND_TOO_SOON", KindRateLimited, "You can send one reminder a day to each friend"},
		{ErrRemindLimit, "REMIND_LIMIT", KindConflict, "You've sent all reminders for this friend"},
		{ErrReferralNotFound, "REFERRAL_NOT_FOUND", KindNotFound, "Referral not found"},
		{ErrInviteInvalid, "INVITE_INVALID", KindValidation, "This invite code isn't valid. Please check and try again."},
		{ErrInviteNotForYou, "INVITE_NOT_FOR_YOU", KindValidation, "This invite code wasn't sent to your number"},
		{ErrInviteAlreadyApplied, "INVITE_ALREADY_APPLIED", KindConflict, "Invite code applied"},
		{ErrInviteTooManyAttempts, "INVITE_TOO_MANY_ATTEMPTS", KindRateLimited, "Too many attempts. Please try again tomorrow."},
	}
	for _, c := range cases {
		t.Run(string(c.code), func(t *testing.T) {
			assert.Equal(t, c.code, c.err.Code)
			assert.Equal(t, c.kind, c.err.Kind)
			assert.Equal(t, c.message, c.err.Message)
		})
	}
}

func TestNewInviteCode(t *testing.T) {
	seen := map[InviteCode]bool{}
	for range 200 {
		c, err := NewInviteCode()
		require.NoError(t, err)
		parsed, err := ParseInviteCode(c.String())
		require.NoError(t, err, "a generated code must parse: %s", c)
		assert.Equal(t, c, parsed)
		seen[c] = true
	}
	assert.Greater(t, len(seen), 195, "codes are random")
}

func TestParseInviteCode(t *testing.T) {
	cases := []struct {
		name, raw string
		want      InviteCode
		ok        bool
	}{
		{"upper", "AB23CD45", "AB23CD45", true},
		{"lower is accepted", "ab23cd45", "AB23CD45", true},
		{"spaces trimmed", "  ab23cd45 ", "AB23CD45", true},
		{"too short", "AB23CD4", "", false},
		{"too long", "AB23CD456", "", false},
		{"empty", "", "", false},
		{"ambiguous zero", "AB23CD40", "", false},
		{"ambiguous one", "AB23CD41", "", false},
		{"letter O", "AB23CDO5", "", false},
		{"letter I", "AB23CDI5", "", false},
		{"letter L", "AB23CDL5", "", false},
		{"symbol", "AB23CD-5", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseInviteCode(c.raw)
			if !c.ok {
				assert.ErrorIs(t, err, ErrInviteInvalid)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, c.want, got)
		})
	}
}

func TestParseReferMobile(t *testing.T) {
	m, err := ParseReferMobile("+91 98765 43210")
	require.NoError(t, err)
	assert.Equal(t, Mobile("9876543210"), m)
	for _, bad := range []string{"", "12345", "5876543210", "98765432101"} {
		_, err := ParseReferMobile(bad)
		assert.ErrorIs(t, err, ErrReferInvalidMobile, bad)
	}
}

func TestReferCheck(t *testing.T) {
	const me, friend Mobile = "9000000001", "9000000002"
	cases := []struct {
		name string
		in   ReferCheck
		want error
	}{
		{"ok", ReferCheck{Referrer: me, Target: friend}, nil},
		{"ok on the last of today", ReferCheck{Referrer: me, Target: friend, SentToday: ReferralDailyLimit - 1}, nil},
		{"self", ReferCheck{Referrer: me, Target: me}, ErrReferSelf},
		{"daily limit", ReferCheck{Referrer: me, Target: friend, SentToday: ReferralDailyLimit}, ErrReferDailyLimit},
		{"already a player", ReferCheck{Referrer: me, Target: friend, TargetRegistered: true}, ErrReferAlreadyMember},
		{"already referred", ReferCheck{Referrer: me, Target: friend, AlreadyReferred: true}, ErrReferAlreadyReferred},
		{"self wins over limit", ReferCheck{Referrer: me, Target: me, SentToday: ReferralDailyLimit}, ErrReferSelf},
		{"member wins over referred", ReferCheck{Referrer: me, Target: friend, TargetRegistered: true, AlreadyReferred: true}, ErrReferAlreadyMember},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.in.Validate()
			if c.want == nil {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, c.want)
		})
	}
}

func TestLeftToday(t *testing.T) {
	assert.Equal(t, ReferralDailyLimit, LeftToday(0))
	assert.Equal(t, 2, LeftToday(ReferralDailyLimit-2))
	assert.Equal(t, 0, LeftToday(ReferralDailyLimit))
	assert.Equal(t, 0, LeftToday(ReferralDailyLimit+3))
}

func TestNewReferralUsesTheISTDay(t *testing.T) {
	late := time.Date(2027, 1, 5, 20, 0, 0, 0, time.UTC) // 01:30 IST on the 6th
	r := NewReferral("r1", "u1", "9000000002", "AB23CD45", late)
	assert.Equal(t, "2027-01-06", r.Day)
	assert.Equal(t, ReferralPending, r.Status)
	assert.Zero(t, r.Points)
}

func TestReminderRules(t *testing.T) {
	now := time.Date(2027, 1, 5, 12, 0, 0, 0, IST)
	ago := func(d time.Duration) *time.Time { at := now.Add(-d); return &at }
	cases := []struct {
		name string
		ref  Referral
		want error
	}{
		{"first reminder straight away", Referral{Status: ReferralPending}, nil},
		{"within 24 h", Referral{Status: ReferralPending, RemindersSent: 1, LastRemindedAt: ago(23 * time.Hour)}, ErrRemindTooSoon},
		{"after 24 h", Referral{Status: ReferralPending, RemindersSent: 1, LastRemindedAt: ago(ReferralReminderGap)}, nil},
		{"all reminders used", Referral{Status: ReferralPending, RemindersSent: ReferralMaxReminders, LastRemindedAt: ago(48 * time.Hour)}, ErrRemindLimit},
		{"accepted", Referral{Status: ReferralAccepted}, ErrRemindLimit},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.ref.CheckRemind(now)
			assert.Equal(t, c.want == nil, c.ref.CanRemind(now))
			if c.want == nil {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, c.want)
		})
	}

	r := Referral{Status: ReferralPending}
	r.Reminded(now)
	assert.Equal(t, 1, r.RemindersSent)
	assert.Equal(t, now, *r.LastRemindedAt)
	assert.False(t, r.CanRemind(now.Add(time.Hour)))
}

func TestMatchInvite(t *testing.T) {
	pending := &Referral{ReferrerID: "alice", Status: ReferralPending}
	accepted := &Referral{ReferrerID: "alice", Status: ReferralAccepted}
	cases := []struct {
		name  string
		own   *Referral
		owner string
		want  error
	}{
		{"matching code", pending, "alice", nil},
		{"unknown code", pending, "", ErrInviteInvalid},
		{"someone else's code", pending, "bob", ErrInviteNotForYou},
		{"nobody referred me", nil, "bob", ErrInviteNotForYou},
		{"nobody referred me and unknown code", nil, "", ErrInviteInvalid},
		{"already applied", accepted, "alice", ErrInviteAlreadyApplied},
		{"already applied wins over a bad code", accepted, "", ErrInviteAlreadyApplied},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := MatchInvite(c.own, c.owner)
			if c.want == nil {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, c.want)
		})
	}
}

func TestAcceptEarnsTheReferrerTheReward(t *testing.T) {
	now := time.Date(2027, 1, 5, 23, 0, 0, 0, time.UTC) // 04:30 IST on the 6th
	r := &Referral{ID: "r1", ReferrerID: "alice", Status: ReferralPending, ReferrerSeen: true}
	require.NoError(t, r.Accept("friend", now))
	assert.Equal(t, ReferralAccepted, r.Status)
	assert.Equal(t, "friend", r.RefereeID)
	assert.Equal(t, ReferralRewardPoints, r.Points)
	assert.False(t, r.ReferrerSeen, "the referrer has a notice to see")
	assert.ErrorIs(t, r.Accept("friend", now), ErrInviteAlreadyApplied)

	e := r.RewardEntry("p1", now)
	assert.Equal(t, PointsEntry{ID: "p1", UserID: "alice", Points: ReferralRewardPoints, Reason: PointsForReferral, RefID: "r1",
		Day: "2027-01-06", CreatedAt: now}, *e)
}

func TestInviteAttempts(t *testing.T) {
	assert.NoError(t, CheckInviteAttempts(InviteMaxFailuresPerDay-1))
	assert.ErrorIs(t, CheckInviteAttempts(InviteMaxFailuresPerDay), ErrInviteTooManyAttempts)

	assert.True(t, IsInviteFailure(ErrInviteInvalid))
	assert.True(t, IsInviteFailure(ErrInviteNotForYou))
	assert.False(t, IsInviteFailure(ErrInviteAlreadyApplied))
	assert.False(t, IsInviteFailure(ErrInviteTooManyAttempts))
	assert.False(t, IsInviteFailure(errors.New("db down")))
	assert.False(t, IsInviteFailure(nil))
}

func TestReferralSMS(t *testing.T) {
	link := InviteLink("https://sprite.example/", "AB23CD45")
	assert.Equal(t, "https://sprite.example/?invite=AB23CD45", link)
	got := RenderReferralSMS("{name} invites you: {link} code {code} ({code})", ReferralSMSVars{Name: "Asha", Link: link, Code: "AB23CD45"})
	assert.Equal(t, "Asha invites you: https://sprite.example/?invite=AB23CD45 code AB23CD45 (AB23CD45)", got)
}

func TestReferrerNameAndMasking(t *testing.T) {
	assert.Equal(t, "Asha", (&User{Name: "Asha Rao", Mobile: "9876546246"}).ReferrerName())
	assert.Equal(t, "+91-XXXXXX6246", (&User{Mobile: "9876546246"}).ReferrerName())
	assert.Equal(t, "+91-XXXXXX6246", Mobile("9876546246").MaskedIntl())
	assert.True(t, strings.HasPrefix(Mobile("bad").MaskedIntl(), "+91-X"))
}
