package kafka

import (
	"context"
	"fmt"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/reybug/TripGo/internal/model"
)

type Producer struct {
	client   *kgo.Client
	timeout  time.Duration
	observer publishObserver
}

func NewProducer(brokers []string, timeout time.Duration, o publishObserver) (*Producer, error) {
	client, err := kgo.NewClient(kgo.SeedBrokers(brokers...), kgo.DialTimeout(timeout), kgo.ProduceRequestTimeout(timeout), kgo.RecordDeliveryTimeout(timeout), kgo.RecordRetries(0), kgo.DisableIdempotentWrite(), kgo.RequiredAcks(kgo.AllISRAcks()))
	if err != nil {
		return nil, fmt.Errorf("producer configuration: %w", err)
	}
	return &Producer{client: client, timeout: timeout, observer: o}, nil
}

func (p *Producer) Publish(ctx context.Context, m model.Message) error {
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	start := time.Now()
	defer func() { p.observer.Publish(ctx, m.Topic, time.Since(start)) }()
	record := &kgo.Record{Topic: m.Topic, Key: m.Key, Value: m.Value}
	for _, h := range m.Headers {
		record.Headers = append(record.Headers, kgo.RecordHeader{Key: h.Key, Value: h.Value})
	}
	if err := p.client.ProduceSync(ctx, record).FirstErr(); err != nil {
		return fmt.Errorf("publish %s: %w", m.Topic, err)
	}
	return nil
}
func (p *Producer) Close() { p.client.Close() }
