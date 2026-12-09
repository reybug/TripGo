package config

import (
	"fmt"
	"log/slog"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	PushTransport, GRPCAddr, PushGRPCAddr, EventsTopic, CommandsTopic, DLQTopic, ConsumerGroup string
	Brokers                                                                                    []string
	BrokerTimeout, ConsumerReconnectInterval, ConsumerLagInterval                              time.Duration
	ConsumerWorkers                                                                            int
	PositionCheckInterval, PositionStaleAfter, PushRequestTimeout                              time.Duration
	PositionWorkers, PositionQueueSize                                                         int
	PushHTTPURL                                                                                string
	ServiceName, ServiceVersion, OTLPProtocol, Sampler                                         string
	SamplingRatio                                                                              float64
	HTTPAddr, DatabaseURL                                                                      string
	LogLevel                                                                                   slog.Level
	ShutdownTimeout, ReadTimeout, ReadHeaderTimeout, WriteTimeout, IdleTimeout                 time.Duration
	ConnectTimeout, QueryTimeout, MaxConnLifetime                                              time.Duration
	MaxConns, MinConns                                                                         int32
}

func Load() (Config, error) {
	var c Config
	var err error
	if c.HTTPAddr, err = required("HTTP_ADDR"); err != nil {
		return c, err
	}
	if _, _, err = net.SplitHostPort(c.HTTPAddr); err != nil {
		return c, fmt.Errorf("HTTP_ADDR: %w", err)
	}
	if c.DatabaseURL, err = required("DATABASE_URL"); err != nil {
		return c, err
	}
	level, err := required("LOG_LEVEL")
	if err != nil {
		return c, err
	}
	if err = c.LogLevel.UnmarshalText([]byte(level)); err != nil {
		return c, fmt.Errorf("LOG_LEVEL: %w", err)
	}
	durations := map[string]*time.Duration{
		"SHUTDOWN_TIMEOUT":           &c.ShutdownTimeout,
		"HTTP_READ_TIMEOUT":          &c.ReadTimeout,
		"HTTP_READ_HEADER_TIMEOUT":   &c.ReadHeaderTimeout,
		"HTTP_WRITE_TIMEOUT":         &c.WriteTimeout,
		"HTTP_IDLE_TIMEOUT":          &c.IdleTimeout,
		"DATABASE_CONNECT_TIMEOUT":   &c.ConnectTimeout,
		"DATABASE_QUERY_TIMEOUT":     &c.QueryTimeout,
		"DATABASE_MAX_CONN_LIFETIME": &c.MaxConnLifetime,
	}
	for name, dest := range durations {
		value, e := required(name)
		if e != nil {
			return c, e
		}
		*dest, e = time.ParseDuration(value)
		if e != nil || *dest <= 0 {
			return c, fmt.Errorf("%s must be a positive duration", name)
		}
	}
	for name, dest := range map[string]*int32{"DATABASE_MAX_CONNS": &c.MaxConns, "DATABASE_MIN_CONNS": &c.MinConns} {
		value, e := required(name)
		if e != nil {
			return c, e
		}
		n, e := strconv.ParseInt(value, 10, 32)
		if e != nil || n < 0 {
			return c, fmt.Errorf("%s must be a non-negative int32", name)
		}
		*dest = int32(n)
	}
	if c.MaxConns == 0 || c.MinConns > c.MaxConns {
		return c, fmt.Errorf("pool requires 0 <= DATABASE_MIN_CONNS <= DATABASE_MAX_CONNS and max > 0")
	}

	if err = loadTelemetry(&c); err != nil {
		return c, err
	}
	if err = loadPositions(&c); err != nil {
		return c, err
	}
	if err = loadEvents(&c); err != nil {
		return c, err
	}
	return c, nil
}

func required(name string) (string, error) {
	v := os.Getenv(name)
	if v == "" {
		return "", fmt.Errorf("%s is required", name)
	}
	return v, nil
}

