package domain

import "testing"

// The server rebuilds a run's schedule on every sync, so this must stay cheap.
func BenchmarkBuildSchedule(b *testing.B) {
	r := DefaultGameRules()
	for b.Loop() {
		BuildSchedule([]byte("bench-seed"), BuildCardSet(DaySeed(testSecret, "2027-01-05"), r), r)
	}
}
