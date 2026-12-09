package finish

import (
	"context"

	pb "github.com/reybug/TripGo/internal/generated/trip/v1"
	"github.com/reybug/TripGo/internal/grpc/domainerror"
	"github.com/reybug/TripGo/internal/grpc/trip/convert"
)

type Handler struct{ uc usecase }

func New(u usecase) *Handler { return &Handler{uc: u} }
func (h *Handler) FinishTrip(ctx context.Context, r *pb.FinishTripRequest) (*pb.Trip, error) {
	id, err := convert.ID(r.GetTripId())
	if err != nil {
		return nil, domainerror.Map(err)
	}
	value, err := h.uc.Execute(ctx, id)
	if err != nil {
		return nil, domainerror.Map(err)
	}
	return convert.Trip(value), nil
}
