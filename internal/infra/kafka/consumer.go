package kafka

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/reybug/TripGo/internal/model"
)

type (
	ConsumerConfig struct {
		Brokers                                 []string
		Topic, Group                            string
		Workers                                 int
		Timeout, ReconnectInterval, LagInterval time.Duration
	}
)

type Consumer struct {
	config     ConsumerConfig
	handler    handler
	observer   lagObserver
	logger     *slog.Logger
	stop       context.CancelFunc
	cancelWork context.CancelFunc
	done       chan struct{}
}

func NewConsumer(c ConsumerConfig, h handler, o lagObserver, l *slog.Logger) *Consumer {
	return &Consumer{config: c, handler: h, observer: o, logger: l, done: make(chan struct{})}
}

func (c *Consumer) Start(ctx context.Context) {
	poll, stop := context.WithCancel(context.WithoutCancel(ctx))
	work, cancel := context.WithCancel(context.WithoutCancel(ctx))
	c.stop = stop
	c.cancelWork = cancel
	go func() { defer close(c.done); defer cancel(); c.run(poll, work) }()
}

func (c *Consumer) Shutdown(ctx context.Context) error {
	if c.stop == nil {
		return nil
	}
	c.stop()
	select {
	case <-c.done:
		return nil
	case <-ctx.Done():
		c.cancelWork()
		return ctx.Err()
	}
}

func (c *Consumer) run(poll, work context.Context) {
	for poll.Err() == nil {
		client, err := kgo.NewClient(kgo.SeedBrokers(c.config.Brokers...), kgo.ConsumerGroup(c.config.Group), kgo.ConsumeTopics(c.config.Topic), kgo.DisableAutoCommit(), kgo.BlockRebalanceOnPoll(), kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()), kgo.DialTimeout(c.config.Timeout))
		if err == nil {
			err = c.session(poll, work, client)
			client.Close()
		}
		if poll.Err() != nil {
			return
		}
		c.logger.ErrorContext(work, "consumer session stopped; reconnecting", "error", err)
		timer := time.NewTimer(c.config.ReconnectInterval)
		select {
		case <-poll.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (c *Consumer) session(poll, work context.Context, client *kgo.Client) error {
	lagCtx, cancelLag := context.WithCancel(poll)
	lagDone := make(chan struct{})
	go func() { defer close(lagDone); c.measureLag(lagCtx, client) }()
	defer func() { cancelLag(); <-lagDone }()
	for poll.Err() == nil {
		fetches := client.PollRecords(poll, c.config.Workers)
		if poll.Err() != nil {
			client.AllowRebalance()
			return nil
		}
		if errs := fetches.Errors(); len(errs) > 0 {
			client.AllowRebalance()
			return fmt.Errorf("poll commands: %w", errs[0].Err)
		}
		failures := make(chan error, c.config.Workers)
		var wg sync.WaitGroup
		fetches.EachPartition(func(part kgo.FetchTopicPartition) {
			if len(part.Records) == 0 {
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				for _, record := range part.Records {
					if err := c.process(work, client, record); err != nil {
						failures <- err
						return
					}
				}
			}()
		})
		wg.Wait()
		close(failures)
		client.AllowRebalance()
		for err := range failures {
			return err
		}
	}
	return nil
}

func (c *Consumer) process(work context.Context, client *kgo.Client, r *kgo.Record) error {
	ctx, cancel := context.WithTimeout(work, c.config.Timeout)
	defer cancel()
	m := model.Message{Topic: r.Topic, Partition: r.Partition, Offset: r.Offset, Key: r.Key, Value: r.Value}
	for _, h := range r.Headers {
		m.Headers = append(m.Headers, model.Header{Key: h.Key, Value: h.Value})
	}
	if err := c.handler.Handle(ctx, m); err != nil {
		return err
	}
	commit, cancelCommit := context.WithTimeout(work, c.config.Timeout)
	defer cancelCommit()
	if err := client.CommitRecords(commit, r); err != nil {
		return fmt.Errorf("commit command offset: %w", err)
	}
	return nil
}

func (c *Consumer) measureLag(ctx context.Context, client *kgo.Client) {
	ticker := time.NewTicker(c.config.LagInterval)
	defer ticker.Stop()
	admin := kadm.NewClient(client)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			call, cancel := context.WithTimeout(ctx, c.config.Timeout)
			groups, err := admin.Lag(call, c.config.Group)
			cancel()
			if err != nil {
				c.logger.WarnContext(ctx, "consumer lag unavailable", "error", err)
				continue
			}
			var total int64
			for _, group := range groups {
				if group.Error() != nil {
					continue
				}
				for _, lag := range group.Lag.Sorted() {
					if lag.Err == nil && lag.Lag > 0 {
						total += lag.Lag
					}
				}
			}
			c.observer.Lag(ctx, total)
		}
	}
}
