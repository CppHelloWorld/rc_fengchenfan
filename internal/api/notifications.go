package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/CppHelloWorld/rc_fengchenfan/internal/notification"
)

func (h *Handler) notificationsRoot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}

	var req notification.SubmitRequest
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if _, ok := h.providers.Get(req.Provider); !ok {
		writeError(w, http.StatusBadRequest, "unknown_provider", "provider is not configured")
		return
	}

	result, err := h.notifications.Submit(r.Context(), req, r.Header.Get("Idempotency-Key"))
	if err != nil {
		if errors.Is(err, notification.ErrInvalidRequest) {
			writeError(w, http.StatusBadRequest, "invalid_request", "provider, event_type, business_key, payload and Idempotency-Key are required")
			return
		}
		h.logger.Error("submit notification", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to submit notification")
		return
	}
	if h.metrics != nil && !result.Duplicate {
		h.metrics.IncAccepted(req.Provider, req.EventType)
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"notification_id": result.Job.ID,
		"status":          result.Job.Status,
		"duplicate":       result.Duplicate,
	})
}

func (h *Handler) notificationByID(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/v1/notifications/")
	path = strings.Trim(path, "/")
	if path == "" {
		writeError(w, http.StatusNotFound, "not_found", "notification id is required")
		return
	}

	if strings.HasSuffix(path, "/replay") {
		id := strings.TrimSuffix(path, "/replay")
		h.replay(w, r, strings.Trim(id, "/"))
		return
	}

	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	job, err := h.notifications.Get(r.Context(), path)
	if err != nil {
		writeNotificationError(w, err)
		return
	}
	attempts, err := h.notifications.Attempts(r.Context(), path)
	if err != nil {
		writeNotificationError(w, err)
		return
	}
	ledger, err := h.notifications.Ledger(r.Context(), path)
	if err != nil {
		writeNotificationError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"notification": job,
		"attempts":     attempts,
		"ledger":       ledger,
	})
}

func (h *Handler) replay(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	job, err := h.notifications.Replay(r.Context(), id)
	if err != nil {
		writeNotificationError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"notification_id": job.ID,
		"status":          job.Status,
	})
}
