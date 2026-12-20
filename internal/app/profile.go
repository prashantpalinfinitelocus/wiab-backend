package app

import (
	"context"
	"strings"

	"github.com/Infinite-Locus-Product/wiab-be/internal/app/port"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

type ProfileService struct {
	store   port.Store
	clock   port.Clock
	invites inviteApplier
}

// inviteApplier applies an optional invite code during sign up. ReferralService implements it.
type inviteApplier interface {
	CheckInviteAttempts(ctx context.Context, userID string) error
	ApplyInvite(ctx context.Context, r port.Repositories, u *domain.User, rawCode string) error
	RecordInviteFailure(ctx context.Context, userID string, err error)
}

type ProfileOption func(*ProfileService)

// WithInvites lets sign up accept an invite code; without it a non-empty code is rejected as invalid.
func WithInvites(a inviteApplier) ProfileOption { return func(s *ProfileService) { s.invites = a } }

func NewProfileService(store port.Store, clock port.Clock, opts ...ProfileOption) *ProfileService {
	s := &ProfileService{store: store, clock: clock}
	for _, o := range opts {
		o(s)
	}
	return s
}

func (s *ProfileService) Get(ctx context.Context, userID string) (*domain.User, error) {
	return s.store.Repos().Users.GetByID(ctx, userID)
}

// SignUp completes the first-time profile after the OTP login. A non-empty invite code is applied in the same
// transaction, so a wrong code fails the whole sign up and the form can show why.
func (s *ProfileService) SignUp(ctx context.Context, userID string, in domain.SignUp) (*domain.User, error) {
	code := strings.TrimSpace(in.InviteCode)
	if code == "" {
		return s.update(ctx, userID, in.Email, func(_ port.Repositories, u *domain.User) error { return u.Complete(in, s.clock.Now()) })
	}
	if s.invites == nil {
		return nil, domain.ErrInviteInvalid
	}
	if err := s.invites.CheckInviteAttempts(ctx, userID); err != nil {
		return nil, err
	}
	u, err := s.update(ctx, userID, in.Email, func(r port.Repositories, u *domain.User) error {
		if err := u.Complete(in, s.clock.Now()); err != nil {
			return err
		}
		return s.invites.ApplyInvite(ctx, r, u, code)
	})
	s.invites.RecordInviteFailure(ctx, userID, err)
	return u, err
}

// Update changes the personal details tab.
func (s *ProfileService) Update(ctx context.Context, userID string, in domain.ProfileUpdate) (*domain.User, error) {
	return s.update(ctx, userID, in.Email, func(_ port.Repositories, u *domain.User) error {
		if err := u.EnsureProfile(); err != nil {
			return err
		}
		return u.UpdateProfile(in)
	})
}

// SavePreferences merges answers to the profile questions.
func (s *ProfileService) SavePreferences(ctx context.Context, userID string, answers map[string]string) (*domain.User, error) {
	if err := domain.ValidatePreferences(answers); err != nil {
		return nil, err
	}
	return s.update(ctx, userID, "", func(_ port.Repositories, u *domain.User) error {
		if u.Preferences == nil {
			u.Preferences = map[string]string{}
		}
		for k, v := range answers {
			u.Preferences[k] = v
		}
		return nil
	})
}

func (s *ProfileService) update(ctx context.Context, userID, email string, change func(port.Repositories, *domain.User) error) (*domain.User, error) {
	var out *domain.User
	err := s.store.Atomic(ctx, func(r port.Repositories) error {
		u, err := r.Users.GetByID(ctx, userID)
		if err != nil {
			return err
		}
		if err := u.EnsureActive(); err != nil {
			return err
		}
		if err := change(r, u); err != nil {
			return err
		}
		if u.Email != "" && email != "" {
			taken, err := r.Users.EmailTaken(ctx, u.Email, u.ID)
			if err != nil {
				return err
			}
			if taken {
				return domain.Conflict(domain.CodeEmailTaken, "this email is already in use")
			}
		}
		u.UpdatedAt = s.clock.Now()
		if err := r.Users.Save(ctx, u); err != nil {
			return err
		}
		out = u
		return nil
	})
	return out, err
}
