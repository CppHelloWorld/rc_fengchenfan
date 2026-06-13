package delivery

import (
	"errors"
	"testing"
	"time"

	"github.com/CppHelloWorld/rc_fengchenfan/internal/provider"
)

func TestClassifyStatusCodes(t *testing.T) {
	cfg := provider.Config{}

	if decision := Classify(cfg, 200, nil); decision.Retry {
		t.Fatalf("200 should not retry")
	}
	if decision := Classify(cfg, 500, nil); !decision.Retry {
		t.Fatalf("500 should retry")
	}
	if decision := Classify(cfg, 429, nil); !decision.Retry {
		t.Fatalf("429 should retry")
	}
	if decision := Classify(cfg, 400, nil); decision.Retry {
		t.Fatalf("400 should not retry")
	}
}

func TestClassifyNetworkErrors(t *testing.T) {
	cfg := provider.Config{}
	decision := Classify(cfg, 0, errors.New("context deadline exceeded"))
	if !decision.Retry || decision.ErrorType != "timeout" {
		t.Fatalf("deadline should be retryable timeout, got %#v", decision)
	}
}

func TestNextDelayBounds(t *testing.T) {
	delay := NextDelay(3, time.Second, 2*time.Second)
	if delay < time.Second || delay > 3*time.Second {
		t.Fatalf("unexpected delay: %s", delay)
	}
}
