package delivery

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/CppHelloWorld/rc_fengchenfan/internal/observability"
	"github.com/CppHelloWorld/rc_fengchenfan/internal/provider"
)

type providerControls struct {
	mu       sync.RWMutex
	metrics  *observability.Metrics
	controls map[string]*providerControl
}

type providerControl struct {
	name    string
	limiter *tokenBucket
	sem     chan struct{}
	breaker *circuitBreaker
	metrics *observability.Metrics
}

type providerPermit struct {
	control *providerControl
	state   string
}

func newProviderControls(registry *provider.Registry, metrics *observability.Metrics) *providerControls {
	controls := &providerControls{
		metrics:  metrics,
		controls: map[string]*providerControl{},
	}
	for _, cfg := range registry.Configs() {
		control := newProviderControl(cfg, metrics)
		controls.controls[cfg.Name] = control
		if metrics != nil {
			metrics.SetCircuitState(cfg.Name, circuitClosed)
		}
	}
	return controls
}

func newProviderControl(cfg provider.Config, metrics *observability.Metrics) *providerControl {
	maxConcurrency := cfg.MaxConcurrency
	if maxConcurrency <= 0 {
		maxConcurrency = 1
	}
	return &providerControl{
		name:    cfg.Name,
		limiter: newTokenBucket(cfg.RateLimitPerSec),
		sem:     make(chan struct{}, maxConcurrency),
		breaker: newCircuitBreaker(cfg.CircuitBreaker),
		metrics: metrics,
	}
}

func (c *providerControls) get(name string) (*providerControl, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	control, ok := c.controls[name]
	return control, ok
}

func (c *providerControl) beforeRequest(now time.Time) (*providerPermit, time.Duration, bool) {
	allowed, state, retryAfter := c.breaker.beforeRequest(now)
	if c.metrics != nil {
		c.metrics.SetCircuitState(c.name, c.breaker.currentState())
		if !allowed {
			c.metrics.IncCircuitBlocked(c.name)
		}
	}
	if !allowed {
		return nil, retryAfter, false
	}
	return &providerPermit{control: c, state: state}, 0, true
}

func (c *providerControl) waitRateLimit(ctx context.Context) error {
	waited, err := c.limiter.Wait(ctx)
	if c.metrics != nil {
		c.metrics.ObserveRateLimitWait(c.name, waited)
	}
	return err
}

func (c *providerControl) acquireConcurrency(ctx context.Context) (func(), error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case c.sem <- struct{}{}:
		if c.metrics != nil {
			c.metrics.AddInflight(c.name, 1)
		}
		return func() {
			<-c.sem
			if c.metrics != nil {
				c.metrics.AddInflight(c.name, -1)
			}
		}, nil
	}
}

func (p *providerPermit) finish(success bool, countedFailure bool, now time.Time) {
	if p == nil || p.control == nil {
		return
	}
	state := p.control.breaker.afterRequest(success, countedFailure, now)
	if p.control.metrics != nil {
		p.control.metrics.SetCircuitState(p.control.name, state)
	}
}

func circuitOpenError(providerName string, retryAfter time.Duration) string {
	return fmt.Sprintf("provider %q circuit is open, retry after %s", providerName, retryAfter.Round(time.Second))
}
