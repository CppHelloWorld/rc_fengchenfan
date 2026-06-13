package api

import (
	"errors"
	"net/http"

	"github.com/CppHelloWorld/rc_fengchenfan/internal/notification"
)

func writeNotificationError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, notification.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "notification not found")
	case errors.Is(err, notification.ErrDuplicateReplay):
		writeError(w, http.StatusConflict, "invalid_state", "only dead letter notifications can be replayed")
	case errors.Is(err, notification.ErrInvalidRequest), errors.Is(err, notification.ErrInvalidState):
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "internal_error", "unexpected error")
	}
}
