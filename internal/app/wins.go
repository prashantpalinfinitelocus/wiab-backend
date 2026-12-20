package app

import (
	"context"
	"time"

	"github.com/Infinite-Locus-Product/wiab-be/internal/app/port"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

const (
	leaderboardSize = 50
	// winnersPerPeriod is how many places a closed period's winners list shows.
	winnersPerPeriod = 3
	// maxWinnerPeriods caps how far back the winners list goes.
	maxWinnerPeriods = 12
)

// WinsService reads My wins and the leaderboard.
type WinsService struct {
	store         port.Store
	clock         port.Clock
	campaignStart time.Time // IST midnight of the first campaign day; zero means no lower bound
}

// WinsOption configures a WinsService.
type WinsOption func(*WinsService)

// WithCampaignStart sets the first campaign day: past boards and winners never reach before it. Only day's calendar
// date counts (as a config date it is UTC midnight); it becomes IST midnight of that date.
func WithCampaignStart(day time.Time) WinsOption {
	return func(s *WinsService) {
		if !day.IsZero() {
			y, m, d := day.Date()
			s.campaignStart = time.Date(y, m, d, 0, 0, 0, 0, domain.IST)
		}
	}
}

func NewWinsService(store port.Store, clock port.Clock, opts ...WinsOption) *WinsService {
	s := &WinsService{store: store, clock: clock}
	for _, o := range opts {
		o(s)
	}
	return s
}

type Wins struct {
	Points     int
	Tiers      []domain.TierProgress
	RecentRuns []*domain.GameSession
}

func (s *WinsService) Wins(ctx context.Context, userID string) (*Wins, error) {
	repos := s.store.Repos()
	points, err := repos.Points.Balance(ctx, userID)
	if err != nil {
		return nil, err
	}
	recent, err := repos.Games.Recent(ctx, userID, 10)
	if err != nil {
		return nil, err
	}
	return &Wins{Points: points, Tiers: domain.ProgressFor(points), RecentRuns: recent}, nil
}

type Leaderboard struct {
	Period  domain.LeaderboardPeriod
	Days    domain.DayRange // the IST days the board covers
	EndsAt  time.Time       // when the period closes (IST midnight)
	Closed  bool            // the period is over: the board is its final result
	Entries []domain.LeaderboardEntry
	You     *domain.LeaderboardEntry // nil when the viewer is anonymous or has no run in the period
}

// Leaderboard ranks best scores for the period containing on (an IST day, YYYY-MM-DD; empty means today). userID may
// be empty for a logged-out viewer. Days before the campaign or after today are refused.
func (s *WinsService) Leaderboard(ctx context.Context, period domain.LeaderboardPeriod, userID, on string) (*Leaderboard, error) {
	now := s.clock.Now()
	at, err := s.boardDay(on, now)
	if err != nil {
		return nil, err
	}
	_, endsAt := period.Window(at)
	out, err := s.board(ctx, period, at, leaderboardSize)
	if err != nil {
		return nil, err
	}
	out.EndsAt, out.Closed = endsAt, !now.Before(endsAt)
	if userID == "" {
		return out, nil
	}
	repos := s.store.Repos()
	rank, best, err := repos.Leaderboard.RankOf(ctx, out.Days, userID)
	if err != nil || rank == 0 {
		return out, err
	}
	u, err := repos.Users.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	out.You = &domain.LeaderboardEntry{Rank: rank, UserID: userID, Name: u.PublicName(), Avatar: u.Avatar, BestScore: best}
	return out, nil
}

// Winners is the top places of every closed period, newest first, back to the campaign start (at most
// maxWinnerPeriods periods). Periods nobody played are left out.
func (s *WinsService) Winners(ctx context.Context, period domain.LeaderboardPeriod) ([]*Leaderboard, error) {
	now := s.clock.Now()
	current, _ := period.Window(now)
	var out []*Leaderboard
	for start := period.Previous(current); len(out) < maxWinnerPeriods; start = period.Previous(start) {
		if _, end := period.Window(start); !s.campaignStart.IsZero() && !end.After(s.campaignStart) {
			break
		}
		b, err := s.board(ctx, period, start, winnersPerPeriod)
		if err != nil {
			return nil, err
		}
		if len(b.Entries) == 0 {
			if s.campaignStart.IsZero() {
				break // without a campaign start the first empty period ends the list
			}
			continue
		}
		_, b.EndsAt = period.Window(start)
		b.Closed = true
		out = append(out, b)
	}
	return out, nil
}

// board is the top limit of the period containing at.
func (s *WinsService) board(ctx context.Context, period domain.LeaderboardPeriod, at time.Time, limit int) (*Leaderboard, error) {
	days := period.Days(at)
	top, err := s.store.Repos().Leaderboard.Top(ctx, days, limit)
	if err != nil {
		return nil, err
	}
	return &Leaderboard{Period: period, Days: days, Entries: top}, nil
}

// boardDay reads the day a board is asked for: today when empty, otherwise a day between the campaign start and today.
func (s *WinsService) boardDay(on string, now time.Time) (time.Time, error) {
	if on == "" {
		return now, nil
	}
	day, err := domain.ParseISTDay(on)
	if err != nil {
		return time.Time{}, domain.Validation(domain.CodeInvalidInput, "on must be a date as YYYY-MM-DD")
	}
	if day.After(now) || (!s.campaignStart.IsZero() && day.Before(s.campaignStart)) {
		return time.Time{}, domain.Validation(domain.CodeInvalidInput, "on must be a campaign day up to today")
	}
	return day, nil
}
