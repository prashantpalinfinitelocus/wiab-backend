package domain

import (
	"testing"
	"time"
)

func TestPromoSMSWindowNextSend(t *testing.T) {
	ist := func(day, hh, mm int) time.Time { return time.Date(2026, 12, day, hh, mm, 0, 0, IST) }
	tests := []struct {
		name      string
		now, want time.Time
		later     bool
	}{
		{"just after midnight waits for 9 AM today", ist(18, 1, 22), ist(18, 9, 0), true},
		{"a minute before opening", ist(18, 8, 59), ist(18, 9, 0), true},
		{"at opening goes now", ist(18, 9, 0), ist(18, 9, 0), false},
		{"afternoon goes now", ist(18, 15, 30), ist(18, 15, 30), false},
		{"a minute before closing goes now", ist(18, 20, 59), ist(18, 20, 59), false},
		{"at closing waits for tomorrow", ist(18, 21, 0), ist(19, 9, 0), true},
		{"late night waits for tomorrow", ist(18, 23, 45), ist(19, 9, 0), true},
		{"month end rolls over", ist(31, 22, 0), time.Date(2027, 1, 1, 9, 0, 0, 0, IST), true},
		{"UTC input is read in IST", time.Date(2026, 12, 17, 19, 52, 0, 0, time.UTC), ist(18, 9, 0), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			at, later := PromoSMSWindow.NextSend(tt.now)
			if !at.Equal(tt.want) || later != tt.later {
				t.Fatalf("NextSend(%v) = %v, %v; want %v, %v", tt.now, at, later, tt.want, tt.later)
			}
		})
	}
}
