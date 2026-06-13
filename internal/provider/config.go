package provider

import (
	"encoding/json"
	"errors"
	"os"
	"sort"
	"strings"
	"time"
)

type Registry struct {
	providers map[string]Config
}

type ConfigFile struct {
	Providers []Config `json:"providers"`
}

type Config struct {
	Name             string            `json:"name"`
	Method           string            `json:"method"`
	URL              string            `json:"url"`
	Headers          map[string]string `json:"headers"`
	BodyTemplate     string            `json:"body_template"`
	TimeoutMillis    int               `json:"timeout_ms"`
	MaxAttempts      int               `json:"max_attempts"`
	InitialDelaySecs int               `json:"initial_delay_seconds"`
	MaxDelaySecs     int               `json:"max_delay_seconds"`
	RetryStatusCodes []int             `json:"retry_status_codes"`
	SuccessCodes     []int             `json:"success_status_codes"`
	MaxConcurrency   int               `json:"max_concurrency"`
	RateLimitPerSec  int               `json:"rate_limit_per_second"`
	CircuitBreaker   CircuitBreaker    `json:"circuit_breaker"`
	Idempotency      IdempotencyConfig `json:"idempotency"`
}

type CircuitBreaker struct {
	FailureThreshold    int `json:"failure_threshold"`
	OpenSeconds         int `json:"open_seconds"`
	HalfOpenMaxRequests int `json:"half_open_max_requests"`
}

type IdempotencyConfig struct {
	Enabled        bool   `json:"enabled"`
	Header         string `json:"header"`
	QuerySupported bool   `json:"query_supported"`
	QueryMethod    string `json:"query_method"`
	QueryURL       string `json:"query_url"`
}

func LoadRegistry(path string) (*Registry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var file ConfigFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, err
	}

	registry := &Registry{providers: map[string]Config{}}
	for _, cfg := range file.Providers {
		cfg.Name = strings.TrimSpace(cfg.Name)
		cfg.Method = strings.ToUpper(strings.TrimSpace(cfg.Method))
		if cfg.Name == "" || cfg.URL == "" {
			return nil, errors.New("provider name and url are required")
		}
		if cfg.Method == "" {
			cfg.Method = "POST"
		}
		if cfg.Headers == nil {
			cfg.Headers = map[string]string{}
		}
		if cfg.BodyTemplate == "" {
			cfg.BodyTemplate = `{{ toJSON .Job.Payload }}`
		}
		if cfg.TimeoutMillis <= 0 {
			cfg.TimeoutMillis = 3000
		}
		if cfg.MaxAttempts <= 0 {
			cfg.MaxAttempts = 6
		}
		if cfg.InitialDelaySecs <= 0 {
			cfg.InitialDelaySecs = 60
		}
		if cfg.MaxDelaySecs <= 0 {
			cfg.MaxDelaySecs = 3600
		}
		if cfg.MaxConcurrency <= 0 {
			cfg.MaxConcurrency = 2
		}
		if cfg.RateLimitPerSec <= 0 {
			cfg.RateLimitPerSec = 10
		}
		if cfg.CircuitBreaker.FailureThreshold <= 0 {
			cfg.CircuitBreaker.FailureThreshold = 5
		}
		if cfg.CircuitBreaker.OpenSeconds <= 0 {
			cfg.CircuitBreaker.OpenSeconds = 30
		}
		if cfg.CircuitBreaker.HalfOpenMaxRequests <= 0 {
			cfg.CircuitBreaker.HalfOpenMaxRequests = 1
		}
		if cfg.Idempotency.Enabled && cfg.Idempotency.Header == "" {
			cfg.Idempotency.Header = "X-Idempotency-Key"
		}
		if cfg.Idempotency.QuerySupported && cfg.Idempotency.QueryMethod == "" {
			cfg.Idempotency.QueryMethod = "GET"
		}
		cfg.Idempotency.QueryMethod = strings.ToUpper(strings.TrimSpace(cfg.Idempotency.QueryMethod))
		registry.providers[cfg.Name] = cfg
	}
	return registry, nil
}

func (r *Registry) Get(name string) (Config, bool) {
	cfg, ok := r.providers[strings.TrimSpace(name)]
	return cfg, ok
}

func (r *Registry) Names() []string {
	names := make([]string, 0, len(r.providers))
	for name := range r.providers {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (r *Registry) Configs() []Config {
	names := r.Names()
	configs := make([]Config, 0, len(names))
	for _, name := range names {
		configs = append(configs, r.providers[name])
	}
	return configs
}

func (c Config) Timeout() time.Duration {
	return time.Duration(c.TimeoutMillis) * time.Millisecond
}

func (c Config) InitialDelay() time.Duration {
	return time.Duration(c.InitialDelaySecs) * time.Second
}

func (c Config) MaxDelay() time.Duration {
	return time.Duration(c.MaxDelaySecs) * time.Second
}

func (c Config) CircuitOpenDuration() time.Duration {
	return time.Duration(c.CircuitBreaker.OpenSeconds) * time.Second
}

func (c Config) IsSuccessStatus(code int) bool {
	if len(c.SuccessCodes) == 0 {
		return code >= 200 && code <= 299
	}
	for _, allowed := range c.SuccessCodes {
		if code == allowed {
			return true
		}
	}
	return false
}

func (c Config) ShouldRetryStatus(code int) bool {
	for _, retryCode := range c.RetryStatusCodes {
		if retryCode == code {
			return true
		}
	}
	if code == 408 || code == 425 || code == 429 {
		return true
	}
	return code >= 500 && code <= 599
}

func (c Config) HasIdempotencyQuery() bool {
	return c.Idempotency.Enabled && c.Idempotency.QuerySupported && c.Idempotency.QueryURL != ""
}
