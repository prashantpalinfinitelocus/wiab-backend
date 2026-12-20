package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/wiab-be/internal/app/port"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

const (
	aliceID, bobID, friendID = "alice", "bob", "friend"
	aliceMobile              = domain.Mobile("9000000001")
	bobMobile                = domain.Mobile("9000000002")
	friendMobile             = domain.Mobile("9000000003")
	testSiteURL              = "https://sprite.example"
)

var ctx = context.Background()

type referralFixture struct {
	store    *memStore
	sms      *fakeReferralSMS
	captcha  *fakeCaptcha
	clock    *fakeClock
	svc      *ReferralService
	profiles *ProfileService
}

func newReferralFixture(t *testing.T, opts ...ReferralOption) *referralFixture {
	t.Helper()
	f := &referralFixture{store: newMemStore(), sms: &fakeReferralSMS{}, captcha: &fakeCaptcha{},
		clock: &fakeClock{now: time.Date(2027, 1, 5, 10, 0, 0, 0, domain.IST)}}
	f.svc = NewReferralService(f.store, f.sms, f.captcha, f.clock, &seqIDs{},
		ReferralConfig{SiteURL: testSiteURL, InviteSMS: "{name} invites you {link} {code}", ReminderSMS: "again {name} {code}"}, opts...)
	f.profiles = NewProfileService(f.store, f.clock, WithInvites(f.svc))
	f.addUser(aliceID, aliceMobile, "Alice Rao", true)
	f.addUser(bobID, bobMobile, "Bob", true)
	return f
}

func (f *referralFixture) addUser(id string, m domain.Mobile, name string, completed bool) {
	f.store.data.users[id] = domain.User{ID: id, Mobile: m, Name: name, Avatar: domain.Avatars[0], Status: domain.UserActive,
		ProfileCompleted: completed}
}

func (f *referralFixture) refer(t *testing.T, userID string, m domain.Mobile) *ReferResult {
	t.Helper()
	res, err := f.svc.Refer(ctx, userID, m.String(), "token", "1.2.3.4")
	require.NoError(t, err)
	return res
}

func (f *referralFixture) code(t *testing.T, userID string) domain.InviteCode {
	t.Helper()
	o, err := f.svc.Overview(ctx, userID)
	require.NoError(t, err)
	return o.Code
}

func TestReferSendsTheInvite(t *testing.T) {
	f := newReferralFixture(t)
	res := f.refer(t, aliceID, friendMobile)

	_, err := domain.ParseInviteCode(res.Code.String())
	require.NoError(t, err)
	assert.True(t, res.SMSSent)
	assert.Equal(t, domain.ReferralDailyLimit-1, res.LeftToday)
	assert.Equal(t, domain.ReferralPending, res.Referral.Referral.Status)
	assert.True(t, res.Referral.CanRemind)
	assert.Equal(t, []port.CaptchaAction{port.CaptchaRefer}, f.captcha.actions)
	require.Len(t, f.sms.sent, 1)
	assert.Equal(t, sentSMS{"invite", friendMobile, "Alice invites you " + testSiteURL + "/?invite=" + res.Code.String() + " " + res.Code.String(), time.Time{}},
		f.sms.sent[0], "inside the promotional window it goes now")
	assert.Nil(t, res.SMSScheduledAt)

	again := f.refer(t, aliceID, "9000000004")
	assert.Equal(t, res.Code, again.Code, "one code per referrer")
	assert.Equal(t, domain.ReferralDailyLimit-2, again.LeftToday)
}

func TestReferRules(t *testing.T) {
	cases := []struct {
		name   string
		setup  func(t *testing.T, f *referralFixture)
		mobile string
		want   error
	}{
		{"invalid mobile", nil, "12345", domain.ErrReferInvalidMobile},
		{"self", nil, aliceMobile.String(), domain.ErrReferSelf},
		{"a registered player", nil, bobMobile.String(), domain.ErrReferAlreadyMember},
		{"logged in but not signed up is fine", func(t *testing.T, f *referralFixture) { f.addUser(friendID, friendMobile, "", false) }, friendMobile.String(), nil},
		{"already referred by someone else", func(t *testing.T, f *referralFixture) { f.refer(t, bobID, friendMobile) }, friendMobile.String(), domain.ErrReferAlreadyReferred},
		{"captcha failed", func(t *testing.T, f *referralFixture) {
			f.captcha.fail = domain.Forbidden(domain.CodeCaptchaFailed, "no")
		}, friendMobile.String(), domain.Forbidden(domain.CodeCaptchaFailed, "")},
		{"referrer has not signed up", func(t *testing.T, f *referralFixture) { f.addUser(aliceID, aliceMobile, "", false) }, friendMobile.String(),
			domain.Forbidden(domain.CodeProfileIncomplete, "")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newReferralFixture(t)
			if c.setup != nil {
				c.setup(t, f)
			}
			_, err := f.svc.Refer(ctx, aliceID, c.mobile, "token", "")
			if c.want == nil {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, c.want)
		})
	}
}

