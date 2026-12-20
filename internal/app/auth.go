// Package app holds the use cases. Each service orchestrates domain rules over the ports; none knows HTTP or SQL.
package app

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/Infinite-Locus-Product/wiab-be/internal/app/port"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

type AuthConfig struct {
	OTPPepper  string
	AccessTTL  time.Duration
	RefreshTTL time.Duration
}

type AuthService struct {
	store   port.Store
	sms     port.OTPSender
	tokens  port.TokenIssuer
	secrets port.Secrets
	captcha port.CaptchaVerifier
	clock   port.Clock
	ids     port.IDGenerator
	cfg     AuthConfig
	newOTP  func() (string, error)
	bypass  domain.OTPBypass
	links   port.LoginLinkStore
}

type AuthOption func(*AuthService)

// WithOTPGenerator swaps the code generator; used for a fixed code in non-production environments.
func WithOTPGenerator(f func() (string, error)) AuthOption {
	return func(a *AuthService) { a.newOTP = f }
}

// WithOTPBypass registers QA numbers that log in with a fixed OTP and never trigger an SMS.
func WithOTPBypass(b domain.OTPBypass) AuthOption { return func(a *AuthService) { a.bypass = b } }

// WithLoginLinks turns on sign-in with WhatsApp Participate Now links.
func WithLoginLinks(l port.LoginLinkStore) AuthOption { return func(a *AuthService) { a.links = l } }

func NewAuthService(store port.Store, sms port.OTPSender, tokens port.TokenIssuer, secrets port.Secrets,
	captcha port.CaptchaVerifier, clock port.Clock, ids port.IDGenerator, cfg AuthConfig, opts ...AuthOption) *AuthService {
	a := &AuthService{store: store, sms: sms, tokens: tokens, secrets: secrets, captcha: captcha, clock: clock, ids: ids,
		cfg: cfg, newOTP: domain.NewOTPCode}
	for _, o := range opts {
		o(a)
	}
	return a
}

// GuestPassTTL is how long a guest pass plays for; the page asks for a new one when it runs out.
const GuestPassTTL = 12 * time.Hour

// GuestPass lets a visitor play Fresh Tap without logging in.
type GuestPass struct {
	AccessToken     string
	AccessExpiresAt time.Time
}

// GuestPass mints a pass for a throwaway player id. No user row: the game marks the runs as guest runs.
func (s *AuthService) GuestPass() (*GuestPass, error) {
	token, err := s.tokens.Issue(s.ids.NewID(), port.TokenGuest, GuestPassTTL)
	if err != nil {
		return nil, domain.Internal("could not sign guest pass", err)
	}
	return &GuestPass{AccessToken: token, AccessExpiresAt: s.clock.Now().Add(GuestPassTTL)}, nil
}

// Session is what a successful login hands the client.
type Session struct {
	User             domain.User
	AccessToken      string
	AccessExpiresAt  time.Time
	RefreshToken     string
	RefreshExpiresAt time.Time
	// IsNewUser is true until sign up (name, avatar, terms) is done; the client shows the sign-up step.
	IsNewUser bool
}

// RequestOTP sends a fresh code to the mobile, within the resend and hourly limits.
func (s *AuthService) RequestOTP(ctx context.Context, rawMobile, captchaToken, remoteIP string) error {
	mobile, err := domain.ParseMobile(rawMobile)
	if err != nil {
		return err
	}
	if _, isBypass := s.bypass.Code(mobile); isBypass {
		return nil // nothing to send: the number logs in with its fixed OTP
	}
	if err := s.captcha.Verify(ctx, captchaToken, port.CaptchaLogin, remoteIP); err != nil {
		return err
	}
	now := s.clock.Now()
	repos := s.store.Repos()

	last, err := repos.OTPs.Latest(ctx, mobile)
	if err != nil {
		return err
	}
	sent, err := repos.OTPs.CountSince(ctx, mobile, now.Add(-domain.OTPRateWindow))
	if err != nil {
		return err
	}
	if err := domain.CheckResend(last, sent, now); err != nil {
		return err
	}

	code, err := s.newOTP()
	if err != nil {
		return domain.Internal("could not generate OTP", err)
	}
	challenge := &domain.OTPChallenge{
		ID: s.ids.NewID(), Mobile: mobile, CodeHash: domain.HashOTP(s.cfg.OTPPepper, mobile, code),
		ExpiresAt: now.Add(domain.OTPTTL), CreatedAt: now,
	}
	if err := repos.OTPs.Create(ctx, challenge); err != nil {
		return err
	}
	if err := s.sms.Send(ctx, mobile, code); err != nil {
		slog.ErrorContext(ctx, "otp send failed", "mobile", mobile.Masked(), "error", err)
		// Forget the challenge so a failed send neither starts the cooldown nor counts against the hourly allowance.
		if delErr := repos.OTPs.Delete(context.WithoutCancel(ctx), challenge.ID); delErr != nil {
			slog.ErrorContext(ctx, "could not discard unsent otp", "error", delErr)
		}
		return domain.Unavailable("We couldn't send the OTP. Please try again in a moment.")
	}
	return nil
}

