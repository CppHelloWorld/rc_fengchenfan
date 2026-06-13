package delivery

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/CppHelloWorld/rc_fengchenfan/internal/notification"
	"github.com/CppHelloWorld/rc_fengchenfan/internal/observability"
	"github.com/CppHelloWorld/rc_fengchenfan/internal/provider"
)

type Dispatcher struct {
	registry *provider.Registry
	controls *providerControls
	client   *http.Client
}

type Result struct {
	Success    bool
	Ambiguous  bool
	StatusCode int
	ErrorType  string
	Error      string
	Duration   time.Duration
	Config     provider.Config
	RetryAfter time.Duration
	Skipped    bool
}

func NewDispatcher(registry *provider.Registry, metrics *observability.Metrics) *Dispatcher {
	return &Dispatcher{
		registry: registry,
		controls: newProviderControls(registry, metrics),
		client: &http.Client{
			Transport: &http.Transport{
				MaxIdleConns:        100,
				MaxIdleConnsPerHost: 10,
				IdleConnTimeout:     90 * time.Second,
			},
		},
	}
}

func (d *Dispatcher) ProviderConfigs() []provider.Config {
	return d.registry.Configs()
}

func (d *Dispatcher) Deliver(ctx context.Context, job *notification.Job) Result {
	cfg, ok := d.registry.Get(job.Provider)
	if !ok {
		return Result{
			Success:   false,
			ErrorType: "provider_not_found",
			Error:     fmt.Sprintf("provider %q is not configured", job.Provider),
			Config:    provider.Config{MaxAttempts: 1},
			Skipped:   true,
		}
	}

	control, ok := d.controls.get(cfg.Name)
	if !ok {
		return Result{
			Success:   false,
			ErrorType: "provider_control_not_found",
			Error:     fmt.Sprintf("provider %q control is not initialized", cfg.Name),
			Config:    cfg,
			Skipped:   true,
		}
	}

	permit, retryAfter, allowed := control.beforeRequest(time.Now())
	if !allowed {
		return Result{
			Success:    false,
			ErrorType:  "circuit_open",
			Error:      circuitOpenError(cfg.Name, retryAfter),
			Config:     cfg,
			RetryAfter: retryAfter,
			Skipped:    true,
		}
	}
	success := false
	countedFailure := false
	defer func() {
		permit.finish(success, countedFailure, time.Now())
	}()

	if err := control.waitRateLimit(ctx); err != nil {
		return Result{
			Success:   false,
			ErrorType: "rate_limit_wait_canceled",
			Error:     err.Error(),
			Config:    cfg,
			Skipped:   true,
		}
	}

	release, err := control.acquireConcurrency(ctx)
	if err != nil {
		return Result{
			Success:   false,
			ErrorType: "concurrency_wait_canceled",
			Error:     err.Error(),
			Config:    cfg,
			Skipped:   true,
		}
	}
	defer release()

	if result, handled := d.reconcileAmbiguous(ctx, cfg, job); handled {
		if result.Success {
			success = true
		} else {
			countedFailure = result.ErrorType == "idempotency_query_error" || result.ErrorType == "idempotency_query_retryable_status"
		}
		return result
	}

	rendered, err := provider.Render(cfg, job)
	if err != nil {
		return Result{
			Success:   false,
			ErrorType: "render_error",
			Error:     err.Error(),
			Config:    cfg,
		}
	}

	req, err := provider.NewHTTPRequest(rendered)
	if err != nil {
		return Result{
			Success:   false,
			ErrorType: "request_build_error",
			Error:     err.Error(),
			Config:    cfg,
		}
	}

	timeout := cfg.Timeout()
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req = req.WithContext(reqCtx)

	start := time.Now()
	resp, err := d.client.Do(req)
	duration := time.Since(start)
	if err != nil {
		decision := Classify(cfg, 0, err)
		countedFailure = true
		return Result{
			Success:   false,
			Ambiguous: cfg.Idempotency.Enabled && decision.ErrorType == "timeout",
			ErrorType: decision.ErrorType,
			Error:     decision.Message,
			Duration:  duration,
			Config:    cfg,
		}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	if cfg.IsSuccessStatus(resp.StatusCode) {
		success = true
		return Result{
			Success:    true,
			StatusCode: resp.StatusCode,
			Duration:   duration,
			Config:     cfg,
		}
	}

	decision := Classify(cfg, resp.StatusCode, nil)
	countedFailure = decision.Retry
	return Result{
		Success:    false,
		StatusCode: resp.StatusCode,
		ErrorType:  decision.ErrorType,
		Error:      fmt.Sprintf("%s: %d", decision.Message, resp.StatusCode),
		Duration:   duration,
		Config:     cfg,
	}
}

func (d *Dispatcher) reconcileAmbiguous(ctx context.Context, cfg provider.Config, job *notification.Job) (Result, bool) {
	if job.Status != notification.StatusAmbiguous || !cfg.HasIdempotencyQuery() {
		return Result{}, false
	}

	rendered, err := provider.RenderIdempotencyQuery(cfg, job)
	if err != nil {
		return Result{
			Success:    false,
			ErrorType:  "idempotency_query_render_error",
			Error:      err.Error(),
			Config:     cfg,
			RetryAfter: cfg.InitialDelay(),
			Skipped:    true,
		}, true
	}
	req, err := provider.NewHTTPRequest(rendered)
	if err != nil {
		return Result{
			Success:    false,
			ErrorType:  "idempotency_query_build_error",
			Error:      err.Error(),
			Config:     cfg,
			RetryAfter: cfg.InitialDelay(),
			Skipped:    true,
		}, true
	}

	reqCtx, cancel := context.WithTimeout(ctx, cfg.Timeout())
	defer cancel()
	req = req.WithContext(reqCtx)

	start := time.Now()
	resp, err := d.client.Do(req)
	duration := time.Since(start)
	if err != nil {
		return Result{
			Success:    false,
			ErrorType:  "idempotency_query_error",
			Error:      err.Error(),
			Duration:   duration,
			Config:     cfg,
			RetryAfter: cfg.InitialDelay(),
			Skipped:    true,
		}, true
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	if cfg.IsSuccessStatus(resp.StatusCode) {
		return Result{
			Success:    true,
			StatusCode: resp.StatusCode,
			ErrorType:  "idempotency_query_confirmed",
			Duration:   duration,
			Config:     cfg,
		}, true
	}
	if resp.StatusCode == http.StatusNotFound {
		return Result{}, false
	}
	if cfg.ShouldRetryStatus(resp.StatusCode) {
		return Result{
			Success:    false,
			StatusCode: resp.StatusCode,
			ErrorType:  "idempotency_query_retryable_status",
			Error:      fmt.Sprintf("idempotency query retryable status: %d", resp.StatusCode),
			Duration:   duration,
			Config:     cfg,
			RetryAfter: cfg.InitialDelay(),
			Skipped:    true,
		}, true
	}
	return Result{
		Success:    false,
		StatusCode: resp.StatusCode,
		ErrorType:  "idempotency_query_failed",
		Error:      fmt.Sprintf("idempotency query failed with status: %d", resp.StatusCode),
		Duration:   duration,
		Config:     cfg,
		RetryAfter: cfg.InitialDelay(),
		Skipped:    true,
	}, true
}
