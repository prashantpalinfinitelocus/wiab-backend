package app

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/Infinite-Locus-Product/wiab-be/internal/app/port"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

// PartnerRegistry maps a partner id to its sign-in adapter. Adding a partner is one adapter plus one Register.
type PartnerRegistry struct {
	partners map[domain.PartnerID]port.PartnerSSO
}

func NewPartnerRegistry() *PartnerRegistry {
	return &PartnerRegistry{partners: map[domain.PartnerID]port.PartnerSSO{}}
}

// Register adds a partner. Registering an id twice is a wiring bug, so it panics at start rather than shadowing.
func (r *PartnerRegistry) Register(id domain.PartnerID, p port.PartnerSSO) *PartnerRegistry {
	if _, dup := r.partners[id]; dup {
		panic(fmt.Sprintf("partner %q registered twice", id))
	}
	r.partners[id] = p
	return r
}

func (r *PartnerRegistry) get(id domain.PartnerID) (port.PartnerSSO, bool) {
	p, ok := r.partners[id]
	return p, ok
}

// PartnerService hands a signed-in player over to a partner site already logged in as the same person.
type PartnerService struct {
	store    port.Store
	limiter  port.RateLimiter
	partners *PartnerRegistry
}

func NewPartnerService(store port.Store, limiter port.RateLimiter, partners *PartnerRegistry) *PartnerService {
	return &PartnerService{store: store, limiter: limiter, partners: partners}
}

// Login returns the partner URL that signs the player in there with their mobile and name.
func (s *PartnerService) Login(ctx context.Context, userID string, partnerID domain.PartnerID) (string, error) {
	partner, ok := s.partners.get(partnerID)
	if !ok {
		return "", domain.ErrPartnerUnknown
	}
	if err := s.allow(ctx, userID, partnerID); err != nil {
		return "", err
	}
	u, err := s.store.Repos().Users.GetByID(ctx, userID)
	if err != nil {
		return "", err
	}
	if err := u.EnsureActive(); err != nil {
		return "", err
	}
	if err := u.EnsureProfile(); err != nil {
		return "", err
	}
	redirect, err := partner.Login(ctx, u.Mobile, domain.PartnerDisplayName(u.Name))
	if err != nil {
		return "", err
	}
	slog.InfoContext(ctx, "partner sign-in started", "partner", domain.LogSafe(string(partnerID)), "mobile", u.Mobile.Masked())
	return redirect, nil
}

// allow caps partner logins per player. A limiter outage lets the request through, like the route limits.
func (s *PartnerService) allow(ctx context.Context, userID string, partnerID domain.PartnerID) error {
	key := "partner_sso:" + string(partnerID) + ":u:" + userID
	ok, _, err := s.limiter.Allow(ctx, key, domain.PartnerSSOPerUserLimit, domain.PartnerSSOPerUserWindow)
	if err != nil {
		slog.WarnContext(ctx, "rate limiter unavailable", "error", err)
		return nil
	}
	if !ok {
		return domain.ErrPartnerRateLimited
	}
	return nil
}
