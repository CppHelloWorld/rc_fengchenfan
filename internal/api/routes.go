package api

import "net/http"

func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", h.health)
	mux.Handle("/metrics", h.metrics.Handler())
	mux.HandleFunc("/debug/sink/", h.debugSink)
	mux.Handle("/v1/notifications", h.requireAuth(http.HandlerFunc(h.notificationsRoot)))
	mux.Handle("/v1/notifications/", h.requireAuth(http.HandlerFunc(h.notificationByID)))
	mux.Handle("/v1/stats", h.requireAuth(http.HandlerFunc(h.stats)))
	return mux
}
