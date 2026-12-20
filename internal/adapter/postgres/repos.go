package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/Infinite-Locus-Product/wiab-be/internal/app/port"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

// ---- users

type userRepo struct{ db *gorm.DB }

func (r *userRepo) GetByID(ctx context.Context, id string) (*domain.User, error) {
	var m userModel
	if err := r.db.WithContext(ctx).Where("id = ?", id).Take(&m).Error; err != nil {
		return nil, mapErr(err, "user")
	}
	return m.toDomain(), nil
}

// GetOrCreate inserts on first login; ON CONFLICT DO NOTHING makes two simultaneous first logins safe.
func (r *userRepo) GetOrCreate(ctx context.Context, mobile domain.Mobile, now time.Time) (*domain.User, bool, error) {
	db := r.db.WithContext(ctx)
	m := userModel{ID: newUUID(), Mobile: mobile.String(), Status: string(domain.UserActive), CreatedAt: now, UpdatedAt: now}
	res := db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "mobile"}}, DoNothing: true}).Create(&m)
	if res.Error != nil {
		return nil, false, mapErr(res.Error, "user")
	}
	if res.RowsAffected == 1 {
		return m.toDomain(), true, nil
	}
	// Read into a fresh struct: m carries the unused new ID, which GORM would add as a primary-key condition.
	var existing userModel
	if err := db.Where("mobile = ?", mobile.String()).Take(&existing).Error; err != nil {
		return nil, false, mapErr(err, "user")
	}
	return existing.toDomain(), false, nil
}

func (r *userRepo) FindByMobile(ctx context.Context, mobile domain.Mobile) (*domain.User, error) {
	var m userModel
	err := r.db.WithContext(ctx).Where("mobile = ?", mobile.String()).Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, mapErr(err, "user")
	}
	return m.toDomain(), nil
}

func (r *userRepo) EmailTaken(ctx context.Context, email, exceptUserID string) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&userModel{}).Where("email = ? AND id <> ?", email, exceptUserID).Count(&n).Error
	return n > 0, mapErr(err, "user")
}

// Save writes the profile fields; the points balance is moved only by the points repository.
func (r *userRepo) Save(ctx context.Context, u *domain.User) error {
	err := r.db.WithContext(ctx).Model(&userModel{}).Where("id = ?", u.ID).Updates(map[string]any{
		"name": u.Name, "email": u.Email, "avatar": u.Avatar, "city": u.City, "address1": u.Address.Line1, "address2": u.Address.Line2, "landmark": u.Address.Landmark,
		"pincode": u.Address.Pincode, "state": u.Address.State, "date_of_birth": u.DateOfBirth,
		"gender": u.Gender, "preferences": jsonValue(u.Preferences), "status": string(u.Status),
		"terms_accepted_at": u.TermsAcceptedAt, "profile_completed": u.ProfileCompleted, "last_login_at": u.LastLoginAt,
		"updated_at": time.Now(),
	}).Error
	return mapErr(err, "user")
}

// ---- OTPs

type otpRepo struct{ db *gorm.DB }

func (r *otpRepo) Create(ctx context.Context, c *domain.OTPChallenge) error {
	return mapErr(r.db.WithContext(ctx).Create(otpFromDomain(c)).Error, "otp")
}

func (r *otpRepo) Latest(ctx context.Context, mobile domain.Mobile) (*domain.OTPChallenge, error) {
	var m otpModel
	err := r.db.WithContext(ctx).Where("mobile = ?", mobile.String()).Order("created_at DESC").Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, mapErr(err, "otp")
	}
	return &domain.OTPChallenge{
		ID: m.ID, Mobile: domain.Mobile(m.Mobile), CodeHash: m.CodeHash, ExpiresAt: m.ExpiresAt, Attempts: m.Attempts,
		ConsumedAt: m.ConsumedAt, CreatedAt: m.CreatedAt,
	}, nil
}

func (r *otpRepo) CountSince(ctx context.Context, mobile domain.Mobile, since time.Time) (int, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&otpModel{}).Where("mobile = ? AND created_at >= ?", mobile.String(), since).Count(&n).Error
	return int(n), mapErr(err, "otp")
}

func (r *otpRepo) Save(ctx context.Context, c *domain.OTPChallenge) error {
	err := r.db.WithContext(ctx).Model(&otpModel{}).Where("id = ?", c.ID).
		Updates(map[string]any{"attempts": c.Attempts, "consumed_at": c.ConsumedAt}).Error
	return mapErr(err, "otp")
}

