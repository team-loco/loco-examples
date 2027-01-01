package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/team-loco/loco-examples/waybill/go/internal/rest"
	"github.com/team-loco/loco-examples/waybill/go/internal/waybill"
)

// transitions are the status changes a shipment can make, by the action in the URL.
var transitions = map[string]struct{ from, to waybill.Status }{
	"assign":  {waybill.Booked, waybill.Assigned},
	"pickup":  {waybill.Assigned, waybill.PickedUp},
	"deliver": {waybill.PickedUp, waybill.Delivered},
	"cancel":  {waybill.Booked, waybill.Cancelled},
}

const columns = `id, status, service, sender, recipient, recipient_email, pickup, dropoff,
	weight_grams, distance_km, price_cents, courier_id, courier_name, booked_at`

const (
	listLimit = 50
	// maxWaiting caps the booked shipments. Bookings made at the same moment can pass it by a few, so it
	// stays below listLimit: dispatch then sees every shipment that waits.
	maxWaiting = 40
)

type shipments struct {
	db           *pgxpool.Pool
	outbox       *outbox
	documentsURL string
}

type bookRequest struct {
	QuoteID        string `json:"quoteId"`
	Sender         string `json:"sender"`
	Recipient      string `json:"recipient"`
	RecipientEmail string `json:"recipientEmail"`
}

func (b bookRequest) validate() error {
	for _, field := range []struct{ name, value string }{
		{"sender", b.Sender}, {"recipient", b.Recipient}, {"recipientEmail", b.RecipientEmail},
	} {
		if strings.TrimSpace(field.value) == "" || utf8.RuneCountInString(field.value) > 80 {
			return rest.Errorf(http.StatusBadRequest, "%s must have 1 to 80 characters", field.name)
		}
	}
	if uuid.Validate(b.QuoteID) != nil {
		return rest.Errorf(http.StatusBadRequest, "quoteId is not a quote")
	}
	return nil
}

// book turns a quote into a shipment. A client that repeats a request with the same Idempotency-Key,
// for example after a timeout, gets the shipment of the first one.
func (s *shipments) book(r *http.Request) (any, error) {
	key := r.Header.Get("Idempotency-Key")
	if key == "" || len(key) > 100 {
		return nil, rest.Errorf(http.StatusBadRequest, "send an Idempotency-Key header of 1 to 100 characters")
	}
	request, err := rest.Decode[bookRequest](r)
	if err != nil {
		return nil, err
	}
	if err = request.validate(); err != nil {
		return nil, err
	}
	var shipment waybill.Shipment
	err = pgx.BeginFunc(r.Context(), s.db, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `
			INSERT INTO bookings.shipments (id, idempotency_key, quote_id, status, service, sender, recipient,
				recipient_email, pickup, dropoff, weight_grams, distance_km, price_cents)
			SELECT $1, $2, id, 'booked', service, $4, $5, $6, pickup, dropoff, weight_grams, distance_km, price_cents
			FROM bookings.quotes WHERE id = $3 AND expires_at > now()
				AND (SELECT count(*) FROM bookings.shipments WHERE status = 'booked') < $7
			ON CONFLICT DO NOTHING
			RETURNING `+columns,
			"WB-"+rand.Text()[:10], key, request.QuoteID, request.Sender, request.Recipient, request.RecipientEmail,
			maxWaiting)
		if err != nil {
			return err
		}
		if shipment, err = one(rows); err != nil {
			return err
		}
		return s.outbox.add(r.Context(), tx, shipment)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return s.repeated(r.Context(), key, request.QuoteID)
	}
	if err != nil {
		return nil, fmt.Errorf("book shipment: %w", err)
	}
	s.outbox.notify()
	slog.InfoContext(r.Context(), "shipment booked", "shipment", shipment.ID, "priceCents", shipment.PriceCents)
	return shipment, nil
}

// repeated answers a booking that inserted nothing: a repeated request, too many waiting shipments, or a
// quote that cannot be used.
func (s *shipments) repeated(ctx context.Context, key, quoteID string) (any, error) {
	rows, err := s.db.Query(ctx, `SELECT `+columns+`
		FROM bookings.shipments WHERE idempotency_key = $1 AND quote_id = $2`, key, quoteID)
	if err != nil {
		return nil, fmt.Errorf("find repeated booking: %w", err)
	}
	shipment, err := one(rows)
	if errors.Is(err, pgx.ErrNoRows) {
		var waiting int
		err = s.db.QueryRow(ctx, `SELECT count(*) FROM bookings.shipments WHERE status = 'booked'`).Scan(&waiting)
		if err != nil {
			return nil, fmt.Errorf("count waiting shipments: %w", err)
		}
		if waiting >= maxWaiting {
			return nil, rest.Errorf(http.StatusTooManyRequests,
				"%d parcels are waiting for a courier, book again in a few minutes", waiting)
		}
		return nil, rest.Errorf(http.StatusConflict, "the quote has expired or is already booked, get a new one")
	}
	if err != nil {
		return nil, fmt.Errorf("read repeated booking: %w", err)
	}
	return shipment, nil
}

