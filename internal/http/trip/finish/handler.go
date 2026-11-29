package finish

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
	t, err := h.usecase.Execute(r.Context(), id)
	if err != nil {
		response.Error(w, r, err, h.logger)
		return
	}
	response.JSON(w, r, http.StatusOK, convert.Trip(t), h.logger)
}
