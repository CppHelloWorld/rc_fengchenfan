package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	app, err := initBiz(logger)
	if err != nil {
		logger.Error("initialize application", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go app.worker.Start(ctx)

	server := &http.Server{
		Addr:              app.addr,
		Handler:           app.handler.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go shutdownOnSignal(ctx, server, logger)

	logger.Info("api notification service started",
		"addr", app.addr,
		"provider_config", app.configPath,
		"data_file", app.dataPath,
		"auth_enabled", app.authToken != "",
	)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error("http server stopped", "error", err)
		os.Exit(1)
	}
	logger.Info("api notification service stopped")
}

func shutdownOnSignal(ctx context.Context, server *http.Server, logger *slog.Logger) {
	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("http shutdown", "error", err)
	}
}
