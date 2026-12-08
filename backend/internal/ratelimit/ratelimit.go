// Package ratelimit is a small in-memory token-bucket limiter
// (plan §1.3). Buckets are keyed by an arbitrary string (client IP
// + route class, or a source id for upstream calls). It is
// deliberately dependency-free: golang.org/x/time/rate would do,
// but the semantics needed here (per-key buckets with idle
// eviction) are ~80 lines and one less module to audit.
package ratelimit

import (
	"sync"
	"time"
)

// Limiter hands out tokens at a fixed refill rate up to a burst
// cap, independently per key.
type Limiter struct {
	mu      sync.Mutex
	rate    float64 // tokens per second
	burst   float64
	buckets map[string]*bucket
	lastGC  time.Time
}

type bucket struct {
	tokens float64
	last   time.Time
}

// New builds a limiter allowing `perMinute` events per minute per
// key, with bursts up to `burst`.
func New(perMinute int, burst int) *Limiter {
	if burst < 1 {
		burst = 1
	}
	return &Limiter{
		rate:    float64(perMinute) / 60.0,
		burst:   float64(burst),
		buckets: map[string]*bucket{},
		lastGC:  time.Now(),
	}
}

// Allow consumes one token for key and reports whether it was
// available. When it returns false, the second value is a
// suggested Retry-After duration.
func (l *Limiter) Allow(key string) (bool, time.Duration) {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.lastGC) > 5*time.Minute {
		l.gc(now)
		l.lastGC = now
	}
	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{tokens: l.burst, last: now}
		l.buckets[key] = b
	}
	b.tokens += now.Sub(b.last).Seconds() * l.rate
	if b.tokens > l.burst {
		b.tokens = l.burst
	}
	b.last = now
	if b.tokens >= 1 {
		b.tokens--
		return true, 0
	}
	missing := 1 - b.tokens
	wait := time.Duration(missing / l.rate * float64(time.Second))
	if wait < time.Second {
		wait = time.Second
	}
	return false, wait
}

// gc drops buckets that have been idle long enough to be full
// again; a fresh bucket is indistinguishable from a refilled one.
func (l *Limiter) gc(now time.Time) {
	fullAfter := time.Duration(l.burst / l.rate * float64(time.Second))
	for k, b := range l.buckets {
		if now.Sub(b.last) > fullAfter {
			delete(l.buckets, k)
		}
	}
}
