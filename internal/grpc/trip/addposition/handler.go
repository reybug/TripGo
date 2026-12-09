package addposition

import (
	"context"

	pb "github.com/reybug/TripGo/internal/generated/trip/v1"
	"github.com/reybug/TripGo/internal/grpc/domainerror"
	"github.com/reybug/TripGo/internal/grpc/trip/convert"
)

type Handler struct{ uc usecase }

func New(u usecase) *Handler { return &Handler{uc: u} }
func (h *Handler) AddPosition(ctx context.Context, r *pb.AddPositionRequest) (*pb.Position, error) {
	id, data, err := convert.PositionData(r)
	if err != nil {
		return nil, domainerror.Map(err)
	}
	value, err := h.uc.Execute(ctx, id, data)
	if err != nil {
		return nil, domainerror.Map(err)
	}
	return convert.Position(value), nil
}
