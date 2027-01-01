package web

import (
	"context"
	"sync"
	"time"
)

func withValue(ctx context.Context, key ctxKey, value any) context.Context {
	return context.WithValue(ctx, key, value)
}

// Limiter is a token bucket per key (an address, an e-mail): `burst` tries
// at once, then one more every `every`. It lives in memory, which is right
// for one server; several servers would keep the buckets in Redis.
type Limiter struct {
	mu      sync.Mutex
	every   time.Duration
	burst   float64
	buckets map[string]*bucket
	now     func() time.Time
}

type bucket struct {
	tokens float64
	seen   time.Time
}

func NewLimiter(burst int, every time.Duration) *Limiter {
	return &Limiter{every: every, burst: float64(burst), buckets: map[string]*bucket{}, now: time.Now}
}

// Allow spends one token of the key, or tells how long to wait for one.
func (l *Limiter) Allow(key string) (ok bool, wait time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b := l.buckets[key]
	if b == nil {
		if len(l.buckets) > 100_000 { // a flood of new keys must not eat the memory
			l.sweep(now)
		}
		b = &bucket{tokens: l.burst, seen: now}
		l.buckets[key] = b
	}
	b.tokens = min(l.burst, b.tokens+float64(now.Sub(b.seen))/float64(l.every))
	b.seen = now
	if b.tokens < 1 {
		return false, time.Duration((1 - b.tokens) * float64(l.every))
	}
	b.tokens--
	return true, 0
}

func (l *Limiter) sweep(now time.Time) {
	for key, b := range l.buckets {
		if now.Sub(b.seen) > time.Duration(l.burst)*l.every {
			delete(l.buckets, key)
		}
	}
}

// ErrTooMany is the answer to a visitor who must slow down.
func ErrTooMany(wait time.Duration) *Error {
	return E(429, "too_many", "Забагато спроб. Зачекайте "+wait.Round(time.Second).String())
}
