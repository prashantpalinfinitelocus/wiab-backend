package app

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

func winsFixture(t *testing.T) (*WinsService, *memStore) {
	t.Helper()
	store := newMemStore()
	store.data.users["u1"] = domain.User{ID: "u1", Name: "Asha Rao"}
	now := time.Date(2026, 12, 16, 15, 0, 0, 0, domain.IST) // a Wednesday
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	return NewWinsService(store, &fakeClock{now: now}, WithCampaignStart(start)), store
}

func entries(ids ...string) []domain.LeaderboardEntry {
	out := make([]domain.LeaderboardEntry, len(ids))
	for i, id := range ids {
		out[i] = domain.LeaderboardEntry{Rank: i + 1, UserID: id, Name: id, BestScore: 1000 - i*10}
	}
	return out
}

func TestPastDayBoardIsClosedAndRanksYou(t *testing.T) {
	s, store := winsFixture(t)
	store.data.boards[domain.SingleDay("2026-12-14")] = entries("a", "u1", "b")

	b, err := s.Leaderboard(context.Background(), domain.PeriodDaily, "u1", "2026-12-14")
	require.NoError(t, err)
	assert.True(t, b.Closed)
	assert.Equal(t, domain.SingleDay("2026-12-14"), b.Days)
	require.NotNil(t, b.You)
	assert.Equal(t, 2, b.You.Rank)

	live, err := s.Leaderboard(context.Background(), domain.PeriodDaily, "", "")
	require.NoError(t, err)
	assert.False(t, live.Closed, "today's board is still open")
	assert.Equal(t, "2026-12-16", live.Days.From)
}

func TestBoardDayMustBeACampaignDay(t *testing.T) {
	s, _ := winsFixture(t)
	for _, on := range []string{"2026-11-30", "2026-12-17", "14/12/2026"} {
		_, err := s.Leaderboard(context.Background(), domain.PeriodDaily, "", on)
		assert.Error(t, err, on)
	}
}

func TestWinnersListClosedPeriodsNewestFirst(t *testing.T) {
	s, store := winsFixture(t)
	store.data.boards[domain.DayRange{From: "2026-12-07", To: "2026-12-13"}] = entries("a", "b", "c", "d")
	store.data.boards[domain.DayRange{From: "2026-11-30", To: "2026-12-06"}] = entries("e")
	store.data.boards[domain.DayRange{From: "2026-12-14", To: "2026-12-20"}] = entries("live") // this week: still open

	weeks, err := s.Winners(context.Background(), domain.PeriodWeekly)
	require.NoError(t, err)
	require.Len(t, weeks, 2, "the open week is left out; the week holding the campaign start is in")
	assert.Equal(t, "2026-12-07", weeks[0].Days.From)
	assert.Len(t, weeks[0].Entries, winnersPerPeriod)
	assert.True(t, weeks[0].Closed)
	assert.Equal(t, "2026-11-30", weeks[1].Days.From)

	months, err := s.Winners(context.Background(), domain.PeriodMonthly)
	require.NoError(t, err)
	assert.Empty(t, months, "December is still running and November is before the campaign")
}
