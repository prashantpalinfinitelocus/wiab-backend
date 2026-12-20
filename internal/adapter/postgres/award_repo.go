package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

// ---- awards (prizes won and their claims)

type awardModel struct {
	ID         string    `gorm:"type:uuid;primaryKey"`
	UserID     string    `gorm:"type:uuid;not null;index:idx_awards_user_awarded,priority:1"`
	Kind       string    `gorm:"size:32;not null"`
	Label      string    `gorm:"size:120;not null;default:''"`
	AwardedAt  time.Time `gorm:"not null;index:idx_awards_user_awarded,priority:2,sort:desc"`
	ClaimBy    time.Time `gorm:"not null"`
	ClaimedAt  *time.Time
	TicketCode *string `gorm:"size:24;uniqueIndex"`
	// The claim: delivery details and where the ID photos are stored. Empty until claimed.
	Name       string `gorm:"size:60;not null;default:''"`
	Email      string `gorm:"size:254;not null;default:''"`
	Address1   string `gorm:"size:120;not null;default:''"`
	Address2   string `gorm:"size:120;not null;default:''"`
	Landmark   string `gorm:"size:120;not null;default:''"`
	Pincode    string `gorm:"size:6;not null;default:''"`
	City       string `gorm:"size:120;not null;default:''"`
	State      string `gorm:"size:120;not null;default:''"`
	IDFrontKey string `gorm:"size:200;not null;default:''"`
	IDBackKey  string `gorm:"size:200;not null;default:''"`
	Consent    bool   `gorm:"not null;default:false"`
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

func (awardModel) TableName() string { return "awards" }

func awardFromDomain(a *domain.Award) *awardModel {
	m := &awardModel{ID: a.ID, UserID: a.UserID, Kind: string(a.Kind), Label: a.Label, AwardedAt: a.AwardedAt,
		ClaimBy: a.ClaimBy, ClaimedAt: a.ClaimedAt}
	if a.TicketCode != "" {
		m.TicketCode = &a.TicketCode
	}
	if c := a.Claim; c != nil {
		m.Name, m.Email, m.Address1, m.Address2, m.Landmark = c.Name, c.Email, c.Address1, c.Address2, c.Landmark
		m.Pincode, m.City, m.State, m.IDFrontKey, m.IDBackKey, m.Consent = c.Pincode, c.City, c.State, c.IDFrontKey, c.IDBackKey, c.Consent
	}
	return m
}

func (m *awardModel) toDomain() *domain.Award {
	a := &domain.Award{ID: m.ID, UserID: m.UserID, Kind: domain.RewardKind(m.Kind), Label: m.Label, AwardedAt: m.AwardedAt,
		ClaimBy: m.ClaimBy, ClaimedAt: m.ClaimedAt}
	if m.TicketCode != nil {
		a.TicketCode = *m.TicketCode
	}
	if m.ClaimedAt != nil {
		a.Claim = &domain.ClaimDetails{Name: m.Name, Email: m.Email, Address1: m.Address1, Address2: m.Address2,
			Landmark: m.Landmark, Pincode: m.Pincode, City: m.City, State: m.State, IDFrontKey: m.IDFrontKey,
			IDBackKey: m.IDBackKey, Consent: m.Consent}
	}
	return a
}

type awardRepo struct{ db *gorm.DB }

func (r *awardRepo) Create(ctx context.Context, a *domain.Award) error {
	return mapErr(r.db.WithContext(ctx).Create(awardFromDomain(a)).Error, "award")
}

func (r *awardRepo) ListByUser(ctx context.Context, userID string) ([]*domain.Award, error) {
	var ms []awardModel
	if err := r.db.WithContext(ctx).Where("user_id = ?", userID).Order("awarded_at DESC").Find(&ms).Error; err != nil {
		return nil, mapErr(err, "award")
	}
	out := make([]*domain.Award, len(ms))
	for i := range ms {
		out[i] = ms[i].toDomain()
	}
	return out, nil
}

func (r *awardRepo) GetForUpdate(ctx context.Context, id, userID string) (*domain.Award, error) {
	if uuid.Validate(id) != nil {
		return nil, domain.NotFound("reward") // not a UUID: it can't be an award, and Postgres would reject the cast
	}
	var m awardModel
	err := lockForUpdate(r.db.WithContext(ctx)).Where("id = ? AND user_id = ?", id, userID).Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, domain.NotFound("reward")
	}
	if err != nil {
		return nil, mapErr(err, "award")
	}
	return m.toDomain(), nil
}

// Save writes the claim: the only change an award takes after it is granted.
func (r *awardRepo) Save(ctx context.Context, a *domain.Award) error {
	m := awardFromDomain(a)
	err := r.db.WithContext(ctx).Model(&awardModel{}).Where("id = ?", a.ID).Updates(map[string]any{
		"claimed_at": m.ClaimedAt, "ticket_code": m.TicketCode, "name": m.Name, "email": m.Email,
		"address1": m.Address1, "address2": m.Address2, "landmark": m.Landmark, "pincode": m.Pincode, "city": m.City,
		"state": m.State, "id_front_key": m.IDFrontKey, "id_back_key": m.IDBackKey, "consent": m.Consent,
		"updated_at": time.Now(),
	}).Error
	return mapErr(err, "award")
}