func (r *otpRepo) Delete(ctx context.Context, id string) error {
	return mapErr(r.db.WithContext(ctx).Where("id = ?", id).Delete(&otpModel{}).Error, "otp")
}

func otpFromDomain(c *domain.OTPChallenge) *otpModel {
	return &otpModel{ID: c.ID, Mobile: c.Mobile.String(), CodeHash: c.CodeHash, ExpiresAt: c.ExpiresAt, Attempts: c.Attempts,
		ConsumedAt: c.ConsumedAt, CreatedAt: c.CreatedAt}
}

// ---- refresh tokens

type refreshRepo struct{ db *gorm.DB }

func (r *refreshRepo) Create(ctx context.Context, t *port.RefreshToken) error {
	m := refreshTokenModel{ID: t.ID, UserID: t.UserID, TokenHash: t.TokenHash, ExpiresAt: t.ExpiresAt, CreatedAt: t.CreatedAt}
	return mapErr(r.db.WithContext(ctx).Create(&m).Error, "refresh token")
}

func (r *refreshRepo) GetByHash(ctx context.Context, hash string) (*port.RefreshToken, error) {
	var m refreshTokenModel
	if err := r.db.WithContext(ctx).Where("token_hash = ?", hash).Take(&m).Error; err != nil {
		return nil, mapErr(err, "refresh token")
	}
	return &port.RefreshToken{ID: m.ID, UserID: m.UserID, TokenHash: m.TokenHash, ExpiresAt: m.ExpiresAt, RevokedAt: m.RevokedAt, CreatedAt: m.CreatedAt}, nil
}

func (r *refreshRepo) Revoke(ctx context.Context, id string, at time.Time) error {
	err := r.db.WithContext(ctx).Model(&refreshTokenModel{}).Where("id = ? AND revoked_at IS NULL", id).Update("revoked_at", at).Error
	return mapErr(err, "refresh token")
}

func (r *refreshRepo) RevokeAllForUser(ctx context.Context, userID string, at time.Time) error {
	err := r.db.WithContext(ctx).Model(&refreshTokenModel{}).Where("user_id = ? AND revoked_at IS NULL", userID).Update("revoked_at", at).Error
	return mapErr(err, "refresh token")
}

// ---- games

type gameRepo struct{ db *gorm.DB }

func (r *gameRepo) Create(ctx context.Context, g *domain.GameSession) error {
	return mapErr(r.db.WithContext(ctx).Create(gameFromDomain(g)).Error, "game")
}

func (r *gameRepo) GetForUpdate(ctx context.Context, id, userID string) (*domain.GameSession, error) {
	if uuid.Validate(id) != nil {
		return nil, domain.NotFound("game") // not a UUID: it can't be a run, and Postgres would reject the cast
	}
	var m gameModel
	err := lockForUpdate(r.db.WithContext(ctx)).Where("id = ? AND user_id = ?", id, userID).Take(&m).Error
	if err != nil {
		return nil, mapErr(err, "game")
	}
	return m.toDomain(), nil
}

func (r *gameRepo) OpenForUser(ctx context.Context, userID string) ([]*domain.GameSession, error) {
	var ms []gameModel
	err := lockForUpdate(r.db.WithContext(ctx)).Where("user_id = ? AND status <> ?", userID, string(domain.GameOver)).Find(&ms).Error
	if err != nil {
		return nil, mapErr(err, "game")
	}
	out := make([]*domain.GameSession, len(ms))
	for i := range ms {
		out[i] = ms[i].toDomain()
	}
	return out, nil
}

func (r *gameRepo) Save(ctx context.Context, g *domain.GameSession) error {
	return mapErr(r.db.WithContext(ctx).Save(gameFromDomain(g)).Error, "game")
}

func (r *gameRepo) CountStartedOn(ctx context.Context, userID, day string) (int, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&gameModel{}).Where("user_id = ? AND day = ?", userID, day).Count(&n).Error
	return int(n), mapErr(err, "game")
}

func (r *gameRepo) CountRewardedOn(ctx context.Context, userID, day string) (int, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&gameModel{}).Where("user_id = ? AND day = ? AND points > 0", userID, day).Count(&n).Error
	return int(n), mapErr(err, "game")
}

