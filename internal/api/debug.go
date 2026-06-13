package api

import (
	"io"
	"net/http"
	"strconv"
	"time"
)

func (h *Handler) debugSink(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	delayParam := r.URL.Query().Get("delay_ms")
	if delayParam != "" {
		delayMillis, _ := strconv.Atoi(delayParam)
		if delayMillis > 0 && delayMillis <= 10000 {
			time.Sleep(time.Duration(delayMillis) * time.Millisecond)
		}
	}

	status := http.StatusOK
	if statusParam := r.URL.Query().Get("status"); statusParam != "" {
		if parsed, err := strconv.Atoi(statusParam); err == nil && parsed >= 100 && parsed <= 599 {
			status = parsed
		}
	}
	body, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
	h.logger.Info("debug sink received notification",
		"path", r.URL.Path,
		"status", status,
		"notification_id", r.Header.Get("X-Notification-ID"),
		"idempotency_key", r.Header.Get("X-Idempotency-Key"),
		"body", string(body),
	)
	writeJSON(w, status, map[string]any{
		"received": true,
		"status":   status,
	})
}