func TestReferDailyLimitResetsAtISTMidnight(t *testing.T) {
	f := newReferralFixture(t)
	for i := range domain.ReferralDailyLimit {
		f.refer(t, aliceID, domain.Mobile(fmt.Sprintf("98000000%02d", i)))
	}
	_, err := f.svc.Refer(ctx, aliceID, "9811111111", "token", "")
	assert.ErrorIs(t, err, domain.ErrReferDailyLimit)
	o, err := f.svc.Overview(ctx, aliceID)
	require.NoError(t, err)
	assert.Zero(t, o.LeftToday)
	assert.Len(t, o.Referrals, domain.ReferralDailyLimit)

	f.clock.now = time.Date(2027, 1, 6, 0, 0, 1, 0, domain.IST)
	res := f.refer(t, aliceID, "9811111111")
	assert.Equal(t, domain.ReferralDailyLimit-1, res.LeftToday)
}

func TestReferKeepsTheReferralWhenTheSMSFails(t *testing.T) {
	f := newReferralFixture(t)
	f.sms.fail = errors.New("infobip down")
	res := f.refer(t, aliceID, friendMobile)
	assert.False(t, res.SMSSent)

	o, err := f.svc.Overview(ctx, aliceID)
	require.NoError(t, err)
	require.Len(t, o.Referrals, 1)
	assert.True(t, o.Referrals[0].CanRemind, "the referrer can retry with a reminder at once")
}

func TestRemind(t *testing.T) {
	f := newReferralFixture(t)
	id := f.refer(t, aliceID, friendMobile).Referral.Referral.ID

	res, err := f.svc.Remind(ctx, aliceID, id)
	require.NoError(t, err)
	assert.True(t, res.SMSSent)
	assert.Equal(t, 1, res.Referral.Referral.RemindersSent)
	assert.False(t, res.Referral.CanRemind)
	assert.Equal(t, "reminder", f.sms.sent[len(f.sms.sent)-1].kind)

	_, err = f.svc.Remind(ctx, aliceID, id)
	assert.ErrorIs(t, err, domain.ErrRemindTooSoon)

	f.clock.advance(domain.ReferralReminderGap)
	f.sms.fail = errors.New("infobip down")
	res, err = f.svc.Remind(ctx, aliceID, id)
	require.NoError(t, err)
	assert.False(t, res.SMSSent)
	assert.Equal(t, 1, res.Referral.Referral.RemindersSent, "an undelivered reminder doesn't count")
	f.sms.fail = nil

	for range domain.ReferralMaxReminders - 1 {
		_, err = f.svc.Remind(ctx, aliceID, id)
		require.NoError(t, err)
		f.clock.advance(domain.ReferralReminderGap)
	}
	_, err = f.svc.Remind(ctx, aliceID, id)
	assert.ErrorIs(t, err, domain.ErrRemindLimit)

	_, err = f.svc.Remind(ctx, bobID, id)
	assert.ErrorIs(t, err, domain.ErrReferralNotFound, "only the referrer can remind")
	_, err = f.svc.Remind(ctx, aliceID, "nope")
	assert.ErrorIs(t, err, domain.ErrReferralNotFound)
}