// VerifyOTP checks the code and signs the user in, creating the account only now that the OTP succeeded.
func (s *AuthService) VerifyOTP(ctx context.Context, rawMobile, code string) (*Session, error) {
	mobile, err := domain.ParseMobile(rawMobile)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	repos := s.store.Repos()

	if _, isBypass := s.bypass.Code(mobile); isBypass {
		if !s.bypass.Matches(mobile, code) {
			return nil, domain.Validation(domain.CodeOTPInvalid, "the OTP you entered is incorrect")
		}
	} else if err := s.checkOTP(ctx, repos, mobile, code, now); err != nil {
		return nil, err
	}

	user, _, err := repos.Users.GetOrCreate(ctx, mobile, now)
	if err != nil {
		return nil, err
	}
	if err := user.EnsureActive(); err != nil {
		return nil, err
	}
	user.LastLoginAt = &now
	if err := repos.Users.Save(ctx, user); err != nil {
		return nil, err
	}
	return s.issueSession(ctx, repos, user, now)
}

// checkOTP verifies a code against the latest challenge and records the attempt either way.
func (s *AuthService) checkOTP(ctx context.Context, repos port.Repositories, mobile domain.Mobile, code string, now time.Time) error {
	challenge, err := repos.OTPs.Latest(ctx, mobile)
	if err != nil {
		return err
	}
	if challenge == nil {
		return domain.Validation(domain.CodeOTPExpired, "this OTP has expired, request a new one")
	}
	verifyErr := challenge.Verify(s.cfg.OTPPepper, code, now)
	if err := repos.OTPs.Save(ctx, challenge); err != nil {
		return err
	}
	return verifyErr
}

// LoginWithLink exchanges a one-time WhatsApp Participate Now token for a session. Expired, used and unknown tokens
// get the same answer.
func (s *AuthService) LoginWithLink(ctx context.Context, token string) (*Session, error) {
	if s.links == nil {
		return nil, domain.Unavailable("signing in with a link is not available right now")
	}
	now := s.clock.Now()
	userID, err := s.links.Consume(ctx, s.secrets.Hash(token), now)
	if err != nil {
		return nil, err
	}
	if userID == "" {
		return nil, domain.Unauthorized(domain.CodeLinkInvalid, "this link has expired or was already used")
	}
	repos := s.store.Repos()
	user, err := repos.Users.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if err := user.EnsureActive(); err != nil {
		return nil, err
	}
	user.LastLoginAt = &now
	if err := repos.Users.Save(ctx, user); err != nil {
		return nil, err
	}
	return s.issueSession(ctx, repos, user, now)
}

// Refresh rotates the refresh token. Presenting an already-used token revokes the whole family.
func (s *AuthService) Refresh(ctx context.Context, rawRefresh string) (*Session, error) {
	now := s.clock.Now()
	repos := s.store.Repos()
	invalid := domain.Unauthorized(domain.CodeTokenInvalid, "session expired, please log in again")

	stored, err := repos.RefreshTokens.GetByHash(ctx, s.secrets.Hash(rawRefresh))
	if err != nil {
		if errors.Is(err, domain.NotFound("")) {
			return nil, invalid
		}
		return nil, err
	}
	if stored.RevokedAt != nil {
		if err := repos.RefreshTokens.RevokeAllForUser(ctx, stored.UserID, now); err != nil {
			slog.ErrorContext(ctx, "could not revoke a reused refresh token family", "error", err)
		}
		return nil, invalid
	}
	if now.After(stored.ExpiresAt) {
		return nil, invalid
	}
	user, err := repos.Users.GetByID(ctx, stored.UserID)
	if err != nil {
		return nil, err
	}
	if err := user.EnsureActive(); err != nil {
		return nil, err
	}
	if err := repos.RefreshTokens.Revoke(ctx, stored.ID, now); err != nil {
		return nil, err
	}
	return s.issueSession(ctx, repos, user, now)
}

// Logout revokes the presented refresh token; an unknown token is already logged out.
func (s *AuthService) Logout(ctx context.Context, rawRefresh string) error {
	repos := s.store.Repos()
	stored, err := repos.RefreshTokens.GetByHash(ctx, s.secrets.Hash(rawRefresh))
	if err != nil {
		if errors.Is(err, domain.NotFound("")) {
			return nil
		}
		return err
	}
	return repos.RefreshTokens.Revoke(ctx, stored.ID, s.clock.Now())
}

func (s *AuthService) issueSession(ctx context.Context, repos port.Repositories, user *domain.User, now time.Time) (*Session, error) {
	access, err := s.tokens.Issue(user.ID, port.TokenUser, s.cfg.AccessTTL)
	if err != nil {
		return nil, domain.Internal("could not sign access token", err)
	}
	refresh, err := s.secrets.Random(32)
	if err != nil {
		return nil, domain.Internal("could not create refresh token", err)
	}
	refreshExp := now.Add(s.cfg.RefreshTTL)
	err = repos.RefreshTokens.Create(ctx, &port.RefreshToken{
		ID: s.ids.NewID(), UserID: user.ID, TokenHash: s.secrets.Hash(refresh), ExpiresAt: refreshExp, CreatedAt: now,
	})
	if err != nil {
		return nil, err
	}
	return &Session{
		User: *user, AccessToken: access, AccessExpiresAt: now.Add(s.cfg.AccessTTL),
		RefreshToken: refresh, RefreshExpiresAt: refreshExp, IsNewUser: !user.ProfileCompleted,
	}, nil
}
