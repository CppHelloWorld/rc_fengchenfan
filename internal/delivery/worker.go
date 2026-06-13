package delivery

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/CppHelloWorld/rc_fengchenfan/internal/notification"
	"github.com/CppHelloWorld/rc_fengchenfan/internal/observability"
)

type Worker struct {
	store       notification.Store
	dispatcher  *Dispatcher
	metrics     *observability.Metrics
	logger      *slog.Logger
	pollEvery   time.Duration
	batchSize   int
	concurrency int
	lockFor     time.Duration
	now         func() time.Time
}

type WorkerOptions struct {
	PollEvery   time.Duration
	BatchSize   int
	Concurrency int
	LockFor     time.Duration
}

func NewWorker(store notification.Store, dispatcher *Dispatcher, metrics *observability.Metrics, logger *slog.Logger, opts WorkerOptions) *Worker {
	if opts.PollEvery <= 0 {
		opts.PollEvery = 2 * time.Second
	}
	if opts.BatchSize <= 0 {
		opts.BatchSize = 10
	}
	if opts.Concurrency <= 0 {
		opts.Concurrency = 4
	}
	if opts.LockFor <= 0 {
		opts.LockFor = 2 * time.Minute
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Worker{
		store:       store,
		dispatcher:  dispatcher,
		metrics:     metrics,
		logger:      logger,
		pollEvery:   opts.PollEvery,
		batchSize:   opts.BatchSize,
		concurrency: opts.Concurrency,
		lockFor:     opts.LockFor,
		now:         time.Now,
	}
}

func (w *Worker) Start(ctx context.Context) {
	ticker := time.NewTicker(w.pollEvery)
	defer ticker.Stop()

	for {
		w.RunOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (w *Worker) RunOnce(ctx context.Context) {
	now := w.now().UTC()
	var jobs []*notification.Job
	for _, cfg := range w.dispatcher.ProviderConfigs() {
		limit := providerBatchSize(w.batchSize, cfg.MaxConcurrency)
		providerJobs, err := w.store.ListDueJobsByProvider(ctx, cfg.Name, now, limit, w.lockFor)
		if err != nil {
			w.logger.Error("list due notifications by provider", "provider", cfg.Name, "error", err)
			continue
		}
		jobs = append(jobs, providerJobs...)
	}
	if len(jobs) == 0 {
		return
	}

	sem := make(chan struct{}, w.concurrency)
	var wg sync.WaitGroup
	for _, job := range jobs {
		job := job
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			w.process(ctx, job)
		}()
	}
	wg.Wait()
}

func (w *Worker) process(ctx context.Context, job *notification.Job) {
	attemptNo := job.Attempts + 1
	startedAt := w.now().UTC()
	if w.metrics != nil {
		w.metrics.ObserveJobLag(job.Provider, startedAt.Sub(job.NextAttemptAt))
	}
	result := w.dispatcher.Deliver(ctx, job)
	now := w.now().UTC()

	attempt := notification.Attempt{
		JobID:          job.ID,
		AttemptNo:      attemptNo,
		Skipped:        result.Skipped,
		Success:        result.Success,
		Ambiguous:      result.Ambiguous,
		StatusCode:     result.StatusCode,
		ErrorType:      result.ErrorType,
		Error:          result.Error,
		DurationMillis: result.Duration.Milliseconds(),
		CreatedAt:      now,
	}

	if !result.Skipped {
		job.Attempts = attemptNo
	}
	job.UpdatedAt = now
	job.LockedUntil = nil

	if w.metrics != nil {
		if result.Skipped {
			w.metrics.IncSkipped(job.Provider, result.ErrorType)
		} else {
			w.metrics.ObserveDelivery(job.Provider, result.Success, result.StatusCode, result.ErrorType, result.Duration)
		}
	}

	if result.Success {
		job.Status = notification.StatusDelivered
		job.LastError = ""
		job.DeliveredAt = &now
		job.NextAttemptAt = now
	} else if result.Ambiguous {
		cfg := result.Config
		maxAttempts := cfg.MaxAttempts
		if maxAttempts <= 0 {
			maxAttempts = job.MaxAttempts
		}
		if maxAttempts <= 0 {
			maxAttempts = 6
		}
		job.LastError = result.Error
		if attemptNo < maxAttempts {
			job.Status = notification.StatusAmbiguous
			job.NextAttemptAt = now.Add(NextDelay(attemptNo, cfg.InitialDelay(), cfg.MaxDelay()))
			if w.metrics != nil {
				w.metrics.IncRetried(job.Provider, job.EventType, result.ErrorType)
			}
		} else {
			job.Status = notification.StatusDeadLetter
			job.LastError = result.Error + "; ambiguous delivery unresolved after max attempts"
			job.NextAttemptAt = now
			if w.metrics != nil {
				w.metrics.IncDeadLetter(job.Provider, job.EventType, result.ErrorType)
			}
		}
	} else if result.Skipped {
		job.Status = notification.StatusRetrying
		job.LastError = result.Error
		delay := result.RetryAfter
		if delay <= 0 {
			delay = result.Config.InitialDelay()
		}
		job.NextAttemptAt = now.Add(delay)
		if w.metrics != nil {
			w.metrics.IncRetried(job.Provider, job.EventType, result.ErrorType)
		}
	} else {
		cfg := result.Config
		retryable := false
		if result.StatusCode > 0 {
			retryable = cfg.ShouldRetryStatus(result.StatusCode)
		} else {
			retryable = result.ErrorType == "network_error" || result.ErrorType == "timeout"
		}
		if result.ErrorType == "provider_not_found" || result.ErrorType == "render_error" || result.ErrorType == "request_build_error" {
			retryable = false
		}
		maxAttempts := cfg.MaxAttempts
		if maxAttempts <= 0 {
			maxAttempts = job.MaxAttempts
		}
		if maxAttempts <= 0 {
			maxAttempts = 6
		}
		job.LastError = result.Error
		if retryable && attemptNo < maxAttempts {
			job.Status = notification.StatusRetrying
			job.NextAttemptAt = now.Add(NextDelay(attemptNo, cfg.InitialDelay(), cfg.MaxDelay()))
			if w.metrics != nil {
				w.metrics.IncRetried(job.Provider, job.EventType, result.ErrorType)
			}
		} else {
			job.Status = notification.StatusDeadLetter
			job.NextAttemptAt = now
			if w.metrics != nil {
				w.metrics.IncDeadLetter(job.Provider, job.EventType, result.ErrorType)
			}
		}
	}

	if err := w.store.SaveAttempt(ctx, job, attempt); err != nil {
		w.logger.Error("save delivery attempt", "notification_id", job.ID, "error", err)
		return
	}
	w.logger.Info("delivery attempt finished",
		"notification_id", job.ID,
		"provider", job.Provider,
		"status", job.Status,
		"attempt", attemptNo,
		"success", result.Success,
		"status_code", result.StatusCode,
		"error_type", result.ErrorType,
	)
}
