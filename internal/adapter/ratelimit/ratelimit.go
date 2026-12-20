// Package ratelimit implements port.RateLimiter: in memory for one instance, Redis when several instances share limits.
package ratelimit

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/Infinite-Locus-Product/wiab-be/internal/app/port"
)

// Memory is a fixed-window counter per key. It is exact on a single instance (the baremetal deploy).
type Memory struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	swept   time.Time
}

type bucket struct {
	n     int
	reset time.Time
}

var _ port.RateLimiter = (*Memory)(nil)

func NewMemory() *Memory { return &Memory{buckets: map[string]*bucket{}, swept: time.Now()} }

func (m *Memory) Allow(_ context.Context, key string, limit int, window time.Duration) (bool, time.Duration, error) {
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	if now.Sub(m.swept) > time.Minute {
		for k, b := range m.buckets {
			if now.After(b.reset) {
				delete(m.buckets, k)
			}
		}
		m.swept = now
	}
	b := m.buckets[key]
	if b == nil || now.After(b.reset) {
		b = &bucket{reset: now.Add(window)}
		m.buckets[key] = b
	}
	b.n++
	return b.n <= limit, time.Until(b.reset), nil
}

// Redis is the same fixed window on a shared Redis, for more than one API instance.
type Redis struct{ client *redis.Client }

var _ port.RateLimiter = (*Redis)(nil)

func NewRedis(url string) (*Redis, error) {
	opts, err := redis.ParseURL(url)
	if err != nil {
		return nil, fmt.Errorf("parse REDIS_URL: %w", err)
	}
	return &Redis{client: redis.NewClient(opts)}, nil
}

func (r *Redis) Ping(ctx context.Context) error { return r.client.Ping(ctx).Err() }

func (r *Redis) Allow(ctx context.Context, key string, limit int, window time.Duration) (bool, time.Duration, error) {
	k := "rl:" + key
	pipe := r.client.TxPipeline()
	incr := pipe.Incr(ctx, k)
	pipe.ExpireNX(ctx, k, window)
	ttl := pipe.PTTL(ctx, k)
	if _, err := pipe.Exec(ctx); err != nil {
		return true, 0, fmt.Errorf("redis rate limit: %w", err)
	}
	return incr.Val() <= int64(limit), ttl.Val(), nil
}
