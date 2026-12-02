SHELL := /bin/sh

include .env.example
-include .env
export

.PHONY: generate build run migrate migrate-down migrate-status test test-integration lint fmt tools-check

generate:
	go tool oapi-codegen -generate types,chi-server,spec -include-operation-ids createTrip,getTrip,finishTrip,health,ready,createTripPosition,listTripPositions -package api -o internal/generated/api.gen.go contracts/openapi/trip-service.openapi.yaml
	go tool oapi-codegen -generate types -package pushapi -o internal/generated/push/api.gen.go contracts/openapi/push-service.openapi.yaml
	go generate ./internal/usecase/... ./internal/http/... ./internal/worker/...

build:
	go build -o bin/trip-service ./cmd/service

run: build
	./bin/trip-service

migrate:
	go tool goose -dir migrations postgres "$(DATABASE_URL)" up

migrate-down:
	go tool goose -dir migrations postgres "$(DATABASE_URL)" down

migrate-status:
	go tool goose -dir migrations postgres "$(DATABASE_URL)" status

test:
	go test -race -count=2 -coverprofile=coverage.out ./...
	awk 'NR == 1 || /\/internal\/(domain|usecase)\//' coverage.out > coverage-business.out
	go tool cover -func=coverage-business.out

lint:
	golangci-lint run
	golangci-lint fmt --diff

TEST_DATABASE_URL ?= $(DATABASE_URL)

test-integration:
	@test -n "$(TEST_DATABASE_URL)" || (echo "TEST_DATABASE_URL is required"; exit 1)
	go test -race -tags=integration -count=2 ./internal/repository/... ./internal/container/...

fmt:
	golangci-lint fmt

tools-check:
	go version
	go tool oapi-codegen --version
	go tool mockgen -version
	go tool goose -version
	golangci-lint version

.PHONY: explain-stale
explain-stale:
	@test -n "$(TEST_DATABASE_URL)" || (echo "TEST_DATABASE_URL is required"; exit 1)
	go test -tags=integration -run '^TestExplainStale$$' -count=1 -v ./internal/repository/trip
