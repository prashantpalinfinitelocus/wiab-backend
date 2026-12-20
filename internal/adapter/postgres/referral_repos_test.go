package postgres

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gormpg "gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/Infinite-Locus-Product/wiab-be/internal/app/port"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

// testDBEnv names a scratch database for repository tests, e.g. "host=127.0.0.1 port=5432 user=wiab dbname=wiab_test
// sslmode=disable". The tests drop and recreate every table, so never point it at a real database.
const testDBEnv = "WIAB_TEST_DB_DSN"

func scratchStore(t *testing.T) *Store {
	t.Helper()
	dsn := os.Getenv(testDBEnv)
	if dsn == "" {
		t.Skipf("set %s to run repository tests against a scratch database", testDBEnv)
	}
	db, err := gorm.Open(gormpg.Open(dsn), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.Migrator().DropTable(models()...))
	require.NoError(t, Migrate(db))
	return NewStore(db)
}

func TestReferralRepositories(t *testing.T) {
	store := scratchStore(t)
	ctx := context.Background()
	repos := store.Repos()
	now := time.Date(2027, 1, 5, 10, 0, 0, 0, domain.IST)

	alice, _, err := repos.Users.GetOrCreate(ctx, "9000000001", now)
	require.NoError(t, err)
	friend, _, err := repos.Users.GetOrCreate(ctx, "9000000003", now)
	require.NoError(t, err)

	found, err := repos.Users.FindByMobile(ctx, "9000000003")
	require.NoError(t, err)
	assert.Equal(t, friend.ID, found.ID)
	missing, err := repos.Users.FindByMobile(ctx, "9000000099")
	require.NoError(t, err)
	assert.Nil(t, missing)

	// Invite codes: one per user, unique as a code; a conflicting insert is a no-op.
	require.NoError(t, repos.InviteCodes.Insert(ctx, alice.ID, "AAAAAAAA", now))
	require.NoError(t, repos.InviteCodes.Insert(ctx, alice.ID, "BBBBBBBB", now))
	require.NoError(t, repos.InviteCodes.Insert(ctx, friend.ID, "AAAAAAAA", now))
	code, err := repos.InviteCodes.ForUser(ctx, alice.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.InviteCode("AAAAAAAA"), code)
	code, err = repos.InviteCodes.ForUser(ctx, friend.ID)
	require.NoError(t, err)
	assert.Empty(t, code, "the taken code was not given to a second user")
	owner, err := repos.InviteCodes.OwnerOf(ctx, "AAAAAAAA")
	require.NoError(t, err)
	assert.Equal(t, alice.ID, owner)
	owner, err = repos.InviteCodes.OwnerOf(ctx, "CCCCCCCC")
	require.NoError(t, err)
	assert.Empty(t, owner)

	// Referrals: the mobile is unique, so a second referral of one number fails safely.
	ref := domain.NewReferral(newUUID(), alice.ID, friend.Mobile, "AAAAAAAA", now)
	err = store.Atomic(ctx, func(r port.Repositories) error {
		if err := r.InviteCodes.Lock(ctx, alice.ID); err != nil {
			return err
		}
		return r.Referrals.Create(ctx, ref)
	})
	require.NoError(t, err)
	dup := domain.NewReferral(newUUID(), friend.ID, friend.Mobile, "AAAAAAAA", now)
	assert.ErrorIs(t, repos.Referrals.Create(ctx, dup), domain.ErrReferAlreadyReferred)

	n, err := repos.Referrals.CountSentOn(ctx, alice.ID, domain.ISTDay(now))
	require.NoError(t, err)
	assert.Equal(t, 1, n)

	_, err = repos.Referrals.GetForUpdate(ctx, "not-a-uuid", alice.ID)
	assert.ErrorIs(t, err, domain.ErrReferralNotFound)
	_, err = repos.Referrals.GetForUpdate(ctx, ref.ID, friend.ID)
	assert.ErrorIs(t, err, domain.ErrReferralNotFound, "only the referrer's own")

	// Accept inside a transaction with the reward, as the app does.
	err = store.Atomic(ctx, func(r port.Repositories) error {
		got, err := r.Referrals.FindByMobile(ctx, friend.Mobile)
		if err != nil {
			return err
		}
		if err := got.Accept(friend.ID, now); err != nil {
			return err
		}
		got.Reminded(now)
		if err := r.Referrals.Save(ctx, got); err != nil {
			return err
		}
		return r.Points.Add(ctx, got.RewardEntry(newUUID(), now))
	})
	require.NoError(t, err)

	list, err := repos.Referrals.ListByReferrer(ctx, alice.ID, domain.ReferralListLimit)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, domain.ReferralAccepted, list[0].Status)
	assert.Equal(t, friend.ID, list[0].RefereeID)
	assert.Equal(t, domain.ReferralRewardPoints, list[0].Points)
	assert.Equal(t, 1, list[0].RemindersSent)
	balance, err := repos.Points.Balance(ctx, alice.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.ReferralRewardPoints, balance)

	unseen, err := repos.Referrals.CountUnseen(ctx, alice.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, unseen)
	require.NoError(t, repos.Referrals.MarkSeen(ctx, alice.ID))
	unseen, err = repos.Referrals.CountUnseen(ctx, alice.ID)
	require.NoError(t, err)
	assert.Zero(t, unseen)

	// Wrong invite codes are counted per IST day.
	require.NoError(t, repos.InviteFails.Add(ctx, friend.ID, "2027-01-05", now))
	require.NoError(t, repos.InviteFails.Add(ctx, friend.ID, "2027-01-04", now))
	fails, err := repos.InviteFails.CountOn(ctx, friend.ID, "2027-01-05")
	require.NoError(t, err)
	assert.Equal(t, 1, fails)
}