func TestApplyRewardsTheReferrer(t *testing.T) {
	f := newReferralFixture(t)
	ref := f.refer(t, aliceID, friendMobile)
	f.addUser(friendID, friendMobile, "Friend", true)

	require.NoError(t, f.svc.Apply(ctx, friendID, "  "+string(ref.Code[:4])+strings.ToLower(string(ref.Code[4:]))))

	d := f.store.data
	assert.Equal(t, domain.ReferralRewardPoints, d.balances[aliceID])
	assert.Zero(t, d.balances[friendID], "the friend gets nothing")
	require.Len(t, d.points, 1)
	assert.Equal(t, domain.PointsForReferral, d.points[0].Reason)
	assert.Equal(t, ref.Referral.Referral.ID, d.points[0].RefID)
	assert.Equal(t, "2027-01-05", d.points[0].Day)

	alice, err := f.svc.Overview(ctx, aliceID)
	require.NoError(t, err)
	assert.Equal(t, 1, alice.UnseenAccepted)
	assert.Equal(t, domain.ReferralAccepted, alice.Referrals[0].Referral.Status)
	assert.Equal(t, domain.ReferralRewardPoints, alice.Referrals[0].Referral.Points)
	assert.False(t, alice.Referrals[0].CanRemind)
	assert.False(t, alice.Invite.Applied)

	require.NoError(t, f.svc.MarkSeen(ctx, aliceID))
	alice, err = f.svc.Overview(ctx, aliceID)
	require.NoError(t, err)
	assert.Zero(t, alice.UnseenAccepted)

	friend, err := f.svc.Overview(ctx, friendID)
	require.NoError(t, err)
	assert.Equal(t, AppliedInvite{Applied: true, Code: ref.Code}, friend.Invite)

	assert.ErrorIs(t, f.svc.Apply(ctx, friendID, ref.Code.String()), domain.ErrInviteAlreadyApplied)
	assert.Equal(t, domain.ReferralRewardPoints, f.store.data.balances[aliceID], "paid once")
}

func TestApplyRules(t *testing.T) {
	f := newReferralFixture(t)
	f.refer(t, aliceID, friendMobile)
	bobCode := f.code(t, bobID)
	f.addUser(friendID, friendMobile, "Friend", true)
	f.addUser("stranger", "9000000009", "Stranger", true)
	f.addUser("newbie", "9000000008", "", false)

	assert.ErrorIs(t, f.svc.Apply(ctx, friendID, "ZZZZZZZZ"), domain.ErrInviteInvalid)
	assert.ErrorIs(t, f.svc.Apply(ctx, friendID, "bad"), domain.ErrInviteInvalid)
	assert.ErrorIs(t, f.svc.Apply(ctx, friendID, bobCode.String()), domain.ErrInviteNotForYou, "a code from someone who didn't refer you")
	assert.ErrorIs(t, f.svc.Apply(ctx, "stranger", bobCode.String()), domain.ErrInviteNotForYou, "nobody referred this number")
	assert.ErrorIs(t, f.svc.Apply(ctx, "newbie", bobCode.String()), domain.Forbidden(domain.CodeProfileIncomplete, ""))
	assert.Zero(t, f.store.data.balances[aliceID])
	assert.Zero(t, f.store.data.balances[bobID])
}

func TestApplyAttemptsAreLimitedPerISTDay(t *testing.T) {
	f := newReferralFixture(t)
	ref := f.refer(t, aliceID, friendMobile)
	f.addUser(friendID, friendMobile, "Friend", true)

	for range domain.InviteMaxFailuresPerDay {
		assert.ErrorIs(t, f.svc.Apply(ctx, friendID, "ZZZZZZZZ"), domain.ErrInviteInvalid)
	}
	assert.ErrorIs(t, f.svc.Apply(ctx, friendID, ref.Code.String()), domain.ErrInviteTooManyAttempts, "blocked even with the right code")

	f.clock.now = time.Date(2027, 1, 6, 0, 0, 0, 0, domain.IST)
	assert.NoError(t, f.svc.Apply(ctx, friendID, ref.Code.String()))
}

