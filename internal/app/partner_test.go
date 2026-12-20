package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

type partnerCall struct {
	mobile domain.Mobile
	name   string
}

type fakePartner struct {
	redirect string
	err      error
	calls    []partnerCall
}

func (f *fakePartner) Login(_ context.Context, m domain.Mobile, name string) (string, error) {
	f.calls = append(f.calls, partnerCall{m, name})
	return f.redirect, f.err
}

// countingLimiter allows limit hits per key and ignores the window; err makes it look unavailable.
type countingLimiter struct {
	hits map[string]int
	err  error
}

func (l *countingLimiter) Allow(_ context.Context, key string, limit int, _ time.Duration) (bool, time.Duration, error) {
	if l.err != nil {
		return true, 0, l.err
	}
	l.hits[key]++
	return l.hits[key] <= limit, time.Minute, nil
}

const testPartnerRedirect = "https://jiab.example?sso_token=t0k3n"

type partnerFixture struct {
	store   *memStore
	partner *fakePartner
	limiter *countingLimiter
	svc     *PartnerService
}

func newPartnerFixture() *partnerFixture {
	f := &partnerFixture{store: newMemStore(), partner: &fakePartner{redirect: testPartnerRedirect},
		limiter: &countingLimiter{hits: map[string]int{}}}
	f.svc = NewPartnerService(f.store, f.limiter, NewPartnerRegistry().Register(domain.PartnerJIAB, f.partner))
	f.store.data.users[aliceID] = domain.User{ID: aliceID, Mobile: aliceMobile, Name: "Alice Rao", Status: domain.UserActive, ProfileCompleted: true}
	return f
}

func TestPartnerLoginSendsMobileAndName(t *testing.T) {
	f := newPartnerFixture()
	got, err := f.svc.Login(ctx, aliceID, domain.PartnerJIAB)
	require.NoError(t, err)
	assert.Equal(t, testPartnerRedirect, got)
	assert.Equal(t, []partnerCall{{aliceMobile, "Alice Rao"}}, f.partner.calls)
}

func TestPartnerLoginFallsBackOnShortName(t *testing.T) {
	f := newPartnerFixture()
	u := f.store.data.users[aliceID]
	u.Name = " A "
	f.store.data.users[aliceID] = u
	_, err := f.svc.Login(ctx, aliceID, domain.PartnerJIAB)
	require.NoError(t, err)
	assert.Equal(t, domain.PartnerFallbackName, f.partner.calls[0].name)
}

func TestPartnerLoginRejects(t *testing.T) {
	cases := []struct {
		name    string
		partner domain.PartnerID
		user    func(u *domain.User)
		want    error
	}{
		{name: "unknown partner", partner: "zomato", want: domain.ErrPartnerUnknown},
		{name: "blocked user", partner: domain.PartnerJIAB, user: func(u *domain.User) { u.Status = domain.UserBlocked }, want: &domain.Error{Code: domain.CodeAccountBlocked}},
		{name: "profile incomplete", partner: domain.PartnerJIAB, user: func(u *domain.User) { u.ProfileCompleted = false }, want: &domain.Error{Code: domain.CodeProfileIncomplete}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newPartnerFixture()
			if tc.user != nil {
				u := f.store.data.users[aliceID]
				tc.user(&u)
				f.store.data.users[aliceID] = u
			}
			_, err := f.svc.Login(ctx, aliceID, tc.partner)
			assert.ErrorIs(t, err, tc.want)
			assert.Empty(t, f.partner.calls)
		})
	}
}

func TestPartnerLoginUnknownUser(t *testing.T) {
	f := newPartnerFixture()
	_, err := f.svc.Login(ctx, "ghost", domain.PartnerJIAB)
	assert.Equal(t, domain.KindNotFound, domain.AsError(err).Kind)
}

func TestPartnerLoginPassesPartnerErrors(t *testing.T) {
	for _, want := range []error{domain.ErrPartnerSSOOff, domain.ErrPartnerUnavailable} {
		f := newPartnerFixture()
		f.partner.err = want
		got, err := f.svc.Login(ctx, aliceID, domain.PartnerJIAB)
		assert.ErrorIs(t, err, want)
		assert.Empty(t, got)
	}
}

func TestPartnerLoginIsRateLimitedPerUser(t *testing.T) {
	f := newPartnerFixture()
	for range domain.PartnerSSOPerUserLimit {
		_, err := f.svc.Login(ctx, aliceID, domain.PartnerJIAB)
		require.NoError(t, err)
	}
	_, err := f.svc.Login(ctx, aliceID, domain.PartnerJIAB)
	assert.ErrorIs(t, err, domain.ErrPartnerRateLimited)
	assert.Len(t, f.partner.calls, domain.PartnerSSOPerUserLimit)
}

func TestPartnerLoginSurvivesLimiterOutage(t *testing.T) {
	f := newPartnerFixture()
	f.limiter.err = errors.New("redis down")
	_, err := f.svc.Login(ctx, aliceID, domain.PartnerJIAB)
	assert.NoError(t, err)
}

func TestPartnerRegistryRejectsDuplicates(t *testing.T) {
	assert.Panics(t, func() {
		NewPartnerRegistry().Register(domain.PartnerJIAB, &fakePartner{}).Register(domain.PartnerJIAB, &fakePartner{})
	})
}
