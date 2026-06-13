package main

import (
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/CppHelloWorld/rc_fengchenfan/internal/api"
	"github.com/CppHelloWorld/rc_fengchenfan/internal/config"
	"github.com/CppHelloWorld/rc_fengchenfan/internal/delivery"
	"github.com/CppHelloWorld/rc_fengchenfan/internal/notification"
	"github.com/CppHelloWorld/rc_fengchenfan/internal/observability"
	"github.com/CppHelloWorld/rc_fengchenfan/internal/provider"
)

type app struct {
	addr       string
	configPath string
	dataPath   string
	authToken  string
	handler    *api.Handler
	worker     *delivery.Worker
}

func initBiz(logger *slog.Logger) (*app, error) {
	addr := config.Env("ADDR", ":8080")
	configPath := config.Env("PROVIDER_CONFIG", "config/providers.json")
	dataPath := config.Env("DATA_FILE", "data/notifications.json")
	authToken := os.Getenv("AUTH_TOKEN")

	registry, err := provider.LoadRegistry(configPath)
	if err != nil {
		return nil, fmt.Errorf("load provider config %q: %w", configPath, err)
	}

	store, err := notification.NewFileStore(dataPath)
	if err != nil {
		return nil, fmt.Errorf("open notification store %q: %w", dataPath, err)
	}

	metrics := observability.NewMetrics()
	service := notification.NewService(store, config.EnvInt("DEFAULT_MAX_ATTEMPTS", 6))
	dispatcher := delivery.NewDispatcher(registry, metrics)
	worker := delivery.NewWorker(store, dispatcher, metrics, logger, delivery.WorkerOptions{
		PollEvery:   config.EnvDuration("WORKER_POLL_INTERVAL", 2*time.Second),
		BatchSize:   config.EnvInt("WORKER_BATCH_SIZE", 10),
		Concurrency: config.EnvInt("WORKER_CONCURRENCY", 4),
		LockFor:     config.EnvDuration("WORKER_LOCK_FOR", 2*time.Minute),
	})
	handler := api.NewHandler(service, registry, metrics, logger, authToken)

	return &app{
		addr:       addr,
		configPath: configPath,
		dataPath:   dataPath,
		authToken:  authToken,
		handler:    handler,
		worker:     worker,
	}, nil
}
