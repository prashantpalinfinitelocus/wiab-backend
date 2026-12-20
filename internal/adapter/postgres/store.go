// Package postgres implements the application's repositories on PostgreSQL through GORM.
package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/Infinite-Locus-Product/wiab-be/internal/app/port"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

const (
	pgUniqueViolation = "23505"
	pgCheckViolation  = "23514"
)

// Store is the unit of work. Repos reads on the pool; Atomic runs every repository call inside one transaction.
type Store struct{ db *gorm.DB }

var _ port.Store = (*Store)(nil)

func NewStore(db *gorm.DB) *Store { return &Store{db: db} }

func (s *Store) Repos() port.Repositories { return newRepositories(s.db) }

func (s *Store) Atomic(ctx context.Context, fn func(r port.Repositories) error) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error { return fn(newRepositories(tx)) })
}

func newRepositories(db *gorm.DB) port.Repositories {
	return port.Repositories{
		Users: &userRepo{db}, OTPs: &otpRepo{db}, RefreshTokens: &refreshRepo{db}, Games: &gameRepo{db},
		Points: &pointsRepo{db}, Leaderboard: &leaderboardRepo{db}, Referrals: &referralRepo{db},
		InviteCodes: &inviteCodeRepo{db}, InviteFails: &inviteFailureRepo{db}, Awards: &awardRepo{db},
	}
}

// models lists every table. The schema uses application-level references, not foreign keys, to keep the hot path cheap.
func models() []any {
	return []any{&userModel{}, &otpModel{}, &refreshTokenModel{}, &gameModel{}, &pointsModel{}, &referralModel{},
		&inviteCodeModel{}, &inviteFailureModel{}, &awardModel{}, &waContactModel{}, &loginLinkModel{}}
}

// Migrate creates or updates the schema. It is additive and safe to run on every start.
func Migrate(db *gorm.DB) error {
	if err := db.AutoMigrate(models()...); err != nil {
		return fmt.Errorf("auto-migrate: %w", err)
	}
	return nil
}

// mapErr turns driver errors into domain errors so nothing above this package ever sees GORM or pgx.
func mapErr(err error, what string) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, gorm.ErrRecordNotFound):
		return domain.NotFound(what)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return domain.Unavailable("the request was cancelled")
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case pgUniqueViolation:
			return domain.Conflict(domain.CodeConflict, what+" already exists")
		case pgCheckViolation:
			return domain.Conflict(domain.CodeConflict, what+" violates a rule")
		}
	}
	var de *domain.Error
	if errors.As(err, &de) {
		return err
	}
	return domain.Internal("database error", err)
}

func lockForUpdate(db *gorm.DB) *gorm.DB { return db.Clauses(clause.Locking{Strength: "UPDATE"}) }

// freshSession starts a session that does not inherit conditions from the query it was built from.
func freshSession(db *gorm.DB) *gorm.DB { return db.Session(&gorm.Session{NewDB: true}) }
