package config

import (
	"testing"
	"time"
)

func TestEnv(t *testing.T) {
	t.Setenv("TEST_ENV_STRING", "value")

	if got := Env("TEST_ENV_STRING", "fallback"); got != "value" {
		t.Fatalf("expected env value, got %q", got)
	}
	if got := Env("TEST_ENV_MISSING", "fallback"); got != "fallback" {
		t.Fatalf("expected fallback, got %q", got)
	}
}

func TestEnvInt(t *testing.T) {
	t.Setenv("TEST_ENV_INT", "12")
	t.Setenv("TEST_ENV_BAD_INT", "abc")
	t.Setenv("TEST_ENV_NEGATIVE_INT", "-1")

	if got := EnvInt("TEST_ENV_INT", 3); got != 12 {
		t.Fatalf("expected parsed int, got %d", got)
	}
	if got := EnvInt("TEST_ENV_BAD_INT", 3); got != 3 {
		t.Fatalf("expected fallback for bad int, got %d", got)
	}
	if got := EnvInt("TEST_ENV_NEGATIVE_INT", 3); got != 3 {
		t.Fatalf("expected fallback for negative int, got %d", got)
	}
}

func TestEnvDuration(t *testing.T) {
	t.Setenv("TEST_ENV_DURATION", "2s")
	t.Setenv("TEST_ENV_DURATION_MILLIS", "150")
	t.Setenv("TEST_ENV_BAD_DURATION", "abc")

	if got := EnvDuration("TEST_ENV_DURATION", time.Second); got != 2*time.Second {
		t.Fatalf("expected parsed duration, got %s", got)
	}
	if got := EnvDuration("TEST_ENV_DURATION_MILLIS", time.Second); got != 150*time.Millisecond {
		t.Fatalf("expected millisecond fallback parse, got %s", got)
	}
	if got := EnvDuration("TEST_ENV_BAD_DURATION", time.Second); got != time.Second {
		t.Fatalf("expected fallback duration, got %s", got)
	}
}
