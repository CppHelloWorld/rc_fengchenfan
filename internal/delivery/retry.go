package delivery

import (
	"errors"
	"math/rand"
	"net"
	"strings"
	"time"

	"github.com/CppHelloWorld/rc_fengchenfan/internal/provider"
)

type Decision struct {
	Retry     bool
	ErrorType string
	Message   string
}

func Classify(cfg provider.Config, statusCode int, err error) Decision {
	if err != nil {
		errorType := "network_error"
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			errorType = "timeout"
		} else if strings.Contains(strings.ToLower(err.Error()), "context deadline exceeded") {
			errorType = "timeout"
		}
		return Decision{Retry: true, ErrorType: errorType, Message: err.Error()}
	}

	if cfg.IsSuccessStatus(statusCode) {
		return Decision{Retry: false, ErrorType: "", Message: ""}
	}

	if cfg.ShouldRetryStatus(statusCode) {
		return Decision{Retry: true, ErrorType: "retryable_status", Message: "retryable status code"}
	}

	return Decision{Retry: false, ErrorType: "non_retryable_status", Message: "non retryable status code"}
}

func NextDelay(attempt int, initial, max time.Duration) time.Duration {
	if initial <= 0 {
		initial = time.Minute
	}
	if max <= 0 {
		max = time.Hour
	}
	if attempt < 1 {
		attempt = 1
	}

	delay := initial
	for i := 1; i < attempt; i++ {
		delay *= 2
		if delay >= max {
			delay = max
			break
		}
	}
	if delay > max {
		delay = max
	}
	if delay <= time.Millisecond {
		return delay
	}

	jitter := time.Duration(rand.Int63n(int64(delay / 2)))
	return delay + jitter
}
