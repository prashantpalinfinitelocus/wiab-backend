package app

import (
	"sync"

	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

// scheduleCacheSize bounds the runs kept in memory: well above the runs in play at once on one instance.
const scheduleCacheSize = 4096

// scheduleCache keeps rebuilt schedules, which are pure functions of (run seed, day), so the sync loop doesn't
// rebuild one every 400 ms. Oldest entries go first; a miss only costs a rebuild.
type scheduleCache struct {
	mu    sync.Mutex
	runs  map[string]*domain.Schedule
	order []string
	days  map[string]*domain.CardSet
}

func newScheduleCache() *scheduleCache {
	return &scheduleCache{runs: map[string]*domain.Schedule{}, days: map[string]*domain.CardSet{}}
}

func (c *scheduleCache) get(key string, build func() *domain.Schedule) *domain.Schedule {
	c.mu.Lock()
	if s, ok := c.runs[key]; ok {
		c.mu.Unlock()
		return s
	}
	c.mu.Unlock()
	s := build()
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.runs[key]; !ok {
		c.runs[key] = s
		c.order = append(c.order, key)
		if len(c.order) > scheduleCacheSize {
			delete(c.runs, c.order[0])
			c.order = c.order[1:]
		}
	}
	return c.runs[key]
}

func (c *scheduleCache) day(day string, build func() *domain.CardSet) *domain.CardSet {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s, ok := c.days[day]; ok {
		return s
	}
	if len(c.days) > 8 {
		clear(c.days)
	}
	c.days[day] = build()
	return c.days[day]
}
