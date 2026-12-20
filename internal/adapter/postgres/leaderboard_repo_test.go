package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

func TestLeaderboardRepositoryRanksWithinDayRange(t *testing.T) {
	store := scratchStore(t)
	ctx := context.Background()
	repos := store.Repos()
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, domain.IST) // a Wednesday

	alice, _, err := repos.Users.GetOrCreate(ctx, "9000000001", now)
	require.NoError(t, err)
	bob, _, err := repos.Users.GetOrCreate(ctx, "9000000002", now)
	require.NoError(t, err)
	carol, _, err := repos.Users.GetOrCreate(ctx, "9000000003", now)
	require.NoError(t, err)

	run := func(userID, day string, score int, flagged bool) {
		ended := now
		require.NoError(t, store.db.Create(&gameModel{
			ID: newUUID(), UserID: userID, Seed: []byte{1}, Day: day, Status: string(domain.GameOver),
			StartedAt: now, LastSyncAt: now, EndedAt: &ended, Score: score, Flagged: flagged,
		}).Error)
	}
	run(alice.ID, "2026-12-14", 300, false) // Monday, this week
	run(alice.ID, "2026-12-16", 100, false) // today
	run(bob.ID, "2026-12-16", 200, false)   // today
	run(bob.ID, "2026-12-13", 900, false)   // last Sunday: outside this week
	run(carol.ID, "2026-12-15", 999, true)  // flagged: never ranked
	run(carol.ID, "2026-12-21", 500, false) // next Monday: outside this week

	today := domain.PeriodDaily.Days(now)
	top, err := repos.Leaderboard.Top(ctx, today, 10)
	require.NoError(t, err)
	require.Len(t, top, 2)
	assert.Equal(t, bob.ID, top[0].UserID)
	assert.Equal(t, 200, top[0].BestScore)

	week := domain.PeriodWeekly.Days(now)
	top, err = repos.Leaderboard.Top(ctx, week, 10)
	require.NoError(t, err)
	require.Len(t, top, 2)
	assert.Equal(t, alice.ID, top[0].UserID)
	assert.Equal(t, 300, top[0].BestScore)
	assert.Equal(t, bob.ID, top[1].UserID)
	assert.Equal(t, 200, top[1].BestScore)

	rank, best, err := repos.Leaderboard.RankOf(ctx, week, bob.ID)
	require.NoError(t, err)
	assert.Equal(t, 2, rank)
	assert.Equal(t, 200, best)
	rank, _, err = repos.Leaderboard.RankOf(ctx, week, carol.ID)
	require.NoError(t, err)
	assert.Zero(t, rank, "a flagged or out-of-week run does not rank")

	rank, best, err = repos.Leaderboard.RankOf(ctx, domain.SingleDay("2026-12-14"), alice.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, rank)
	assert.Equal(t, 300, best)
}

func TestLeaderboardIgnoresGuestRuns(t *testing.T) {
	store := scratchStore(t)
	ctx := context.Background()
	repos := store.Repos()
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, domain.IST)
	alice, _, err := repos.Users.GetOrCreate(ctx, "9000000001", now)
	require.NoError(t, err)
	guestID := newUUID()
	for _, g := range []struct {
		userID string
		score  int
		guest  bool
	}{{alice.ID, 100, false}, {guestID, 900, true}} {
		ended := now
		require.NoError(t, store.db.Create(&gameModel{
			ID: newUUID(), UserID: g.userID, Seed: []byte{1}, Day: "2026-12-16", Status: string(domain.GameOver),
			StartedAt: now, LastSyncAt: now, EndedAt: &ended, Score: g.score, Guest: g.guest,
		}).Error)
	}

	today := domain.SingleDay("2026-12-16")
	rank, _, err := repos.Leaderboard.RankOf(ctx, today, alice.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, rank, "a guest's higher score does not push a player down")
	rank, _, err = repos.Leaderboard.RankOf(ctx, today, guestID)
	require.NoError(t, err)
	assert.Zero(t, rank, "a guest never ranks")
}
