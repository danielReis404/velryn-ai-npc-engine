package llm

import (
	"sync"
	"time"
)

type TokenBucket struct {
	mu           sync.Mutex
	tokens       float64
	max          float64
	refillPerSec float64
	last         time.Time
}

func NewTokenBucket(maxRequests int, per time.Duration) *TokenBucket {
	return &TokenBucket{
		tokens:       float64(maxRequests),
		max:          float64(maxRequests),
		refillPerSec: float64(maxRequests) / per.Seconds(),
		last:         time.Now(),
	}
}

func (b *TokenBucket) Allow() bool {
	b.mu.Lock()
	defer b.mu.Unlock()

	now := time.Now()
	elapsed := now.Sub(b.last).Seconds()
	b.last = now

	b.tokens += elapsed * b.refillPerSec
	if b.tokens > b.max {
		b.tokens = b.max
	}

	if b.tokens >= 1 {
		b.tokens--
		return true
	}
	return false
}
