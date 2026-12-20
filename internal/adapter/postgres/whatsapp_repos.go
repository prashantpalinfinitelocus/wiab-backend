package postgres

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/Infinite-Locus-Product/wiab-be/internal/app/port"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

// ---- WhatsApp contacts

type waContactModel struct {
	Mobile        string `gorm:"size:10;primaryKey"`
	WAName        string `gorm:"size:80"`
	FirstSourceID string `gorm:"size:32"`
	LastSourceID  string `gorm:"size:32"`
	LastCtwaClid  string `gorm:"size:128"`
	LastAdID      string `gorm:"size:128"`
	LastCampaign  string `gorm:"size:128"`
	Messages      int    `gorm:"not null;default:1"`
	FirstSeenAt   time.Time
	LastSeenAt    time.Time `gorm:"index"`
}

func (waContactModel) TableName() string { return "wa_contacts" }

func (m waContactModel) toDomain() *domain.WAContact {
	return &domain.WAContact{
		Mobile: domain.Mobile(m.Mobile), WAName: m.WAName, FirstSourceID: m.FirstSourceID, LastSourceID: m.LastSourceID,
		LastAd:   domain.WAAd{CtwaClid: m.LastCtwaClid, AdID: m.LastAdID, Campaign: m.LastCampaign},
		Messages: m.Messages, FirstSeenAt: m.FirstSeenAt, LastSeenAt: m.LastSeenAt,
	}
}

// WAContacts implements port.WAContactStore.
type WAContacts struct{ db *gorm.DB }

var _ port.WAContactStore = (*WAContacts)(nil)

func NewWAContacts(db *gorm.DB) *WAContacts { return &WAContacts{db: db} }

// Touch inserts the contact, or bumps the existing one: count, last source, and the name and ad when this message has them.
func (r *WAContacts) Touch(ctx context.Context, c domain.WAContact) (bool, error) {
	isNew := false
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		m := waContactModel{
			Mobile: c.Mobile.String(), WAName: c.WAName, FirstSourceID: c.FirstSourceID, LastSourceID: c.LastSourceID,
			LastCtwaClid: c.LastAd.CtwaClid, LastAdID: c.LastAd.AdID, LastCampaign: c.LastAd.Campaign,
			Messages: 1, FirstSeenAt: c.FirstSeenAt, LastSeenAt: c.LastSeenAt,
		}
		res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&m)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 1 {
			isNew = true
			return nil
		}
		set := map[string]any{
			"messages": gorm.Expr("messages + 1"), "last_seen_at": c.LastSeenAt, "last_source_id": c.LastSourceID,
		}
		if c.WAName != "" {
			set["wa_name"] = c.WAName
		}
		if c.LastAd.Present() {
			set["last_ctwa_clid"], set["last_ad_id"], set["last_campaign"] = c.LastAd.CtwaClid, c.LastAd.AdID, c.LastAd.Campaign
		}
		return tx.Model(&waContactModel{}).Where("mobile = ?", c.Mobile.String()).Updates(set).Error
	})
	return isNew, mapErr(err, "whatsapp contact")
}

func (r *WAContacts) Find(ctx context.Context, mobile domain.Mobile) (*domain.WAContact, error) {
	var m waContactModel
	err := r.db.WithContext(ctx).Where("mobile = ?", mobile.String()).Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, mapErr(err, "whatsapp contact")
	}
	return m.toDomain(), nil
}

// ---- one-time login links

type loginLinkModel struct {
	TokenHash string `gorm:"size:64;primaryKey"`
	UserID    string `gorm:"type:uuid;not null;index"`
	ExpiresAt time.Time
	UsedAt    *time.Time
	CreatedAt time.Time `gorm:"index"`
}

func (loginLinkModel) TableName() string { return "login_links" }

// LoginLinks implements port.LoginLinkStore.
type LoginLinks struct{ db *gorm.DB }

var _ port.LoginLinkStore = (*LoginLinks)(nil)

func NewLoginLinks(db *gorm.DB) *LoginLinks { return &LoginLinks{db: db} }

func (r *LoginLinks) Create(ctx context.Context, l domain.LoginLink) error {
	m := loginLinkModel{TokenHash: l.TokenHash, UserID: l.UserID, ExpiresAt: l.ExpiresAt, CreatedAt: l.CreatedAt}
	return mapErr(r.db.WithContext(ctx).Create(&m).Error, "login link")
}

// Consume marks the link used in one conditional UPDATE, so of two uses at once exactly one wins.
func (r *LoginLinks) Consume(ctx context.Context, tokenHash string, now time.Time) (string, error) {
	var m loginLinkModel
	res := r.db.WithContext(ctx).Model(&m).Clauses(clause.Returning{Columns: []clause.Column{{Name: "user_id"}}}).
		Where("token_hash = ? AND used_at IS NULL AND expires_at > ?", tokenHash, now).
		Update("used_at", now)
	if res.Error != nil {
		return "", mapErr(res.Error, "login link")
	}
	if res.RowsAffected == 0 {
		return "", nil
	}
	return m.UserID, nil
}
