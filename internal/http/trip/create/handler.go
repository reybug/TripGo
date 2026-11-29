package create

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"mime"
	"net/http"

	"github.com/getkin/kin-openapi/openapi3"

	domain "github.com/reybug/TripGo/internal/domain/trip"
	api "github.com/reybug/TripGo/internal/generated"
	"github.com/reybug/TripGo/internal/http/response"
	"github.com/reybug/TripGo/internal/http/trip/convert"
)

type Handler struct {
	usecase usecase
	schema  *openapi3.Schema
	logger  *slog.Logger
}

func New(u usecase, schema *openapi3.Schema, logger *slog.Logger) *Handler {
	return &Handler{usecase: u, schema: schema, logger: logger}
}

func (h *Handler) Handle(w http.ResponseWriter, r *http.Request) {
	data, err := h.decode(w, r)
	if err != nil {
		response.Error(w, r, err, h.logger)
		return
	}
	input := convert.Create(data)
	if err = input.Validate(); err != nil {
		response.Error(w, r, err, h.logger)
		return
	}
	t, err := h.usecase.Execute(r.Context(), input)
	if err != nil {
		response.Error(w, r, err, h.logger)
		return
	}
	w.Header().Set("Location", "/api/v1/trips/"+t.ID.String())
	response.JSON(w, r, http.StatusCreated, convert.Trip(t), h.logger)
}

func (h *Handler) decode(w http.ResponseWriter, r *http.Request) (api.TripData, error) {
	var data api.TripData
	invalid := &domain.ValidationError{Field: "body", Message: "does not match the API contract"}
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != "application/json" {
		return data, invalid
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return data, invalid
	}
	var value any
	if err = json.Unmarshal(raw, &value); err != nil {
		return data, invalid
	}
	if err = h.schema.VisitJSON(value); err != nil {
		return data, invalid
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err = dec.Decode(&data); err != nil {
		return data, invalid
	}
	return data, nil
}
