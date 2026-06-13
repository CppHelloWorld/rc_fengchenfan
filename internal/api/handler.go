package api

import (
	"log/slog"
	"strings"

	"github.com/CppHelloWorld/rc_fengchenfan/internal/notification"
	"github.com/CppHelloWorld/rc_fengchenfan/internal/observability"
	"github.com/CppHelloWorld/rc_fengchenfan/internal/provider"
)

type Handler struct {
	notifications *notification.Service
	providers     *provider.Registry
	metrics       *observability.Metrics
	logger        *slog.Logger
	authToken     string
}

func NewHandler(notifications *notification.Service, providers *provider.Registry, metrics *observability.Metrics, logger *slog.Logger, authToken string) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{
		notifications: notifications,
		providers:     providers,
		metrics:       metrics,
		logger:        logger,
		authToken:     strings.TrimSpace(authToken),
	}
}
