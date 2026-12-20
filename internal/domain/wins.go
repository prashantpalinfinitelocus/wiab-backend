package domain

import (
	"strings"
	"time"
)

// Tier is a reward level on the My wins bottle meter.
type Tier struct {
	ID        string
	Label     string
	MinPoints int
}

// Tiers are ordered by MinPoints. Changing a threshold is an edit here only.
var Tiers = []Tier{
	{ID: "digital", Label: "Digital rewards", MinPoints: 10},
	{ID: "merch", Label: "Sprite merch", MinPoints: 150},
	{ID: "experiences", Label: "Experiences", MinPoints: 400},
	{ID: "premium", Label: "Premium", MinPoints: 800},
}

// TierProgress is how far a points balance is along the tiers.
type TierProgress struct {
	Tier    Tier
	Reached bool
}

func ProgressFor(points int) []TierProgress {
	out := make([]TierProgress, len(Tiers))
	for i, t := range Tiers {
		out[i] = TierProgress{Tier: t, Reached: points >= t.MinPoints}
	}
	return out
}

// PointsReason says why My wins points moved.
type PointsReason string

const PointsForRun PointsReason = "game_run"

type PointsEntry struct {
	ID        string
	UserID    string
	Points    int
	Reason    PointsReason
	RefID     string
	Day       string
	CreatedAt time.Time
}

// LeaderboardPeriod is the window a leaderboard ranks over.
type LeaderboardPeriod string

const (
	PeriodDaily   LeaderboardPeriod = "daily"
	PeriodWeekly  LeaderboardPeriod = "weekly"
	PeriodMonthly LeaderboardPeriod = "monthly"
)

// periodWindow locates a period: start is the IST midnight opening the period containing t, next opens the following one.
type periodWindow struct {
	start func(t time.Time) time.Time
	next  func(start time.Time) time.Time
}

// periodWindows is the registry of leaderboard periods. Adding a period is one constant and one entry here.
var periodWindows = map[LeaderboardPeriod]periodWindow{
	PeriodDaily:   {start: StartOfISTDay, next: func(s time.Time) time.Time { return s.AddDate(0, 0, 1) }},
	PeriodWeekly:  {start: StartOfISTWeek, next: func(s time.Time) time.Time { return s.AddDate(0, 0, 7) }},
	PeriodMonthly: {start: StartOfISTMonth, next: func(s time.Time) time.Time { return s.AddDate(0, 1, 0) }},
}

// periodNames lists the periods in the order error messages name them.
var periodNames = []LeaderboardPeriod{PeriodDaily, PeriodWeekly, PeriodMonthly}

// ParsePeriod reads a period query value; empty means daily.
func ParsePeriod(s string) (LeaderboardPeriod, error) {
	p := LeaderboardPeriod(strings.ToLower(strings.TrimSpace(s)))
	if p == "" {
		return PeriodDaily, nil
	}
	if _, ok := periodWindows[p]; ok {
		return p, nil
	}
	names := make([]string, len(periodNames))
	for i, n := range periodNames {
		names[i] = string(n)
	}
	return "", Validation(CodeInvalidInput, "period must be one of "+strings.Join(names, ", "))
}

// Window is the period containing t as [start, end): IST midnights, end exclusive. Unknown periods fall back to daily.
func (p LeaderboardPeriod) Window(t time.Time) (start, end time.Time) {
	w, ok := periodWindows[p]
	if !ok {
		w = periodWindows[PeriodDaily]
	}
	start = w.start(t)
	return start, w.next(start)
}

// Previous is the start of the period just before the one that starts at start.
func (p LeaderboardPeriod) Previous(start time.Time) time.Time {
	prev, _ := p.Window(start.Add(-time.Nanosecond))
	return prev
}

// Days is the period containing t as an inclusive range of IST day strings.
func (p LeaderboardPeriod) Days(t time.Time) DayRange {
	start, end := p.Window(t)
	return DayRange{From: ISTDay(start), To: ISTDay(end.AddDate(0, 0, -1))}
}

// DayRange is an inclusive span of IST day strings (YYYY-MM-DD), which sort chronologically.
type DayRange struct {
	From string
	To   string
}

// SingleDay is the range holding just one IST day.
func SingleDay(day string) DayRange { return DayRange{From: day, To: day} }

type LeaderboardEntry struct {
	Rank      int
	UserID    string
	Name      string
	Avatar    string
	BestScore int
}
