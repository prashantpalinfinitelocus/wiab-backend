package domain

import (
	"testing"
	"time"
)

func TestParsePeriod(t *testing.T) {
	cases := []struct {
		in   string
		want LeaderboardPeriod
		ok   bool
	}{
		{"", PeriodDaily, true},
		{"daily", PeriodDaily, true},
		{" Weekly ", PeriodWeekly, true},
		{"MONTHLY", PeriodMonthly, true},
		{"yearly", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			got, err := ParsePeriod(tc.in)
			if (err == nil) != tc.ok || got != tc.want {
				t.Fatalf("ParsePeriod(%q) = %q, %v; want %q, ok=%v", tc.in, got, err, tc.want, tc.ok)
			}
		})
	}
}

func TestPeriodWindowAndDays(t *testing.T) {
	ist := func(y int, m time.Month, d, h, min int) time.Time { return time.Date(y, m, d, h, min, 0, 0, IST) }
	cases := []struct {
		name       string
		period     LeaderboardPeriod
		now        time.Time
		start, end time.Time
		days       DayRange
	}{
		{"daily", PeriodDaily, ist(2026, 12, 15, 10, 0), ist(2026, 12, 15, 0, 0), ist(2026, 12, 16, 0, 0), DayRange{"2026-12-15", "2026-12-15"}},
		{"daily from UTC late evening is next IST day", PeriodDaily, time.Date(2026, 12, 15, 19, 0, 0, 0, time.UTC),
			ist(2026, 12, 16, 0, 0), ist(2026, 12, 17, 0, 0), DayRange{"2026-12-16", "2026-12-16"}},
		{"weekly midweek", PeriodWeekly, ist(2026, 12, 16, 12, 0), ist(2026, 12, 14, 0, 0), ist(2026, 12, 21, 0, 0), DayRange{"2026-12-14", "2026-12-20"}},
		{"weekly on Monday midnight", PeriodWeekly, ist(2026, 12, 14, 0, 0), ist(2026, 12, 14, 0, 0), ist(2026, 12, 21, 0, 0), DayRange{"2026-12-14", "2026-12-20"}},
		{"weekly on Sunday night", PeriodWeekly, ist(2026, 12, 20, 23, 59), ist(2026, 12, 14, 0, 0), ist(2026, 12, 21, 0, 0), DayRange{"2026-12-14", "2026-12-20"}},
		{"weekly across a month and year", PeriodWeekly, ist(2027, 1, 1, 9, 0), ist(2026, 12, 28, 0, 0), ist(2027, 1, 4, 0, 0), DayRange{"2026-12-28", "2027-01-03"}},
		{"monthly", PeriodMonthly, ist(2027, 2, 10, 8, 0), ist(2027, 2, 1, 0, 0), ist(2027, 3, 1, 0, 0), DayRange{"2027-02-01", "2027-02-28"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			start, end := tc.period.Window(tc.now)
			if !start.Equal(tc.start) || !end.Equal(tc.end) {
				t.Fatalf("Window = [%v, %v), want [%v, %v)", start, end, tc.start, tc.end)
			}
			if got := tc.period.Days(tc.now); got != tc.days {
				t.Fatalf("Days = %+v, want %+v", got, tc.days)
			}
		})
	}
}

func TestEveryPeriodHasAWindow(t *testing.T) {
	for _, p := range periodNames {
		if _, ok := periodWindows[p]; !ok {
			t.Fatalf("period %q is listed but has no window", p)
		}
	}
	if len(periodNames) != len(periodWindows) {
		t.Fatalf("periodNames (%d) and periodWindows (%d) disagree", len(periodNames), len(periodWindows))
	}
}
