package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/reybug/TripGo/internal/config"
	"github.com/reybug/TripGo/internal/container"
	"github.com/reybug/TripGo/internal/infra/telemetry"
)

func main() {
	if err := run(); err != nil {
		telemetry.NewLogger(os.Stdout, slog.LevelError, "trip-service").Error("service stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	c, err := config.Load()
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	app, err := container.New(ctx, c)
	if err != nil {
		return err
	}
	failed := make(chan error, 1)
	go func() { failed <- app.Run(ctx) }()
	select {
	case err = <-failed:
	case <-ctx.Done():
	}
	stop()
	cleanup, cancel := context.WithTimeout(context.Background(), c.ShutdownTimeout)
	defer cancel()
	shutdownDone := make(chan error, 1)
	go func() { shutdownDone <- app.Shutdown(cleanup) }()
	select {
	case shutdownErr := <-shutdownDone:
		if shutdownErr != nil {
			return shutdownErr
		}
	case <-cleanup.Done():
		return fmt.Errorf("shutdown deadline: %w", cleanup.Err())
	}
	return err
}
