package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"

	"github.com/team-loco/loco-examples/waybill/go/internal/bus"
	"github.com/team-loco/loco-examples/waybill/go/internal/waybill"
)

const outboxPoll = 5 * time.Second

// outbox publishes events that were saved in the same transaction as the change they report. An event
// is neither lost when NATS is down nor sent for a change that was rolled back.
type outbox struct {
	db   *pgxpool.Pool
	bus  *bus.Bus
	wake chan struct{}
}

// add saves the event and the trace it belongs to, which the publish later continues.
func (o *outbox) add(ctx context.Context, tx pgx.Tx, shipment waybill.Shipment) error {
	payload, err := json.Marshal(shipment)
	if err != nil {
		return fmt.Errorf("encode shipment: %w", err)
	}
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)
	_, err = tx.Exec(ctx, `INSERT INTO bookings.events (shipment_id, status, payload, traceparent)
		VALUES ($1, $2, $3, $4)`, shipment.ID, shipment.Status, payload, carrier["traceparent"])
	if err != nil {
		return fmt.Errorf("save event: %w", err)
	}
	return nil
}

// notify makes run look for events without waiting for its next poll.
func (o *outbox) notify() {
	select {
	case o.wake <- struct{}{}:
	default:
	}
}

func (o *outbox) run(ctx context.Context) {
	for {
		more, err := o.publishNext(ctx)
		if err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "publish events, trying again", "error", err)
		}
		if more && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-o.wake:
		case <-time.After(outboxPoll):
		}
	}
}

// publishNext publishes the oldest waiting event and reports whether there was one. The row lock keeps
// two replicas from taking the same event.
func (o *outbox) publishNext(ctx context.Context) (found bool, err error) {
	err = pgx.BeginFunc(ctx, o.db, func(tx pgx.Tx) error {
		var event waybill.Event
		var payload []byte
		var traceparent string
		err := tx.QueryRow(ctx, `SELECT id, at, payload, traceparent FROM bookings.events
			WHERE published_at IS NULL ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED`).
			Scan(&event.ID, &event.At, &payload, &traceparent)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("find event: %w", err)
		}
		found = true
		if err = json.Unmarshal(payload, &event.Shipment); err != nil {
			return fmt.Errorf("decode event %s: %w", event.ID, err)
		}
		traced := otel.GetTextMapPropagator().Extract(ctx, propagation.MapCarrier{"traceparent": traceparent})
		if err = o.bus.Publish(traced, event); err != nil {
			return fmt.Errorf("publish event %s: %w", event.ID, err)
		}
		if _, err = tx.Exec(ctx, `UPDATE bookings.events SET published_at = now() WHERE id = $1`, event.ID); err != nil {
			return fmt.Errorf("mark event %s published: %w", event.ID, err)
		}
		return nil
	})
	return found, err
}
