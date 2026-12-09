package push

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	api "github.com/reybug/TripGo/internal/generated/push"
	"github.com/reybug/TripGo/internal/model"
)

type HTTPError struct{ Status int }

func (e *HTTPError) Error() string { return fmt.Sprintf("push service returned HTTP %d", e.Status) }

type TransportError struct{ Err error }

func (e *TransportError) Error() string { return fmt.Sprintf("push transport: %v", e.Err) }
func (e *TransportError) Unwrap() error { return e.Err }

type HTTPGateway struct {
	client    *http.Client
	transport *http.Transport
	url       string
}

func NewHTTP(address string, timeout, idle time.Duration, tp trace.TracerProvider) (*HTTPGateway, error) {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, fmt.Errorf("PUSH_HTTP_URL must be an HTTP or HTTPS URL")
	}
	transport := &http.Transport{DialContext: (&net.Dialer{Timeout: timeout}).DialContext, TLSHandshakeTimeout: timeout, ResponseHeaderTimeout: timeout, IdleConnTimeout: idle, MaxIdleConns: 100, MaxIdleConnsPerHost: 100}
	client := &http.Client{Timeout: timeout, Transport: otelhttp.NewTransport(transport, otelhttp.WithTracerProvider(tp), otelhttp.WithMeterProvider(noop.NewMeterProvider()), otelhttp.WithPropagators(propagation.TraceContext{})), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &HTTPGateway{client: client, transport: transport, url: strings.TrimRight(address, "/") + "/api/v1/push"}, nil
}

func (g *HTTPGateway) RequestPosition(ctx context.Context, value model.StaleTrip) (err error) {
	data := map[string]string{"trip_id": value.TripID.String()}
	body, err := json.Marshal(api.PushRequest{RequestId: uuid.NewString(), RecipientId: value.DriverID, Kind: api.REQUESTPOSITION, Data: &data})
	if err != nil {
		return fmt.Errorf("encode push: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, g.url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build push request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := g.client.Do(request)
	if err != nil {
		return &TransportError{Err: err}
	}
	defer func() { err = errors.Join(err, response.Body.Close()) }()
	if _, err = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10)); err != nil {
		return &TransportError{Err: err}
	}
	if response.StatusCode != http.StatusAccepted {
		return &HTTPError{Status: response.StatusCode}
	}
	return nil
}
func (g *HTTPGateway) Close() { g.transport.CloseIdleConnections() }
