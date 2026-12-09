package listpositions

import (
	"context"

	pb "github.com/reybug/TripGo/internal/generated/trip/v1"
	"github.com/reybug/TripGo/internal/grpc/domainerror"
	"github.com/reybug/TripGo/internal/grpc/trip/convert"
)

type Handler struct{ uc usecase }

func New(u usecase) *Handler { return &Handler{uc: u} }
func (h *Handler) ListPositions(ctx context.Context, r *pb.ListPositionsRequest) (*pb.ListPositionsResponse, error) {
	id, err := convert.ID(r.GetTripId())
	if err != nil {
		return nil, domainerror.Map(err)
	}
	values, err := h.uc.Execute(ctx, id)
	if err != nil {
		return nil, domainerror.Map(err)
	}
	result := &pb.ListPositionsResponse{Positions: make([]*pb.Position, 0, len(values))}
	for _, v := range values {
		result.Positions = append(result.Positions, convert.Position(v))
	}
	return result, nil
}
