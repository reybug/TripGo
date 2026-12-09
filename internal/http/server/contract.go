package server

import "context"

type readiness interface{ Ping(context.Context) error }

//go:generate go tool mockgen -source=contract.go -destination=mocks_test.go -package=server_test