// move makes one status change. Repeating a change that already happened answers with the shipment.
func (s *shipments) move(action string) func(r *http.Request) (any, error) {
	change := transitions[action]
	return func(r *http.Request) (any, error) {
		var courier waybill.Courier
		if change.to == waybill.Assigned {
			var err error
			if courier, err = rest.Decode[waybill.Courier](r); err != nil {
				return nil, err
			}
			if courier.ID == "" || courier.Name == "" {
				return nil, rest.Errorf(http.StatusBadRequest, "a courier needs an id and a name")
			}
		}
		ctx, id := r.Context(), r.PathValue("id")
		var shipment waybill.Shipment
		err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `
				UPDATE bookings.shipments SET status = $3, updated_at = now(),
					courier_id = coalesce(nullif($4, ''), courier_id),
					courier_name = coalesce(nullif($5, ''), courier_name)
				WHERE id = $1 AND status = $2 RETURNING `+columns,
				id, change.from, change.to, courier.ID, courier.Name)
			if err != nil {
				return err
			}
			if shipment, err = one(rows); err != nil {
				return err
			}
			return s.outbox.add(ctx, tx, shipment)
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return s.unmoved(ctx, id, change.to, courier)
		}
		if err != nil {
			return nil, fmt.Errorf("%s shipment: %w", action, err)
		}
		s.outbox.notify()
		slog.InfoContext(ctx, "shipment changed", "shipment", id, "status", change.to)
		return shipment, nil
	}
}

func (s *shipments) unmoved(
	ctx context.Context, id string, to waybill.Status, courier waybill.Courier,
) (any, error) {
	shipment, err := s.find(ctx, id)
	if err != nil {
		return nil, err
	}
	sameCourier := courier.ID == "" || (shipment.Courier != nil && shipment.Courier.ID == courier.ID)
	if shipment.Status == to && sameCourier {
		return shipment, nil
	}
	return nil, rest.Errorf(http.StatusConflict, "shipment %s is %s", id, shipment.Status)
}

// list answers the newest shipments, or the oldest first when a status is asked for, which is the
// order dispatch works in.
func (s *shipments) list(r *http.Request) (any, error) {
	status := r.URL.Query().Get("status")
	query, args := `SELECT `+columns+` FROM bookings.shipments ORDER BY booked_at DESC LIMIT $1`, []any{listLimit}
	if status != "" {
		query = `SELECT ` + columns + ` FROM bookings.shipments WHERE status = $2 ORDER BY booked_at LIMIT $1`
		args = append(args, status)
	}
	rows, err := s.db.Query(r.Context(), query, args...)
	if err != nil {
		return nil, fmt.Errorf("list shipments: %w", err)
	}
	found, err := pgx.CollectRows(rows, scan)
	if err != nil {
		return nil, fmt.Errorf("read shipments: %w", err)
	}
	return found, nil
}

func (s *shipments) get(r *http.Request) (any, error) {
	shipment, err := s.find(r.Context(), r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(r.Context(),
		`SELECT status, at FROM bookings.events WHERE shipment_id = $1 ORDER BY id`, shipment.ID)
	if err != nil {
		return nil, fmt.Errorf("list history: %w", err)
	}
	if shipment.Timeline, err = pgx.CollectRows(rows, pgx.RowToStructByPos[waybill.Step]); err != nil {
		return nil, fmt.Errorf("read history: %w", err)
	}
	return shipment, nil
}

// label answers with a link to the shipment's PDF label, which documents prints on first use.
func (s *shipments) label(r *http.Request) (any, error) {
	shipment, err := s.find(r.Context(), r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	link, err := rest.Call[struct {
		URL string `json:"url"`
	}](r.Context(), http.MethodPut, s.documentsURL+"/labels/"+shipment.ID, shipment)
	if err != nil {
		return nil, fmt.Errorf("print label: %v", err)
	}
	return link, nil
}

func (s *shipments) find(ctx context.Context, id string) (waybill.Shipment, error) {
	rows, err := s.db.Query(ctx, `SELECT `+columns+` FROM bookings.shipments WHERE id = $1`, id)
	if err != nil {
		return waybill.Shipment{}, fmt.Errorf("find shipment: %w", err)
	}
	shipment, err := one(rows)
	if errors.Is(err, pgx.ErrNoRows) {
		return waybill.Shipment{}, rest.Errorf(http.StatusNotFound, "no shipment %s", id)
	}
	if err != nil {
		return waybill.Shipment{}, fmt.Errorf("read shipment: %w", err)
	}
	return shipment, nil
}

func one(rows pgx.Rows) (waybill.Shipment, error) { return pgx.CollectExactlyOneRow(rows, scan) }

func scan(row pgx.CollectableRow) (waybill.Shipment, error) {
	var s waybill.Shipment
	var pickup, dropoff string
	var courierID, courierName *string
	err := row.Scan(&s.ID, &s.Status, &s.Service, &s.Sender, &s.Recipient, &s.RecipientEmail, &pickup, &dropoff,
		&s.WeightGrams, &s.DistanceKm, &s.PriceCents, &courierID, &courierName, &s.BookedAt)
	if err != nil {
		return s, err
	}
	if courierID != nil {
		s.Courier = &waybill.Courier{ID: *courierID, Name: *courierName}
	}
	if s.Pickup, err = placeByID(pickup); err != nil {
		return s, err
	}
	s.Dropoff, err = placeByID(dropoff)
	return s, err
}
