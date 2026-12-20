package postgres

import (
	"time"

	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

type userModel struct {
	ID               string            `gorm:"type:uuid;primaryKey"`
	Mobile           string            `gorm:"size:10;not null;uniqueIndex"`
	Name             string            `gorm:"size:80"`
	Email            string            `gorm:"size:254;index"`
	Avatar           string            `gorm:"size:20"`
	City             string            `gorm:"size:60"`
	Address1         string            `gorm:"size:120;not null;default:''"`
	Address2         string            `gorm:"size:120;not null;default:''"`
	Landmark         string            `gorm:"size:120;not null;default:''"`
	Pincode          string            `gorm:"size:6;not null;default:''"`
	State            string            `gorm:"size:120;not null;default:''"`
	DateOfBirth      string            `gorm:"size:10"`
	Gender           string            `gorm:"size:20"`
	Preferences      map[string]string `gorm:"type:jsonb;serializer:json"`
	Status           string            `gorm:"size:16;not null;default:active"`
	Points           int               `gorm:"not null;default:0;check:chk_users_points,points >= 0"`
	TermsAcceptedAt  *time.Time
	ProfileCompleted bool `gorm:"not null;default:false"`
	LastLoginAt      *time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

func (userModel) TableName() string { return "users" }

func (m userModel) toDomain() *domain.User {
	return &domain.User{
		ID: m.ID, Mobile: domain.Mobile(m.Mobile), Name: m.Name, Email: m.Email, Avatar: m.Avatar, City: m.City,
		Address:     domain.Address{Line1: m.Address1, Line2: m.Address2, Landmark: m.Landmark, Pincode: m.Pincode, State: m.State},
		DateOfBirth: m.DateOfBirth, Gender: m.Gender, Preferences: m.Preferences, Status: domain.UserStatus(m.Status),
		TermsAcceptedAt: m.TermsAcceptedAt, ProfileCompleted: m.ProfileCompleted, LastLoginAt: m.LastLoginAt,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

type otpModel struct {
	ID         string `gorm:"type:uuid;primaryKey"`
	Mobile     string `gorm:"size:10;not null;index:idx_otps_mobile_created,priority:1"`
	CodeHash   string `gorm:"size:64;not null"`
	ExpiresAt  time.Time
	Attempts   int
	ConsumedAt *time.Time
	CreatedAt  time.Time `gorm:"index:idx_otps_mobile_created,priority:2"`
}

func (otpModel) TableName() string { return "otp_challenges" }

type refreshTokenModel struct {
	ID        string `gorm:"type:uuid;primaryKey"`
	UserID    string `gorm:"type:uuid;not null;index"`
	TokenHash string `gorm:"size:64;not null;uniqueIndex"`
	ExpiresAt time.Time
	RevokedAt *time.Time
	CreatedAt time.Time
}

func (refreshTokenModel) TableName() string { return "refresh_tokens" }

type gameModel struct {
	ID          string `gorm:"type:uuid;primaryKey"`
	UserID      string `gorm:"type:uuid;not null;index:idx_games_user_day,priority:1"`
	Seed        []byte `gorm:"not null"`
	Day         string `gorm:"size:10;not null;index:idx_games_user_day,priority:2;index:idx_games_board,priority:1"`
	Status      string `gorm:"size:10;not null;index:idx_games_board,priority:2"`
	EndReason   string `gorm:"size:12"`
	Music       string `gorm:"size:16"` // the run's music sequence ID
	StartedAt   time.Time
	PausedAt    *time.Time
	PausedTotal int64 // ms
	Pauses      int
	LastSeq     int
	LastSyncAt  time.Time
	EndedAt     *time.Time
	SettledMs   int
	RevealedMs  int
	Score       int `gorm:"not null;default:0;index:idx_games_board,priority:4,sort:desc"`
	Lives       int
	Streak      int
	BestStreak  int
	Consec      int
	Hits        int
	Wrong       int
	Misses      int
	BonusHits   int
	Rejected    int
	BeatCard    int
	BeatStep    int
	CardHits    []int `gorm:"type:jsonb;serializer:json"`
	LostOn      []int `gorm:"type:jsonb;serializer:json"`
	PlayedMs    int
	Tapped      []string     `gorm:"type:jsonb;serializer:json"`
	Pending     []domain.Tap `gorm:"type:jsonb;serializer:json"`
	Reactions   []int        `gorm:"type:jsonb;serializer:json"`
	Flagged     bool         `gorm:"not null;default:false;index:idx_games_board,priority:3"`
	Guest       bool         `gorm:"not null;default:false"`
	FlagReason  string       `gorm:"size:32"`
	Points      int          `gorm:"not null;default:0"`
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (gameModel) TableName() string { return "game_sessions" }

func gameFromDomain(g *domain.GameSession) *gameModel {
	return &gameModel{
		ID: g.ID, UserID: g.UserID, Seed: g.Seed, Day: g.Day, Status: string(g.Status), EndReason: string(g.EndReason), Music: g.MusicSequence,
		StartedAt: g.StartedAt, PausedAt: g.PausedAt, PausedTotal: g.PausedTotal.Milliseconds(), Pauses: g.Pauses,
		LastSeq: g.LastSeq, LastSyncAt: g.LastSyncAt, EndedAt: g.EndedAt, SettledMs: g.SettledMs, RevealedMs: g.RevealedMs,
		Score: g.Score, Lives: g.Lives, Streak: g.Streak, BestStreak: g.BestStreak, Consec: g.ConsecMisses,
		Hits: g.Hits, Wrong: g.Wrong, Misses: g.Misses, BonusHits: g.BonusHits, Rejected: g.Rejected,
		BeatCard: g.BeatCard, BeatStep: g.BeatStep, CardHits: g.CardHits, LostOn: g.LostOn, PlayedMs: g.PlayedMs,
		Tapped: g.Tapped, Pending: g.Pending, Reactions: g.Reactions, Flagged: g.Flagged, Guest: g.Guest, FlagReason: g.FlagReason,
		Points: g.PointsAwarded, CreatedAt: g.CreatedAt, UpdatedAt: g.UpdatedAt,
	}
}

func (m *gameModel) toDomain() *domain.GameSession {
	return &domain.GameSession{
		ID: m.ID, UserID: m.UserID, Seed: m.Seed, Day: m.Day, Status: domain.GameStatus(m.Status), MusicSequence: m.Music,
		EndReason: domain.GameEndReason(m.EndReason), StartedAt: m.StartedAt, PausedAt: m.PausedAt,
		PausedTotal: time.Duration(m.PausedTotal) * time.Millisecond, Pauses: m.Pauses, LastSeq: m.LastSeq,
		LastSyncAt: m.LastSyncAt, EndedAt: m.EndedAt, SettledMs: m.SettledMs, RevealedMs: m.RevealedMs,
		Score: m.Score, Lives: m.Lives, Streak: m.Streak, BestStreak: m.BestStreak, ConsecMisses: m.Consec,
		Hits: m.Hits, Wrong: m.Wrong, Misses: m.Misses, BonusHits: m.BonusHits, Rejected: m.Rejected,
		BeatCard: m.BeatCard, BeatStep: m.BeatStep, CardHits: m.CardHits, LostOn: m.LostOn, PlayedMs: m.PlayedMs,
		Tapped: m.Tapped, Pending: m.Pending, Reactions: m.Reactions, Flagged: m.Flagged, Guest: m.Guest, FlagReason: m.FlagReason,
		PointsAwarded: m.Points, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

type pointsModel struct {
	ID        string `gorm:"type:uuid;primaryKey"`
	UserID    string `gorm:"type:uuid;not null;index"`
	Points    int    `gorm:"not null"`
	Reason    string `gorm:"size:20;not null"`
	RefID     string `gorm:"size:64;uniqueIndex:idx_points_ref"`
	Day       string `gorm:"size:10;not null"`
	CreatedAt time.Time
}

func (pointsModel) TableName() string { return "points_entries" }

// referralModel is one referred mobile. The unique mobile makes "first referral wins" hold under races.
type referralModel struct {
	ID             string `gorm:"type:uuid;primaryKey"`
	ReferrerID     string `gorm:"type:uuid;not null;index:idx_referrals_referrer_day,priority:1;index:idx_referrals_referrer_created,priority:1"`
	Mobile         string `gorm:"size:10;not null;uniqueIndex"`
	Code           string `gorm:"size:16;not null"`
	Status         string `gorm:"size:10;not null"`
	Day            string `gorm:"size:10;not null;index:idx_referrals_referrer_day,priority:2"`
	ReferredAt     time.Time
	RefereeID      *string `gorm:"type:uuid"`
	AcceptedAt     *time.Time
	Points         int `gorm:"not null;default:0"`
	RemindersSent  int `gorm:"not null;default:0"`
	LastRemindedAt *time.Time
	ReferrerSeen   bool      `gorm:"not null;default:false"`
	CreatedAt      time.Time `gorm:"index:idx_referrals_referrer_created,priority:2,sort:desc"`
	UpdatedAt      time.Time
}

func (referralModel) TableName() string { return "referrals" }

func referralFromDomain(r *domain.Referral) *referralModel {
	var referee *string
	if r.RefereeID != "" {
		referee = &r.RefereeID
	}
	return &referralModel{
		ID: r.ID, ReferrerID: r.ReferrerID, Mobile: r.Mobile.String(), Code: r.Code.String(), Status: string(r.Status),
		Day: r.Day, ReferredAt: r.ReferredAt, RefereeID: referee, AcceptedAt: r.AcceptedAt, Points: r.Points,
		RemindersSent: r.RemindersSent, LastRemindedAt: r.LastRemindedAt, ReferrerSeen: r.ReferrerSeen, CreatedAt: r.ReferredAt,
	}
}

func (m *referralModel) toDomain() *domain.Referral {
	out := &domain.Referral{
		ID: m.ID, ReferrerID: m.ReferrerID, Mobile: domain.Mobile(m.Mobile), Code: domain.InviteCode(m.Code),
		Status: domain.ReferralStatus(m.Status), Day: m.Day, ReferredAt: m.ReferredAt, AcceptedAt: m.AcceptedAt,
		Points: m.Points, RemindersSent: m.RemindersSent, LastRemindedAt: m.LastRemindedAt, ReferrerSeen: m.ReferrerSeen,
	}
	if m.RefereeID != nil {
		out.RefereeID = *m.RefereeID
	}
	return out
}

// inviteCodeModel is a referrer's one invite code: unique per user and unique as a code.
type inviteCodeModel struct {
	UserID    string `gorm:"type:uuid;primaryKey"`
	Code      string `gorm:"size:16;not null;uniqueIndex"`
	CreatedAt time.Time
}

func (inviteCodeModel) TableName() string { return "invite_codes" }

// inviteFailureModel is one wrong invite code, counted per user and IST day.
type inviteFailureModel struct {
	ID        string `gorm:"type:uuid;primaryKey"`
	UserID    string `gorm:"type:uuid;not null;index:idx_invite_failures_user_day,priority:1"`
	Day       string `gorm:"size:10;not null;index:idx_invite_failures_user_day,priority:2"`
	CreatedAt time.Time
}

func (inviteFailureModel) TableName() string { return "invite_failures" }
