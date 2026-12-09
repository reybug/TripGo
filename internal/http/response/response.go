package response

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/reybug/TripGo/internal/http/domainerror"
)

func JSON(w http.ResponseWriter, r *http.Request, status int, body any, logger *slog.Logger) {
	w.Header().Set("Content-Type", "application/json")
	encode(w, r, status, body, logger)
}

func Error(w http.ResponseWriter, r *http.Request, err error, logger *slog.Logger) {
	status, body := domainerror.Problem(err)
	instance := r.URL.Path
	body.Instance = &instance
	span := trace.SpanFromContext(r.Context())
	span.SetStatus(codes.Error, body.Code)
	span.SetAttributes(attribute.String("error.type", body.Code))
	if status >= 500 {
		span.RecordError(err)
		logger.ErrorContext(r.Context(), "request failed", "error", err)
	}
	w.Header().Set("Content-Type", "application/problem+json")
	encode(w, r, status, body, logger)
}

func encode(w http.ResponseWriter, r *http.Request, status int, body any, logger *slog.Logger) {
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		logger.ErrorContext(r.Context(), "write response", "error", err)
	}
}
