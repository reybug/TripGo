package listpositions

import (
	"log/slog"
	"net/http"

	api "github.com/reybug/TripGo/internal/generated"
	"github.com/reybug/TripGo/internal/http/response"
	"github.com/reybug/TripGo/internal/http/trip/convert"
)

type Handler struct {
	usecase usecase
	logger  *slog.Logger
}

func New(u usecase, logger *slog.Logger) *Handler { return &Handler{usecase: u, logger: logger} }
func (h *Handler) Handle(w http.ResponseWriter, r *http.Request, id api.TripId) {
	values, err := h.usecase.Execute(r.Context(), id)
	if err != nil {
		response.Error(w, r, err, h.logger)
		return
	}
	result := make([]api.TripPosition, 0, len(values))
	for _, value := range values {
		result = append(result, convert.Position(value))
	}
	response.JSON(w, r, 200, api.TripPositionsResponse{Positions: result}, h.logger)
}
