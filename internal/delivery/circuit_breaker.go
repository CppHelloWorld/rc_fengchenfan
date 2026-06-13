package delivery

import (
	"sync"
	"time"

	"github.com/CppHelloWorld/rc_fengchenfan/internal/provider"
)

const (
	circuitClosed   = "closed"
	circuitOpen     = "open"
	circuitHalfOpen = "half_open"
)

type circuitBreaker struct {
	mu sync.Mutex

	cfg              provider.CircuitBreaker
	state            string
	failures         int
	openedAt         time.Time
	halfOpenInflight int
}

func newCircuitBreaker(cfg provider.CircuitBreaker) *circuitBreaker {
	if cfg.FailureThreshold <= 0 {
		cfg.FailureThreshold = 5
	}
	if cfg.OpenSeconds <= 0 {
		cfg.OpenSeconds = 30
	}
	if cfg.HalfOpenMaxRequests <= 0 {
		cfg.HalfOpenMaxRequests = 1
	}
	return &circuitBreaker{
		cfg:   cfg,
		state: circuitClosed,
	}
}

func (b *circuitBreaker) beforeRequest(now time.Time) (bool, string, time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()

	switch b.state {
	case circuitOpen:
		openFor := time.Duration(b.cfg.OpenSeconds) * time.Second
		elapsed := now.Sub(b.openedAt)
		if elapsed >= openFor {
			b.state = circuitHalfOpen
			b.halfOpenInflight = 0
		} else {
			return false, b.state, openFor - elapsed
		}
	}

	if b.state == circuitHalfOpen {
		if b.halfOpenInflight >= b.cfg.HalfOpenMaxRequests {
			return false, b.state, time.Duration(b.cfg.OpenSeconds) * time.Second
		}
		b.halfOpenInflight++
	}
	return true, b.state, 0
}

func (b *circuitBreaker) afterRequest(success bool, countedFailure bool, now time.Time) string {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.state == circuitHalfOpen && b.halfOpenInflight > 0 {
		b.halfOpenInflight--
	}

	if success {
		b.state = circuitClosed
		b.failures = 0
		b.openedAt = time.Time{}
		return b.state
	}
	if !countedFailure {
		return b.state
	}

	if b.state == circuitHalfOpen {
		b.open(now)
		return b.state
	}

	b.failures++
	if b.failures >= b.cfg.FailureThreshold {
		b.open(now)
	}
	return b.state
}

func (b *circuitBreaker) currentState() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.state
}

func (b *circuitBreaker) open(now time.Time) {
	b.state = circuitOpen
	b.failures = 0
	b.openedAt = now
	b.halfOpenInflight = 0
}
