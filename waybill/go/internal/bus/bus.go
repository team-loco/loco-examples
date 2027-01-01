// Package bus publishes and consumes shipment events on NATS JetStream.
package bus

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/team-loco/loco-examples/waybill/go/internal/service"
	"github.com/team-loco/loco-examples/waybill/go/internal/waybill"
)

// stream keeps an hour of events in the server's memory.
var stream = jetstream.StreamConfig{
	Name:     "SHIPMENTS",
	Subjects: []string{"shipments.*"},
	Storage:  jetstream.MemoryStorage,
	MaxAge:   time.Hour,
	MaxBytes: 16 << 20,
}

type Bus struct {
	conn *nats.Conn
	js   jetstream.JetStream
	host string
}

// Connect returns at once and keeps trying to reach the server for as long as the process runs.
func Connect(address, token string) (*Bus, error) {
	server, err := url.Parse(address)
	if err != nil {
		return nil, fmt.Errorf("parse NATS_URL: %w", err)
	}
	conn, err := nats.Connect(address, nats.Token(token), nats.RetryOnFailedConnect(true), nats.MaxReconnects(-1))
	if err != nil {
		return nil, fmt.Errorf("connect to NATS: %w", err)
	}
	js, err := jetstream.New(conn)
	if err != nil {
		return nil, fmt.Errorf("open JetStream: %w", err)
	}
	return &Bus{conn: conn, js: js, host: server.Hostname()}, nil
}

func (b *Bus) Close() { b.conn.Close() }

// Publish stores the event in the stream under its status. The server drops a second event with the
// same ID. The message carries the trace in ctx to whoever consumes it.
func (b *Bus) Publish(ctx context.Context, event waybill.Event) error {
	payload, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	message := nats.NewMsg("shipments." + string(event.Shipment.Status))
	message.Data = payload
	message.Header.Set(jetstream.MsgIDHeader, event.ID)
	return service.ClientSpan(ctx, "publish "+message.Subject, b.host, trace.SpanKindProducer,
		func(ctx context.Context) error {
			otel.GetTextMapPropagator().Inject(ctx, propagation.HeaderCarrier(message.Header))
			// A server that restarted has lost the stream.
			if _, err := b.js.CreateOrUpdateStream(ctx, stream); err != nil {
				return fmt.Errorf("create stream: %w", err)
			}
			_, err := b.js.PublishMsg(ctx, message)
			return err
		})
}

// Consume hands each event of a status to handle until ctx ends. An event that handle fails is
// delivered again after a pause, five times at most.
func (b *Bus) Consume(
	ctx context.Context, name string, status waybill.Status, handle func(context.Context, waybill.Event) error,
) {
	config := jetstream.ConsumerConfig{
		Durable:       name,
		FilterSubject: "shipments." + string(status),
		AckWait:       30 * time.Second,
		MaxDeliver:    5,
	}
	for ctx.Err() == nil {
		if err := b.consumeBatch(ctx, config, handle); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "read events, trying again", "consumer", name, "error", err)
			sleep(ctx, 2*time.Second)
		}
	}
}

// consumeBatch declares the stream and the consumer each time, because a server that restarted has
// lost both.
func (b *Bus) consumeBatch(
	ctx context.Context, config jetstream.ConsumerConfig, handle func(context.Context, waybill.Event) error,
) error {
	if _, err := b.js.CreateOrUpdateStream(ctx, stream); err != nil {
		return fmt.Errorf("create stream: %w", err)
	}
	consumer, err := b.js.CreateOrUpdateConsumer(ctx, stream.Name, config)
	if err != nil {
		return fmt.Errorf("create consumer: %w", err)
	}
	batch, err := consumer.Fetch(10, jetstream.FetchMaxWait(10*time.Second))
	if err != nil {
		return fmt.Errorf("fetch: %w", err)
	}
	for message := range batch.Messages() {
		if err := process(ctx, message, handle); err != nil {
			return err
		}
	}
	return batch.Error()
}

func process(
	ctx context.Context, message jetstream.Msg, handle func(context.Context, waybill.Event) error,
) error {
	var event waybill.Event
	if err := json.Unmarshal(message.Data(), &event); err != nil {
		slog.ErrorContext(ctx, "drop an event that is not JSON", "subject", message.Subject(), "error", err)
		return message.Term()
	}
	ctx = otel.GetTextMapPropagator().Extract(ctx, propagation.HeaderCarrier(message.Headers()))
	ctx, span := otel.Tracer("waybill").Start(ctx, "process "+message.Subject(),
		trace.WithSpanKind(trace.SpanKindConsumer))
	defer span.End()
	if err := handle(ctx, event); err != nil {
		span.SetStatus(codes.Error, err.Error())
		slog.WarnContext(ctx, "event failed", "subject", message.Subject(), "shipment", event.Shipment.ID, "error", err)
		return message.NakWithDelay(5 * time.Second)
	}
	return message.Ack()
}

func sleep(ctx context.Context, duration time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(duration):
	}
}
