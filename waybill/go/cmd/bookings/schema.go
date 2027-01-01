package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// schema runs on every new connection, so each statement must be safe to repeat. The settlement job
// reads bookings.shipments; python/settlement.py changes with its columns.
const schema = `
CREATE SCHEMA IF NOT EXISTS bookings;
CREATE TABLE IF NOT EXISTS bookings.quotes (
	id           uuid PRIMARY KEY DEFAULT uuidv7(),
	pickup       text NOT NULL,
	dropoff      text NOT NULL,
	weight_grams integer NOT NULL,
	service      text NOT NULL,
	distance_km  double precision NOT NULL,
	price_cents  integer NOT NULL,
	expires_at   timestamptz NOT NULL
);
CREATE TABLE IF NOT EXISTS bookings.shipments (
	id              text PRIMARY KEY,
	idempotency_key text NOT NULL UNIQUE,
	quote_id        uuid NOT NULL UNIQUE,
	status          text NOT NULL,
	service         text NOT NULL,
	sender          text NOT NULL,
	recipient       text NOT NULL,
	recipient_email text NOT NULL,
	pickup          text NOT NULL,
	dropoff         text NOT NULL,
	weight_grams    integer NOT NULL,
	distance_km     double precision NOT NULL,
	price_cents     integer NOT NULL,
	courier_id      text,
	courier_name    text,
	booked_at       timestamptz NOT NULL DEFAULT now(),
	updated_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS shipments_by_status ON bookings.shipments (status, booked_at);
CREATE TABLE IF NOT EXISTS bookings.events (
	id           uuid PRIMARY KEY DEFAULT uuidv7(),
	shipment_id  text NOT NULL REFERENCES bookings.shipments ON DELETE CASCADE,
	status       text NOT NULL,
	at           timestamptz NOT NULL DEFAULT clock_timestamp(),
	payload      jsonb NOT NULL,
	traceparent  text NOT NULL,
	published_at timestamptz
);
CREATE INDEX IF NOT EXISTS events_by_shipment ON bookings.events (shipment_id, id);
CREATE INDEX IF NOT EXISTS events_unpublished ON bookings.events (id) WHERE published_at IS NULL;
`

// removeOld keeps two days of shipments. The container's disk is small and nothing else empties it.
func removeOld(ctx context.Context, db *pgxpool.Pool) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Hour):
		}
		for _, statement := range []string{
			"DELETE FROM bookings.shipments WHERE booked_at < now() - interval '2 days'",
			"DELETE FROM bookings.quotes WHERE expires_at < now() - interval '1 hour'",
		} {
			if _, err := db.Exec(ctx, statement); err != nil && ctx.Err() == nil {
				slog.WarnContext(ctx, "remove old rows, trying again in an hour", "error", err)
			}
		}
	}
}
