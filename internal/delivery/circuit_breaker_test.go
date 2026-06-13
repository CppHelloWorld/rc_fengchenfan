package delivery

import (
	"testing"
	"time"

	"github.com/CppHelloWorld/rc_fengchenfan/internal/provider"
)

func TestCircuitBreakerOpenAndHalfOpen(t *testing.T) {
	breaker := newCircuitBreaker(provider.CircuitBreaker{
		FailureThreshold:    2,
		OpenSeconds:         10,
		HalfOpenMaxRequests: 1,
	})
	now := time.Unix(100, 0)

	allowed, state, _ := breaker.beforeRequest(now)
	if !allowed || state != circuitClosed {
		t.Fatalf("expected closed breaker to allow, allowed=%v state=%s", allowed, state)
	}
	if got := breaker.afterRequest(false, true, now); got != circuitClosed {
		t.Fatalf("first failure should stay closed, got %s", got)
	}

	allowed, state, _ = breaker.beforeRequest(now.Add(time.Second))
	if !allowed || state != circuitClosed {
		t.Fatalf("expected second request while closed, allowed=%v state=%s", allowed, state)
	}
	if got := breaker.afterRequest(false, true, now.Add(time.Second)); got != circuitOpen {
		t.Fatalf("second counted failure should open breaker, got %s", got)
	}

	allowed, state, retryAfter := breaker.beforeRequest(now.Add(2 * time.Second))
	if allowed || state != circuitOpen || retryAfter <= 0 {
		t.Fatalf("open breaker should block, allowed=%v state=%s retry_after=%s", allowed, state, retryAfter)
	}

	allowed, state, _ = breaker.beforeRequest(now.Add(12 * time.Second))
	if !allowed || state != circuitHalfOpen {
		t.Fatalf("breaker should allow a half-open probe, allowed=%v state=%s", allowed, state)
	}
	if got := breaker.afterRequest(true, false, now.Add(12*time.Second)); got != circuitClosed {
		t.Fatalf("successful half-open probe should close breaker, got %s", got)
	}
}
