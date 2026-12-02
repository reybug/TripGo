package server

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	domain "github.com/reybug/TripGo/internal/domain/trip"
	api "github.com/reybug/TripGo/internal/generated"
	"github.com/reybug/TripGo/internal/http/response"
	"github.com/reybug/TripGo/internal/http/trip/create"
	"github.com/reybug/TripGo/internal/http/trip/finish"
	"github.com/reybug/TripGo/internal/http/trip/get"
	"github.com/reybug/TripGo/internal/http/trip/listpositions"
	"github.com/reybug/TripGo/internal/http/trip/saveposition"
)

type API struct {
	savePosition  *saveposition.Handler
	listPositions *listpositions.Handler
	create        *create.Handler
	get           *get.Handler
	finish        *finish.Handler
	db            readiness
	timeout       time.Duration
	logger        *slog.Logger
}

func New(c *create.Handler, g *get.Handler, f *finish.Handler, db readiness, timeout time.Duration, logger *slog.Logger) *API {
	return &API{create: c, get: g, finish: f, db: db, timeout: timeout, logger: logger}
}

func (a *API) CreateTrip(w http.ResponseWriter, r *http.Request, _ api.CreateTripParams) {
	a.create.Handle(w, r)
}

func (a *API) GetTrip(w http.ResponseWriter, r *http.Request, id api.TripId) { a.get.Handle(w, r, id) }

func (a *API) FinishTrip(w http.ResponseWriter, r *http.Request, id api.TripId) {
	a.finish.Handle(w, r, id)
}

func (a *API) Health(w http.ResponseWriter, r *http.Request) {
	response.JSON(w, r, 200, api.HealthResponse{Status: api.Ok}, a.logger)
}

func (a *API) Ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), a.timeout)
	defer cancel()
	if err := a.db.Ping(ctx); err != nil {
		response.JSON(w, r, 503, api.HealthResponse{Status: api.Unavailable}, a.logger)
		return
	}
	response.JSON(w, r, 200, api.HealthResponse{Status: api.Ok}, a.logger)
}

func (a *API) Invalid(w http.ResponseWriter, r *http.Request, _ error) {
	response.Error(w, r, &domain.ValidationError{Field: "request", Message: "invalid parameter"}, a.logger)
}

func (a *API) SetPositions(save *saveposition.Handler, list *listpositions.Handler) {
	a.savePosition = save
	a.listPositions = list
}

func (a *API) CreateTripPosition(w http.ResponseWriter, r *http.Request, id api.TripId) {
	a.savePosition.Handle(w, r, id)
}

func (a *API) ListTripPositions(w http.ResponseWriter, r *http.Request, id api.TripId) {
	a.listPositions.Handle(w, r, id)
}
