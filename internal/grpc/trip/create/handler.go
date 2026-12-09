package create

import (
	"context"

	pb "github.com/reybug/TripGo/internal/generated/trip/v1"
	"github.com/reybug/TripGo/internal/grpc/domainerror"
	"github.com/reybug/TripGo/internal/grpc/trip/convert"
)

type Handler struct{ uc usecase }

func New(u usecase) *Handler { return &Handler{uc: u} }
func (h *Handler) CreateTrip(ctx context.Context, r *pb.CreateTripRequest) (*pb.Trip, error) {
	data, err := convert.Create(r)
	if err != nil {
		return nil, domainerror.Map(err)
	}
	value, err := h.uc.Execute(ctx, data)
	if err != nil {
		return nil, domainerror.Map(err)
	}
	return convert.Trip(value), nil
}
