package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/team-loco/loco-examples/waybill/go/internal/rest"
	"github.com/team-loco/loco-examples/waybill/go/internal/waybill"
)

// schema also seeds the roster, so a database that comes back empty has its couriers again. A courier
// with no shipment is free.
const schema = `
CREATE SCHEMA IF NOT EXISTS fleet;
CREATE TABLE IF NOT EXISTS fleet.couriers (
	id             text PRIMARY KEY,
	name           text NOT NULL,
	vehicle        text NOT NULL,
	capacity_grams integer NOT NULL,
	home_x         double precision NOT NULL,
	home_y         double precision NOT NULL,
	shipment_id    text UNIQUE
);
INSERT INTO fleet.couriers (id, name, vehicle, capacity_grams, home_x, home_y) VALUES
	('amara', 'Amara', 'bike', 6000, 1.4, 2.1),
	('bruno', 'Bruno', 'bike', 6000, 4.8, 4.9),
	('chidi', 'Chidi', 'bike', 6000, 4.6, 8.7),
	('dagny', 'Dagny', 'van', 25000, 5.9, 0.9),
	('elif', 'Elif', 'van', 25000, 9.2, 5.1),
	('farid', 'Farid', 'van', 25000, 6.9, 7.8)
ON CONFLICT DO NOTHING;
`

type couriers struct {
	db          *pgxpool.Pool
	positions   *positions
	dispatchURL string
}

type courier struct {
	waybill.Courier
	Vehicle    string  `json:"vehicle"`
	ShipmentID *string `json:"shipmentId"`
	point
}

// list shows a courier who has not reported a position at home.
func (c *couriers) list(r *http.Request) (any, error) {
	rows, err := c.db.Query(r.Context(),
		`SELECT id, name, vehicle, shipment_id, home_x, home_y FROM fleet.couriers ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("list couriers: %w", err)
	}
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (courier, error) {
		var one courier
		return one, row.Scan(&one.ID, &one.Name, &one.Vehicle, &one.ShipmentID, &one.X, &one.Y)
	})
	if err != nil {
		return nil, fmt.Errorf("read couriers: %w", err)
	}
	reported, err := c.positions.all(r.Context())
	if err != nil {
		slog.WarnContext(r.Context(), "positions unavailable, showing couriers at home", "error", err)
	}
	for i := range found {
		if at, ok := reported[found[i].ID]; ok {
			found[i].point = at
		}
	}
	return found, nil
}

type utilisation struct {
	Busy  int `json:"busy"`
	Total int `json:"total"`
}

// utilisation is how pricing learns how busy the couriers are.
func (c *couriers) utilisation(r *http.Request) (any, error) {
	var answer utilisation
	err := c.db.QueryRow(r.Context(), `SELECT count(shipment_id), count(*) FROM fleet.couriers`).
		Scan(&answer.Busy, &answer.Total)
	if err != nil {
		return nil, fmt.Errorf("count couriers: %w", err)
	}
	return answer, nil
}

func (c *couriers) move(r *http.Request) (any, error) {
	at, err := rest.Decode[point](r)
	if err != nil {
		return nil, err
	}
	if !at.inCity() {
		return nil, rest.Errorf(http.StatusBadRequest, "x and y must be between 0 and %d", cityKm)
	}
	id := r.PathValue("id")
	var known bool
	err = c.db.QueryRow(r.Context(), `SELECT EXISTS (SELECT FROM fleet.couriers WHERE id = $1)`, id).Scan(&known)
	if err != nil {
		return nil, fmt.Errorf("find courier: %w", err)
	}
	if !known {
		return nil, rest.Errorf(http.StatusNotFound, "no courier %s", id)
	}
	if err = c.positions.set(r.Context(), id, at); err != nil {
		return nil, fmt.Errorf("save position: %w", err)
	}
	return struct{}{}, nil
}

func (p point) inCity() bool {
	return min(p.X, p.Y) >= 0 && max(p.X, p.Y) <= cityKm
}

// reserve takes the nearest free courier who can carry the weight. Asking again for the same shipment
// returns the same courier.
func (c *couriers) reserve(r *http.Request) (any, error) {
	request, err := rest.Decode[waybill.Reservation](r)
	if err != nil {
		return nil, err
	}
	if request.ShipmentID == "" {
		return nil, rest.Errorf(http.StatusBadRequest, "shipmentId is empty")
	}
	nearest, err := c.positions.nearest(r.Context(), point{X: request.X, Y: request.Y})
	if err != nil {
		slog.WarnContext(r.Context(), "positions unavailable, taking any courier", "error", err)
	}
	var reserved waybill.Courier
	err = pgx.BeginFunc(r.Context(), c.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(r.Context(), `SELECT id, name FROM fleet.couriers WHERE shipment_id = $1`,
			request.ShipmentID).Scan(&reserved.ID, &reserved.Name)
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		return tx.QueryRow(r.Context(), `
			UPDATE fleet.couriers SET shipment_id = $1 WHERE id = (
				SELECT id FROM fleet.couriers WHERE shipment_id IS NULL AND capacity_grams >= $2
				ORDER BY array_position($3::text[], id) NULLS LAST, id LIMIT 1 FOR UPDATE SKIP LOCKED
			) RETURNING id, name`, request.ShipmentID, request.WeightGrams, nearest).Scan(&reserved.ID, &reserved.Name)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, rest.Errorf(http.StatusConflict, "no free courier can carry %d g", request.WeightGrams)
	}
	if err != nil {
		return nil, fmt.Errorf("reserve courier: %w", err)
	}
	return reserved, nil
}

// release frees the courier of a shipment and tells dispatch. Releasing twice is harmless.
func (c *couriers) release(r *http.Request) (any, error) {
	request, err := rest.Decode[struct {
		ShipmentID string `json:"shipmentId"`
	}](r)
	if err != nil {
		return nil, err
	}
	id := r.PathValue("id")
	tag, err := c.db.Exec(r.Context(),
		`UPDATE fleet.couriers SET shipment_id = NULL WHERE id = $1 AND shipment_id = $2`, id, request.ShipmentID)
	if err != nil {
		return nil, fmt.Errorf("release courier: %w", err)
	}
	if tag.RowsAffected() > 0 {
		c.announce(r.Context(), id)
	}
	return struct{}{}, nil
}

// announce offers the courier to the shipments that wait. Dispatch also sweeps, so a failure here only
// delays the next assignment.
func (c *couriers) announce(ctx context.Context, id string) {
	_, err := rest.Call[struct{}](ctx, http.MethodPost, c.dispatchURL+"/openings", waybill.Opening{CourierID: id})
	if err != nil {
		slog.WarnContext(ctx, "dispatch did not take the opening", "courier", id, "error", err)
	}
}
