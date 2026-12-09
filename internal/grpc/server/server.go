package server

import (
	"context"

	pb "github.com/reybug/TripGo/internal/generated/trip/v1"
	"github.com/reybug/TripGo/internal/grpc/trip/addposition"
	"github.com/reybug/TripGo/internal/grpc/trip/create"
	"github.com/reybug/TripGo/internal/grpc/trip/finish"
	"github.com/reybug/TripGo/internal/grpc/trip/get"
	"github.com/reybug/TripGo/internal/grpc/trip/listpositions"
)

type API struct {
	pb.UnimplementedTripServiceServer
	Create *create.Handler
	Get    *get.Handler
	Finish *finish.Handler
	Add    *addposition.Handler
	List   *listpositions.Handler
}

func New(c *create.Handler, g *get.Handler, f *finish.Handler, a *addposition.Handler, l *listpositions.Handler) *API {
	return &API{Create: c, Get: g, Finish: f, Add: a, List: l}
}

func (a *API) CreateTrip(ctx context.Context, r *pb.CreateTripRequest) (*pb.Trip, error) {
	return a.Create.CreateTrip(ctx, r)
}

func (a *API) GetTrip(ctx context.Context, r *pb.GetTripRequest) (*pb.Trip, error) {
	return a.Get.GetTrip(ctx, r)
}

func (a *API) FinishTrip(ctx context.Context, r *pb.FinishTripRequest) (*pb.Trip, error) {
	return a.Finish.FinishTrip(ctx, r)
}

func (a *API) AddPosition(ctx context.Context, r *pb.AddPositionRequest) (*pb.Position, error) {
	return a.Add.AddPosition(ctx, r)
}

func (a *API) ListPositions(ctx context.Context, r *pb.ListPositionsRequest) (*pb.ListPositionsResponse, error) {
	return a.List.ListPositions(ctx, r)
}