func loadTelemetry(c *Config) error {
	var err error
	if c.ServiceName, err = required("OTEL_SERVICE_NAME"); err != nil {
		return err
	}
	if c.ServiceVersion, err = required("SERVICE_VERSION"); err != nil {
		return err
	}
	if _, err = required("OTEL_EXPORTER_OTLP_ENDPOINT"); err != nil {
		return err
	}
	if c.OTLPProtocol, err = required("OTEL_EXPORTER_OTLP_PROTOCOL"); err != nil {
		return err
	}
	if c.OTLPProtocol != "grpc" && c.OTLPProtocol != "http/protobuf" {
		return fmt.Errorf("unsupported OTEL_EXPORTER_OTLP_PROTOCOL")
	}
	if c.Sampler, err = required("OTEL_TRACES_SAMPLER"); err != nil {
		return err
	}
	switch c.Sampler {
	case "always_on", "always_off", "parentbased_always_on", "parentbased_always_off", "traceidratio", "parentbased_traceidratio":
	default:
		return fmt.Errorf("unsupported OTEL_TRACES_SAMPLER")
	}
	if c.Sampler == "traceidratio" || c.Sampler == "parentbased_traceidratio" {
		value, e := required("OTEL_TRACES_SAMPLER_ARG")
		if e != nil {
			return e
		}
		c.SamplingRatio, e = strconv.ParseFloat(value, 64)
		if e != nil || !(c.SamplingRatio >= 0 && c.SamplingRatio <= 1) {
			return fmt.Errorf("OTEL_TRACES_SAMPLER_ARG must be between zero and one")
		}
	}

	return nil
}

func loadPositions(c *Config) error {
	for name, dest := range map[string]*time.Duration{"POSITION_CHECK_INTERVAL": &c.PositionCheckInterval, "POSITION_STALE_AFTER": &c.PositionStaleAfter, "PUSH_REQUEST_TIMEOUT": &c.PushRequestTimeout} {
		value, err := required(name)
		if err != nil {
			return err
		}
		*dest, err = time.ParseDuration(value)
		if err != nil || *dest <= 0 {
			return fmt.Errorf("%s must be a positive duration", name)
		}
	}
	for name, dest := range map[string]*int{"POSITION_WORKERS": &c.PositionWorkers, "POSITION_QUEUE_SIZE": &c.PositionQueueSize} {
		value, err := required(name)
		if err != nil {
			return err
		}
		*dest, err = strconv.Atoi(value)
		if err != nil || *dest <= 0 {
			return fmt.Errorf("%s must be a positive integer", name)
		}
	}
	var err error
	c.PushHTTPURL, err = required("PUSH_HTTP_URL")
	return err
}

func loadEvents(c *Config) error {
	var err error
	c.PushTransport, err = required("PUSH_TRANSPORT")
	if err != nil {
		return err
	}
	if c.PushTransport != "grpc" && c.PushTransport != "http" {
		return fmt.Errorf("PUSH_TRANSPORT must be grpc or http")
	}
	for name, dest := range map[string]*string{"GRPC_ADDR": &c.GRPCAddr, "PUSH_GRPC_ADDR": &c.PushGRPCAddr, "TRIP_EVENTS_TOPIC": &c.EventsTopic, "TRIP_COMMANDS_TOPIC": &c.CommandsTopic, "TRIP_COMMANDS_DLQ_TOPIC": &c.DLQTopic, "CONSUMER_GROUP": &c.ConsumerGroup} {
		value, err := required(name)
		if err != nil {
			return err
		}
		*dest = value
	}
	for _, address := range []string{c.GRPCAddr, c.PushGRPCAddr} {
		if _, _, err := net.SplitHostPort(address); err != nil {
			return fmt.Errorf("invalid gRPC address: %w", err)
		}
	}
	brokers, err := required("BROKER_BROKERS")
	if err != nil {
		return err
	}
	for _, broker := range strings.Split(brokers, ",") {
		broker = strings.TrimSpace(broker)
		if _, _, err = net.SplitHostPort(broker); err != nil {
			return fmt.Errorf("BROKER_BROKERS: %w", err)
		}
		c.Brokers = append(c.Brokers, broker)
	}
	for name, dest := range map[string]*time.Duration{"BROKER_REQUEST_TIMEOUT": &c.BrokerTimeout, "CONSUMER_RECONNECT_INTERVAL": &c.ConsumerReconnectInterval, "CONSUMER_LAG_INTERVAL": &c.ConsumerLagInterval} {
		raw, e := required(name)
		if e != nil {
			return e
		}
		*dest, e = time.ParseDuration(raw)
		if e != nil || *dest <= 0 {
			return fmt.Errorf("%s must be a positive duration", name)
		}
	}
	if c.BrokerTimeout < time.Second {
		return fmt.Errorf("BROKER_REQUEST_TIMEOUT must be at least 1s")
	}
	raw, err := required("CONSUMER_WORKERS")
	if err != nil {
		return err
	}
	c.ConsumerWorkers, err = strconv.Atoi(raw)
	if err != nil || c.ConsumerWorkers < 1 || c.ConsumerWorkers > 64 {
		return fmt.Errorf("CONSUMER_WORKERS must be between 1 and 64")
	}
	return nil
}