func TestSignUpWithInviteCode(t *testing.T) {
	signUp := func(code string) domain.SignUp {
		return domain.SignUp{Name: "Friend Kumar", Avatar: domain.Avatars[0], AcceptedTerms: true, InviteCode: code}
	}

	t.Run("applied with sign up", func(t *testing.T) {
		f := newReferralFixture(t)
		ref := f.refer(t, aliceID, friendMobile)
		f.addUser(friendID, friendMobile, "", false)
		u, err := f.profiles.SignUp(ctx, friendID, signUp(ref.Code.String()))
		require.NoError(t, err)
		assert.True(t, u.ProfileCompleted)
		assert.Equal(t, domain.ReferralRewardPoints, f.store.data.balances[aliceID])
	})

	t.Run("a wrong code fails the whole sign up", func(t *testing.T) {
		f := newReferralFixture(t)
		f.refer(t, aliceID, friendMobile)
		f.addUser(friendID, friendMobile, "", false)
		_, err := f.profiles.SignUp(ctx, friendID, signUp("ZZZZZZZZ"))
		assert.ErrorIs(t, err, domain.ErrInviteInvalid)
		assert.False(t, f.store.data.users[friendID].ProfileCompleted, "rolled back")
		assert.Len(t, f.store.data.fails, 1, "the wrong code still counts")
	})

	t.Run("no code is fine", func(t *testing.T) {
		f := newReferralFixture(t)
		f.addUser(friendID, friendMobile, "", false)
		u, err := f.profiles.SignUp(ctx, friendID, signUp("  "))
		require.NoError(t, err)
		assert.True(t, u.ProfileCompleted)
	})

	t.Run("blocked after too many wrong codes", func(t *testing.T) {
		f := newReferralFixture(t)
		f.addUser(friendID, friendMobile, "", false)
		for range domain.InviteMaxFailuresPerDay {
			_, err := f.profiles.SignUp(ctx, friendID, signUp("ZZZZZZZZ"))
			require.ErrorIs(t, err, domain.ErrInviteInvalid)
		}
		_, err := f.profiles.SignUp(ctx, friendID, signUp("ZZZZZZZZ"))
		assert.ErrorIs(t, err, domain.ErrInviteTooManyAttempts)
	})
}

func TestInviteCodeCollisionDrawsAgain(t *testing.T) {
	draws := []domain.InviteCode{"AAAAAAAA", "AAAAAAAA", "BBBBBBBB"}
	gen := func() (domain.InviteCode, error) {
		c := draws[0]
		draws = draws[1:]
		return c, nil
	}
	f := newReferralFixture(t, WithInviteCodeGenerator(gen))
	assert.Equal(t, domain.InviteCode("AAAAAAAA"), f.code(t, aliceID))
	assert.Equal(t, domain.InviteCode("BBBBBBBB"), f.code(t, bobID))
	assert.Equal(t, domain.InviteCode("AAAAAAAA"), f.code(t, aliceID), "the code is kept")
}

// Promotional SMS outside 9 AM to 9 PM IST are rejected by the operators, so they are handed over to be sent at 9 AM.
func TestReferAndRemindAtNightAreHeldUntilNineAM(t *testing.T) {
	f := newReferralFixture(t)
	f.clock.now = time.Date(2027, 1, 5, 23, 30, 0, 0, domain.IST)
	nineAM := time.Date(2027, 1, 6, 9, 0, 0, 0, domain.IST)

	res := f.refer(t, aliceID, friendMobile)
	assert.True(t, res.SMSSent)
	require.NotNil(t, res.SMSScheduledAt)
	assert.True(t, res.SMSScheduledAt.Equal(nineAM))
	require.Len(t, f.sms.sent, 1)
	assert.True(t, f.sms.sent[0].sendAt.Equal(nineAM))

	f.clock.now = time.Date(2027, 1, 7, 6, 0, 0, 0, domain.IST) // a day later, before opening
	rem, err := f.svc.Remind(ctx, aliceID, res.Referral.Referral.ID)
	require.NoError(t, err)
	require.True(t, rem.SMSSent)
	require.NotNil(t, rem.SMSScheduledAt)
	assert.True(t, rem.SMSScheduledAt.Equal(time.Date(2027, 1, 7, 9, 0, 0, 0, domain.IST)))
	assert.True(t, f.sms.sent[1].sendAt.Equal(*rem.SMSScheduledAt))
}

func TestReferHeldSMSThatFailsIsNotReportedAsScheduled(t *testing.T) {
	f := newReferralFixture(t)
	f.clock.now = time.Date(2027, 1, 5, 2, 0, 0, 0, domain.IST)
	f.sms.fail = errors.New("vendor down")

	res := f.refer(t, aliceID, friendMobile)
	assert.False(t, res.SMSSent)
	assert.Nil(t, res.SMSScheduledAt)
}
