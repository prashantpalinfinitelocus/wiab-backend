package app

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

var (
	jpeg = append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, make([]byte, 64)...)
	png  = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)
)

func awardsFixture(t *testing.T) (*AwardService, *memFiles, *fakeClock, *domain.Award) {
	t.Helper()
	store := newMemStore()
	store.data.users["u1"] = domain.User{ID: "u1", Name: "Rhea Sharma", Mobile: "9868792354"}
	files := &memFiles{}
	clock := &fakeClock{now: time.Date(2026, 12, 16, 10, 0, 0, 0, domain.IST)}
	s := NewAwardService(store, files, clock, &seqIDs{})
	a, err := s.Grant(context.Background(), "9868792354", "lolla_pass", "Daily winner, 15 Dec")
	require.NoError(t, err)
	return s, files, clock, a
}

func goodClaim() ClaimInput {
	return ClaimInput{Details: domain.ClaimDetails{Name: "Rhea  Sharma", Email: "Rhea.Sharma@Gmail.com",
		Address1: "Flat 12, Sea View Apartments", Address2: "Carter Road, Bandra West", Pincode: "400050",
		City: "Mumbai", State: "Maharashtra", Consent: true}, IDFront: jpeg, IDBack: png}
}

func TestClaimStoresIDAndIssuesTicket(t *testing.T) {
	s, files, _, a := awardsFixture(t)
	assert.Equal(t, a.AwardedAt.Add(72*time.Hour), a.ClaimBy)

	got, err := s.Claim(context.Background(), "u1", a.ID, goodClaim())
	require.NoError(t, err)
	assert.Equal(t, domain.AwardClaimed, got.StatusAt(time.Now()))
	assert.Regexp(t, `^SPR-[A-Z0-9]{8}$`, got.TicketCode)
	assert.Equal(t, "Rhea Sharma", got.Claim.Name)
	assert.Equal(t, "rhea.sharma@gmail.com", got.Claim.Email)
	assert.Contains(t, files.files, "claims/u1/"+a.ID+"/id-front.jpg")
	assert.Contains(t, files.files, "claims/u1/"+a.ID+"/id-back.png")

	_, err = s.Claim(context.Background(), "u1", a.ID, goodClaim())
	assert.ErrorIs(t, err, domain.Conflict(domain.CodeAwardClaimed, ""), "a prize is claimed once")
}

func TestClaimAfterTheWindowIsForfeited(t *testing.T) {
	s, files, clock, a := awardsFixture(t)
	clock.advance(72 * time.Hour)
	_, err := s.Claim(context.Background(), "u1", a.ID, goodClaim())
	assert.ErrorIs(t, err, domain.Conflict(domain.CodeAwardForfeited, ""))
	assert.Empty(t, files.files, "nothing is stored for a closed claim")
	list, err := s.Awards(context.Background(), "u1")
	require.NoError(t, err)
	assert.Equal(t, domain.AwardForfeited, list[0].StatusAt(clock.now))
}

func TestClaimRejectsBadInput(t *testing.T) {
	s, files, _, a := awardsFixture(t)
	cases := map[string]func(*ClaimInput){
		"name with digits": func(c *ClaimInput) { c.Details.Name = "Rhea@123" },
		"bad email":        func(c *ClaimInput) { c.Details.Email = "rhea.sharma@gmail" },
		"no address 2":     func(c *ClaimInput) { c.Details.Address2 = " " },
		"short pin":        func(c *ClaimInput) { c.Details.Pincode = "40005" },
		"no consent":       func(c *ClaimInput) { c.Details.Consent = false },
		"no back photo":    func(c *ClaimInput) { c.IDBack = nil },
		"not an image":     func(c *ClaimInput) { c.IDFront = []byte("%PDF-1.7 not a photo") },
		"too big":          func(c *ClaimInput) { c.IDFront = append(jpeg, make([]byte, domain.MaxIDImageBytes)...) },
	}
	for name, mutate := range cases {
		in := goodClaim()
		mutate(&in)
		_, err := s.Claim(context.Background(), "u1", a.ID, in)
		assert.Error(t, err, name)
	}
	_, err := s.Claim(context.Background(), "someone-else", a.ID, goodClaim())
	assert.Error(t, err, "only the winner can claim")
	assert.Empty(t, files.files)
}

func TestGrantNeedsAKnownPlayerAndPrize(t *testing.T) {
	s, _, _, _ := awardsFixture(t)
	_, err := s.Grant(context.Background(), "9000000009", "lolla_pass", "")
	assert.Error(t, err)
	_, err = s.Grant(context.Background(), "9868792354", "yacht", "")
	assert.Error(t, err)
}
