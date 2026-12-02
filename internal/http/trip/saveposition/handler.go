package saveposition

import (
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
	"github.com/reybug/TripGo/internal/model"
)

type Handler struct {
	usecase usecase
	schema  *openapi3.Schema
	logger  *slog.Logger
}

func New(u usecase, schema *openapi3.Schema, logger *slog.Logger) *Handler {
	return &Handler{usecase: u, schema: schema, logger: logger}
}

func (h *Handler) Handle(w http.ResponseWriter, r *http.Request, id api.TripId) {
	data, err := h.decode(w, r)
	if err != nil {
		response.Error(w, r, err, h.logger)
		return
	}
	value, err := h.usecase.Execute(r.Context(), id, model.PositionData{Coordinates: domain.Coordinates{Latitude: data.Coordinates.Latitude, Longitude: data.Coordinates.Longitude}, RecordedAt: data.RecordedAt})
	if err != nil {
		response.Error(w, r, err, h.logger)
		return
	}
	response.JSON(w, r, 201, convert.Position(value), h.logger)
}

func (h *Handler) decode(w http.ResponseWriter, r *http.Request) (api.PositionData, error) {
	var data api.PositionData
	invalid := &domain.ValidationError{Field: "body", Message: "does not match position contract"}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		return data, invalid
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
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
	if err = json.Unmarshal(raw, &data); err != nil {
		return data, invalid
	}
	return data, nil
}
