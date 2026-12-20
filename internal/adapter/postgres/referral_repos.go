package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

// ---- referrals

type referralRepo struct{ db *gorm.DB }

// Create relies on the unique mobile: of two referrals of one number at once, only the first is saved.
func (r *referralRepo) Create(ctx context.Context, ref *domain.Referral) error {
	err := mapErr(r.db.WithContext(ctx).Create(referralFromDomain(ref)).Error, "referral")
	if errors.Is(err, domain.Conflict(domain.CodeConflict, "")) {
		return domain.ErrReferAlreadyReferred
	}
	return err
}

func (r *referralRepo) GetForUpdate(ctx context.Context, id, referrerID string) (*domain.Referral, error) {
	if uuid.Validate(id) != nil {
		return nil, domain.ErrReferralNotFound // not a UUID: it can't be a referral, and Postgres would reject the cast
	}
	var m referralModel
	err := lockForUpdate(r.db.WithContext(ctx)).Where("id = ? AND referrer_id = ?", id, referrerID).Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, domain.ErrReferralNotFound
	}
	if err != nil {
		return nil, mapErr(err, "referral")
	}
	return m.toDomain(), nil
}

func (r *referralRepo) FindByMobile(ctx context.Context, mobile domain.Mobile) (*domain.Referral, error) {
	var m referralModel
	err := lockForUpdate(r.db.WithContext(ctx)).Where("mobile = ?", mobile.String()).Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, mapErr(err, "referral")
	}
	return m.toDomain(), nil
}

// Save writes the fields that change after a referral is sent: acceptance and reminders.
func (r *referralRepo) Save(ctx context.Context, ref *domain.Referral) error {
	m := referralFromDomain(ref)
	err := r.db.WithContext(ctx).Model(&referralModel{}).Where("id = ?", ref.ID).Updates(map[string]any{
		"status": m.Status, "referee_id": m.RefereeID, "accepted_at": m.AcceptedAt, "points": m.Points,
		"reminders_sent": m.RemindersSent, "last_reminded_at": m.LastRemindedAt, "referrer_seen": m.ReferrerSeen,
		"updated_at": time.Now(),
	}).Error
	return mapErr(err, "referral")
}

func (r *referralRepo) ListByReferrer(ctx context.Context, referrerID string, limit int) ([]*domain.Referral, error) {
	var ms []referralModel
	err := r.db.WithContext(ctx).Where("referrer_id = ?", referrerID).Order("created_at DESC").Limit(limit).Find(&ms).Error
	if err != nil {
		return nil, mapErr(err, "referral")
	}
	out := make([]*domain.Referral, len(ms))
	for i := range ms {
		out[i] = ms[i].toDomain()
	}
	return out, nil
}

func (r *referralRepo) CountSentOn(ctx context.Context, referrerID, day string) (int, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&referralModel{}).Where("referrer_id = ? AND day = ?", referrerID, day).Count(&n).Error
	return int(n), mapErr(err, "referral")
}

func (r *referralRepo) CountUnseen(ctx context.Context, referrerID string) (int, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&referralModel{}).
		Where("referrer_id = ? AND status = ? AND referrer_seen = false", referrerID, string(domain.ReferralAccepted)).Count(&n).Error
	return int(n), mapErr(err, "referral")
}

func (r *referralRepo) MarkSeen(ctx context.Context, referrerID string) error {
	err := r.db.WithContext(ctx).Model(&referralModel{}).
		Where("referrer_id = ? AND status = ? AND referrer_seen = false", referrerID, string(domain.ReferralAccepted)).
		Updates(map[string]any{"referrer_seen": true, "updated_at": time.Now()}).Error
	return mapErr(err, "referral")
}

// ---- invite codes

type inviteCodeRepo struct{ db *gorm.DB }

func (r *inviteCodeRepo) ForUser(ctx context.Context, userID string) (domain.InviteCode, error) {
	var m inviteCodeModel
	err := r.db.WithContext(ctx).Where("user_id = ?", userID).Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	if err != nil {
		return "", mapErr(err, "invite code")
	}
	return domain.InviteCode(m.Code), nil
}

// Insert uses ON CONFLICT DO NOTHING with no target, so a second code for the user and a taken code are both no-ops.
func (r *inviteCodeRepo) Insert(ctx context.Context, userID string, code domain.InviteCode, now time.Time) error {
	m := inviteCodeModel{UserID: userID, Code: code.String(), CreatedAt: now}
	return mapErr(r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&m).Error, "invite code")
}

func (r *inviteCodeRepo) OwnerOf(ctx context.Context, code domain.InviteCode) (string, error) {
	var m inviteCodeModel
	err := r.db.WithContext(ctx).Where("code = ?", code.String()).Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	if err != nil {
		return "", mapErr(err, "invite code")
	}
	return m.UserID, nil
}

func (r *inviteCodeRepo) Lock(ctx context.Context, userID string) error {
	var m inviteCodeModel
	return mapErr(lockForUpdate(r.db.WithContext(ctx)).Where("user_id = ?", userID).Take(&m).Error, "invite code")
}

// ---- wrong invite codes

type inviteFailureRepo struct{ db *gorm.DB }

func (r *inviteFailureRepo) Add(ctx context.Context, userID, day string, at time.Time) error {
	m := inviteFailureModel{ID: newUUID(), UserID: userID, Day: day, CreatedAt: at}
	return mapErr(r.db.WithContext(ctx).Create(&m).Error, "invite failure")
}

func (r *inviteFailureRepo) CountOn(ctx context.Context, userID, day string) (int, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&inviteFailureModel{}).Where("user_id = ? AND day = ?", userID, day).Count(&n).Error
	return int(n), mapErr(err, "invite failure")
}
