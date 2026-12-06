package kafka

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/appraisal-crm/request-service/internal/domain"
	"github.com/appraisal-crm/request-service/internal/service"
	"github.com/google/uuid"
	"github.com/segmentio/kafka-go"
)

const (
	EventTypeInspectCompleted = "inspect.completed"
	EventTypeReportReady      = "report.ready"
)

// Deduplicator marks event ids so a redelivered message is processed once.
type Deduplicator interface {
	Seen(ctx context.Context, eventID string) (bool, error)
	Mark(ctx context.Context, eventID string) error
}

// RequestStatusChanger changes status of requests on domain events.
type RequestStatusChanger interface {
	ChangeStatus(ctx context.Context, id uuid.UUID, newStatus domain.Status) (*domain.Request, error)
}

// inboundEnvelope is the standard event envelope.
type inboundEnvelope struct {
	EventID   uuid.UUID       `json:"event_id"`
	EventType string          `json:"event_type"`
	RequestID uuid.UUID       `json:"request_id"`
	Data      json.RawMessage `json:"data"`
}

// Consumer reads Kafka events and advances request state machine.
type Consumer struct {
	degraded atomic.Bool
	reader   *kafka.Reader
	dedup    Deduplicator
	svc      RequestStatusChanger
}

func NewConsumer(brokers []string, groupID, topic string, dedup Deduplicator, svc RequestStatusChanger) *Consumer {
	return &Consumer{
		reader: kafka.NewReader(kafka.ReaderConfig{
			Brokers: brokers,
			GroupID: groupID,
			Topic:   topic,
		}),
		dedup: dedup,
		svc:   svc,
	}
}

// Run retries transient fetch, processing and commit errors in place. In
// particular, it does not fetch another message while a delivery is pending.
func (c *Consumer) Run(ctx context.Context) error {
	for ctx.Err() == nil {
		var m kafka.Message
		if !c.retry(ctx, "fetch", func() error {
			var err error
			m, err = c.reader.FetchMessage(ctx)
			return err
		}) {
			break
		}
		if !c.retry(ctx, "process", func() error { return c.process(ctx, m) }) {
			break
		}
		if !c.retry(ctx, "commit", func() error { return c.reader.CommitMessages(ctx, m) }) {
			break
		}
		c.degraded.Store(false)
	}
	return nil
}

func (c *Consumer) retry(ctx context.Context, operation string, fn func() error) bool {
	delay := time.Second
	for ctx.Err() == nil {
		if err := fn(); err == nil {
			return true
		} else if ctx.Err() == nil {
			c.degraded.Store(true)
			slog.WarnContext(ctx, "retrying Kafka operation", "operation", operation, "error", err, "delay", delay)
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return false
		case <-timer.C:
		}
		delay = min(2*delay, 30*time.Second)
	}
	return false
}

func (c *Consumer) process(ctx context.Context, m kafka.Message) error {
	var env inboundEnvelope
	if err := json.Unmarshal(m.Value, &env); err != nil {
		slog.WarnContext(ctx, "skipping malformed event", "error", err, "topic", m.Topic, "offset", m.Offset)
		return nil
	}
	if env.EventID == uuid.Nil {
		slog.WarnContext(ctx, "skipping event without event_id", "topic", m.Topic, "offset", m.Offset)
		return nil
	}
	if env.RequestID == uuid.Nil {
		slog.WarnContext(ctx, "skipping event without request_id", "topic", m.Topic, "offset", m.Offset)
		return nil
	}

	var targetStatus domain.Status
	switch env.EventType {
	case EventTypeInspectCompleted:
		targetStatus = domain.StatusInspectionCompleted
	case EventTypeReportReady:
		targetStatus = domain.StatusReportSent
	default:
		// Ignore irrelevant event types on this topic
		return nil
	}

	dup, err := c.dedup.Seen(ctx, env.EventID.String())
	if err != nil {
		return fmt.Errorf("dedup check: %w", err)
	}
	if dup {
		slog.InfoContext(ctx, "duplicate event, skipping", "event_id", env.EventID, "event_type", env.EventType)
		return nil
	}

	_, err = c.svc.ChangeStatus(ctx, env.RequestID, targetStatus)
	if err != nil {
		// If status transition is invalid (e.g. already advanced or irrelevant), or request not found, log and do not retry
		if errors.Is(err, service.ErrInvalidStatusTransition) || errors.Is(err, service.ErrNotFound) {
			slog.WarnContext(ctx, "cannot apply event status transition", "error", err, "event_id", env.EventID, "request_id", env.RequestID, "target_status", targetStatus)
			return nil
		}
		return fmt.Errorf("change status: %w", err)
	}

	if err := c.dedup.Mark(ctx, env.EventID.String()); err != nil {
		return fmt.Errorf("mark event processed: %w", err)
	}

	slog.InfoContext(ctx, "processed Kafka event and updated request status", "event_type", env.EventType, "request_id", env.RequestID, "new_status", targetStatus)
	return nil
}

// Degraded reports whether the last delivery is being retried.
func (c *Consumer) Degraded() bool {
	return c.degraded.Load()
}

func (c *Consumer) Close() error {
	return c.reader.Close()
}