func (r *gameRepo) BestScore(ctx context.Context, userID, dayPrefix string) (int, error) {
	var best *int
	err := r.db.WithContext(ctx).Model(&gameModel{}).Select("MAX(score)").
		Where("user_id = ? AND day LIKE ? AND status = ? AND flagged = false", userID, dayPrefix+"%", string(domain.GameOver)).
		Scan(&best).Error
	if err != nil || best == nil {
		return 0, mapErr(err, "game")
	}
	return *best, nil
}

func (r *gameRepo) Recent(ctx context.Context, userID string, limit int) ([]*domain.GameSession, error) {
	var ms []gameModel
	err := r.db.WithContext(ctx).Where("user_id = ? AND status = ?", userID, string(domain.GameOver)).
		Order("ended_at DESC").Limit(limit).Find(&ms).Error
	if err != nil {
		return nil, mapErr(err, "game")
	}
	out := make([]*domain.GameSession, len(ms))
	for i := range ms {
		out[i] = ms[i].toDomain()
	}
	return out, nil
}

// ---- points

type pointsRepo struct{ db *gorm.DB }

// Add relies on the unique ref_id so one run can never pay twice; callers run it inside the run's transaction.
func (r *pointsRepo) Add(ctx context.Context, e *domain.PointsEntry) error {
	db := r.db.WithContext(ctx)
	m := pointsModel{ID: e.ID, UserID: e.UserID, Points: e.Points, Reason: string(e.Reason), RefID: e.RefID, Day: e.Day, CreatedAt: e.CreatedAt}
	if err := db.Create(&m).Error; err != nil {
		return mapErr(err, "points entry")
	}
	err := db.Model(&userModel{}).Where("id = ?", e.UserID).Update("points", gorm.Expr("points + ?", e.Points)).Error
	return mapErr(err, "user")
}

func (r *pointsRepo) Balance(ctx context.Context, userID string) (int, error) {
	var m userModel
	if err := r.db.WithContext(ctx).Select("points").Where("id = ?", userID).Take(&m).Error; err != nil {
		return 0, mapErr(err, "user")
	}
	return m.Points, nil
}

// ---- leaderboard

type leaderboardRepo struct{ db *gorm.DB }

// bests is each user's best unflagged finished score in the period, as a subquery. Guest-pass runs never count.
func (r *leaderboardRepo) bests(ctx context.Context, days domain.DayRange) *gorm.DB {
	return freshSession(r.db.WithContext(ctx)).Model(&gameModel{}).
		Select("user_id, MAX(score) AS best, MIN(ended_at) AS first_at").
		Where("day BETWEEN ? AND ? AND status = ? AND flagged = false AND guest = false AND score > 0", days.From, days.To, string(domain.GameOver)).
		Group("user_id")
}

type boardRow struct {
	UserID string
	Best   int
	Name   string
	Avatar string
}

func (r *leaderboardRepo) Top(ctx context.Context, days domain.DayRange, limit int) ([]domain.LeaderboardEntry, error) {
	var rows []boardRow
	err := r.db.WithContext(ctx).Table("(?) AS b", r.bests(ctx, days)).
		Select("b.user_id, b.best, users.name, users.avatar").
		Joins("JOIN users ON users.id = b.user_id").
		Where("users.status = ?", string(domain.UserActive)).
		Order("b.best DESC, b.first_at ASC").Limit(limit).Scan(&rows).Error
	if err != nil {
		return nil, mapErr(err, "leaderboard")
	}
	out := make([]domain.LeaderboardEntry, len(rows))
	for i, row := range rows {
		out[i] = domain.LeaderboardEntry{Rank: i + 1, UserID: row.UserID, Name: domain.PublicName(row.Name), Avatar: row.Avatar, BestScore: row.Best}
	}
	return out, nil
}

func (r *leaderboardRepo) RankOf(ctx context.Context, days domain.DayRange, userID string) (int, int, error) {
	var mine *int
	err := freshSession(r.db.WithContext(ctx)).Table("(?) AS b", r.bests(ctx, days)).
		Select("b.best").Where("b.user_id = ?", userID).Scan(&mine).Error
	if err != nil || mine == nil {
		return 0, 0, mapErr(err, "leaderboard")
	}
	var ahead int64
	err = freshSession(r.db.WithContext(ctx)).Table("(?) AS b", r.bests(ctx, days)).Where("b.best > ?", *mine).Count(&ahead).Error
	if err != nil {
		return 0, 0, mapErr(err, "leaderboard")
	}
	return int(ahead) + 1, *mine, nil
}
