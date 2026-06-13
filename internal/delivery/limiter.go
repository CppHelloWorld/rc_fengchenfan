package delivery

import (
	"context"
	"sync"
	"time"
)

type tokenBucket struct {
	mu     sync.Mutex
	rate   float64
	burst  float64
	tokens float64
	last   time.Time
}

func newTokenBucket(ratePerSecond int) *tokenBucket {
	if ratePerSecond <= 0 {
		ratePerSecond = 1
	}
	rate := float64(ratePerSecond)
	return &tokenBucket{
		rate:   rate,
		burst:  rate,
		tokens: rate,
		last:   time.Now(),
	}
}

func (b *tokenBucket) Wait(ctx context.Context) (time.Duration, error) {
	var total time.Duration
	for {
		wait := b.reserveDelay(time.Now())
		if wait <= 0 {
			return total, nil
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return total, ctx.Err()
		case <-timer.C:
			total += wait
		}
	}
}

func (b *tokenBucket) reserveDelay(now time.Time) time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()

	elapsed := now.Sub(b.last).Seconds()
	if elapsed > 0 {
		b.tokens += elapsed * b.rate
		if b.tokens > b.burst {
			b.tokens = b.burst
		}
		b.last = now
	}
	if b.tokens >= 1 {
		b.tokens -= 1
		return 0
	}

	needed := 1 - b.tokens
	waitSeconds := needed / b.rate
	return time.Duration(waitSeconds * float64(time.Second))
}
