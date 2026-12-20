// Package port holds the interfaces the application layer needs from the outside world.
// Adapters implement them; use cases depend only on these, never on a framework or a driver.
package port

import (
	"context"
	"time"

	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

type Clock interface{ Now() time.Time }

type IDGenerator interface{ NewID() string }

// FileStore keeps private uploads (government ID photos). Keys are slash-separated paths chosen by the caller.
type FileStore interface {
	Put(ctx context.Context, key string, data []byte, contentType string) error
}

type OTPSender interface {
	Send(ctx context.Context, mobile domain.Mobile, code string) error
}

// ReferralSMSSender delivers the friend's invite and its reminders. Each is its own message so a vendor can map it to
// its own registered (DLT) template. sendAt holds the message until then (zero: send now); the vendor keeps it, so a
// held SMS needs no job of ours.
type ReferralSMSSender interface {
	SendInvite(ctx context.Context, mobile domain.Mobile, text string, sendAt time.Time) error
	SendReminder(ctx context.Context, mobile domain.Mobile, text string, sendAt time.Time) error
}

type TokenKind string

const (
	TokenUser TokenKind = "user"
	// TokenGuest lets a visitor play Fresh Tap without logging in: its subject is a throwaway id, not a user.
	TokenGuest TokenKind = "guest"
)

type Claims struct {
	Subject   string
	Kind      TokenKind
	ExpiresAt time.Time
}

type TokenIssuer interface {
	Issue(subject string, kind TokenKind, ttl time.Duration) (token string, err error)
	Parse(token string) (Claims, error)
}

// Secrets are random values handed to clients (refresh tokens) or kept server-side (game seeds).
type Secrets interface {
	Random(nBytes int) (string, error)
	Bytes(n int) ([]byte, error)
	Hash(value string) string
}

// CaptchaAction names what a captcha token was minted for, so a token from one form cannot be spent on another.
type CaptchaAction string

const (
	CaptchaLogin     CaptchaAction = "login"
	CaptchaGameStart CaptchaAction = "game_start"
	CaptchaRefer     CaptchaAction = "refer"
)

// CaptchaVerifier checks a token from the browser. A nil error means the caller looks human enough.
type CaptchaVerifier interface {
	Verify(ctx context.Context, token string, action CaptchaAction, remoteIP string) error
}

// RateLimiter counts hits on a key within a window. Allow reports whether this hit is within limit and, if not,
// how long until the window resets.
type RateLimiter interface {
	Allow(ctx context.Context, key string, limit int, window time.Duration) (ok bool, retryAfter time.Duration, err error)
}

// Store is the unit of work: Repos reads and writes outside a transaction; Atomic runs fn in one.
type Store interface {
	Repos() Repositories
	Atomic(ctx context.Context, fn func(r Repositories) error) error
}

type Repositories struct {
	Users         UserRepository
	OTPs          OTPRepository
	RefreshTokens RefreshTokenRepository
	Games         GameRepository
	Points        PointsRepository
	Leaderboard   LeaderboardRepository
	Referrals     ReferralRepository
	InviteCodes   InviteCodeRepository
	InviteFails   InviteFailureRepository
	Awards        AwardRepository
}

// AwardRepository stores prizes won and their claims.
type AwardRepository interface {
	Create(ctx context.Context, a *domain.Award) error
	// ListByUser is the user's prizes, newest first.
	ListByUser(ctx context.Context, userID string) ([]*domain.Award, error)
	// GetForUpdate locks the user's award for a claim; NotFound when it is not theirs.
	GetForUpdate(ctx context.Context, id, userID string) (*domain.Award, error)
	Save(ctx context.Context, a *domain.Award) error
}

type UserRepository interface {
	GetByID(ctx context.Context, id string) (*domain.User, error)
	// GetOrCreate returns the user for the mobile, creating it on first login; created reports which.
	GetOrCreate(ctx context.Context, mobile domain.Mobile, now time.Time) (u *domain.User, created bool, err error)
	// FindByMobile returns the user with the mobile, or nil when there is none.
	FindByMobile(ctx context.Context, mobile domain.Mobile) (*domain.User, error)
	EmailTaken(ctx context.Context, email, exceptUserID string) (bool, error)
	Save(ctx context.Context, u *domain.User) error
}

type OTPRepository interface {
	Create(ctx context.Context, c *domain.OTPChallenge) error
	Latest(ctx context.Context, mobile domain.Mobile) (*domain.OTPChallenge, error)
	CountSince(ctx context.Context, mobile domain.Mobile, since time.Time) (int, error)
	Save(ctx context.Context, c *domain.OTPChallenge) error
	Delete(ctx context.Context, id string) error
}

type RefreshToken struct {
	ID        string
	UserID    string
	TokenHash string
	ExpiresAt time.Time
	RevokedAt *time.Time
	CreatedAt time.Time
}

type RefreshTokenRepository interface {
	Create(ctx context.Context, t *RefreshToken) error
	GetByHash(ctx context.Context, hash string) (*RefreshToken, error)
	Revoke(ctx context.Context, id string, at time.Time) error
	RevokeAllForUser(ctx context.Context, userID string, at time.Time) error
}

type GameRepository interface {
	Create(ctx context.Context, g *domain.GameSession) error
	// GetForUpdate locks the run's row for the rest of the transaction, so parallel syncs apply one at a time.
	GetForUpdate(ctx context.Context, id, userID string) (*domain.GameSession, error)
	// OpenForUser returns the user's runs that are not over yet, locked.
	OpenForUser(ctx context.Context, userID string) ([]*domain.GameSession, error)
	Save(ctx context.Context, g *domain.GameSession) error
	CountStartedOn(ctx context.Context, userID, day string) (int, error)
	CountRewardedOn(ctx context.Context, userID, day string) (int, error)
	BestScore(ctx context.Context, userID, dayPrefix string) (int, error)
	Recent(ctx context.Context, userID string, limit int) ([]*domain.GameSession, error)
}

type PointsRepository interface {
	// Add writes a ledger line and moves the user's balance in the same transaction.
	Add(ctx context.Context, e *domain.PointsEntry) error
	Balance(ctx context.Context, userID string) (int, error)
}

type LeaderboardRepository interface {
	// Top ranks users by their best unflagged score in the period.
	Top(ctx context.Context, days domain.DayRange, limit int) ([]domain.LeaderboardEntry, error)
	// RankOf returns the user's rank and best score, or rank 0 when they have no run in the period.
	RankOf(ctx context.Context, days domain.DayRange, userID string) (rank, best int, err error)
}

type ReferralRepository interface {
	// Create fails with domain.ErrReferAlreadyReferred when the mobile was referred already (first referral wins).
	Create(ctx context.Context, r *domain.Referral) error
	// GetForUpdate returns the referrer's referral, locked for the rest of the transaction, or domain.ErrReferralNotFound.
	GetForUpdate(ctx context.Context, id, referrerID string) (*domain.Referral, error)
	// FindByMobile returns the referral of a mobile (locked inside a transaction), or nil when nobody referred it.
	FindByMobile(ctx context.Context, mobile domain.Mobile) (*domain.Referral, error)
	Save(ctx context.Context, r *domain.Referral) error
	// ListByReferrer returns the referrer's newest referrals first.
	ListByReferrer(ctx context.Context, referrerID string, limit int) ([]*domain.Referral, error)
	CountSentOn(ctx context.Context, referrerID, day string) (int, error)
	CountUnseen(ctx context.Context, referrerID string) (int, error)
	// MarkSeen marks the referrer's accepted referrals as seen.
	MarkSeen(ctx context.Context, referrerID string) error
}

type InviteCodeRepository interface {
	// ForUser returns the user's code, or "" when they have none yet.
	ForUser(ctx context.Context, userID string) (domain.InviteCode, error)
	// Insert stores a code for the user. It does nothing when the user already has one or the code is taken;
	// read ForUser afterwards to see which code won.
	Insert(ctx context.Context, userID string, code domain.InviteCode, now time.Time) error
	// OwnerOf returns the user the code belongs to, or "" when it belongs to nobody.
	OwnerOf(ctx context.Context, code domain.InviteCode) (string, error)
	// Lock holds the user's code row for the rest of the transaction, so their sends are counted one at a time.
	Lock(ctx context.Context, userID string) error
}

// InviteFailureRepository counts wrong invite codes per user and IST day.
type InviteFailureRepository interface {
	Add(ctx context.Context, userID, day string, at time.Time) error
	CountOn(ctx context.Context, userID, day string) (int, error)
}

// PartnerSSO signs a player in to a partner site. Login returns the partner URL that finishes the sign-in in the
// browser (it carries a short-lived, single-use token). It fails with domain.ErrPartnerSSOOff when the partner is
// not configured and domain.ErrPartnerUnavailable when the partner cannot be reached or answers wrongly.
type PartnerSSO interface {
	Login(ctx context.Context, mobile domain.Mobile, name string) (redirectURL string, err error)
}

// WAContactStore records the numbers that message the WhatsApp bot.
type WAContactStore interface {
	// Touch records one message (first and last source, last ad) and reports whether the number is new.
	Touch(ctx context.Context, c domain.WAContact) (isNew bool, err error)
	// Find is the stored contact, or nil when the number never messaged.
	Find(ctx context.Context, mobile domain.Mobile) (*domain.WAContact, error)
}

// LoginLinkStore keeps one-time WhatsApp sign-in links by token hash.
type LoginLinkStore interface {
	Create(ctx context.Context, l domain.LoginLink) error
	// Consume marks the link used and returns its user, or "" when it is unknown, used or expired (one answer for all).
	Consume(ctx context.Context, tokenHash string, now time.Time) (userID string, err error)
}

// WABotCopy is the bot's approved reply text per message key and language.
type WABotCopy interface {
	Reply(key string, lang domain.WALanguage) (text, imageURL string, enabled bool)
}
