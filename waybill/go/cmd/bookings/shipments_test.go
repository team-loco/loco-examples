package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/team-loco/loco-examples/waybill/go/internal/postgres"
	"github.com/team-loco/loco-examples/waybill/go/internal/rest"
	"github.com/team-loco/loco-examples/waybill/go/internal/waybill"
)

func openDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	db, err := postgres.Open(t.Context(), url, schema)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db
}

func newShipments(db *pgxpool.Pool) *shipments {
	return &shipments{db: db, outbox: &outbox{db: db, wake: make(chan struct{}, 1)}}
}

func newQuote(t *testing.T, db *pgxpool.Pool, lifetime string) string {
	t.Helper()
	var id string
	err := db.QueryRow(t.Context(), `
		INSERT INTO bookings.quotes (pickup, dropoff, weight_grams, service, distance_km, price_cents, expires_at)
		VALUES ('ferry-terminal', 'observatory', 1200, 'standard', 9.1, 1480, now() + $1::interval)
		RETURNING id`, lifetime).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func book(t *testing.T, s *shipments, key, quoteID string) (waybill.Shipment, error) {
	t.Helper()
	body := `{"quoteId":"` + quoteID + `","sender":"Ada","recipient":"Lin","recipientEmail":"lin@example.com"}`
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/shipments", strings.NewReader(body))
	r.Header.Set("Idempotency-Key", key)
	answer, err := s.book(r)
	if err != nil {
		return waybill.Shipment{}, err
	}
	return answer.(waybill.Shipment), nil
}

func move(t *testing.T, s *shipments, id, action, body string) (waybill.Shipment, error) {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body))
	r.SetPathValue("id", id)
	answer, err := s.move(action)(r)
	if err != nil {
		return waybill.Shipment{}, err
	}
	return answer.(waybill.Shipment), nil
}

func TestRepeatedBookingReturnsTheFirstShipment(t *testing.T) {
	db := openDB(t)
	s := newShipments(db)
	quoteID := newQuote(t, db, "10 minutes")
	first, err := book(t, s, "key-"+quoteID, quoteID)
	if err != nil {
		t.Fatal(err)
	}
	second, err := book(t, s, "key-"+quoteID, quoteID)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != second.ID {
		t.Errorf("repeated booking made %s, want %s", second.ID, first.ID)
	}
	if _, err = book(t, s, "another-"+quoteID, quoteID); !rest.Is(err, http.StatusConflict) {
		t.Errorf("booking a used quote: got %v, want a conflict", err)
	}
}

func TestExpiredQuoteCannotBeBooked(t *testing.T) {
	db := openDB(t)
	quoteID := newQuote(t, db, "-1 minute")
	if _, err := book(t, newShipments(db), "key-"+quoteID, quoteID); !rest.Is(err, http.StatusConflict) {
		t.Errorf("got %v, want a conflict", err)
	}
}

func TestShipmentMovesThroughItsStatuses(t *testing.T) {
	db := openDB(t)
	s := newShipments(db)
	quoteID := newQuote(t, db, "10 minutes")
	shipment, err := book(t, s, "key-"+quoteID, quoteID)
	if err != nil {
		t.Fatal(err)
	}
	amara, bruno := `{"id":"amara","name":"Amara"}`, `{"id":"bruno","name":"Bruno"}`
	for _, step := range []struct {
		action, body string
		conflict     bool
	}{
		{action: "deliver", conflict: true},
		{action: "assign", body: amara},
		{action: "assign", body: amara},
		{action: "assign", body: bruno, conflict: true},
		{action: "cancel", conflict: true},
		{action: "pickup"},
		{action: "deliver"},
		{action: "deliver"},
	} {
		moved, err := move(t, s, shipment.ID, step.action, step.body)
		if step.conflict {
			if !rest.Is(err, http.StatusConflict) {
				t.Fatalf("%s: got %v, want a conflict", step.action, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", step.action, err)
		}
		if moved.Status != transitions[step.action].to || moved.Courier.ID != "amara" {
			t.Fatalf("%s: got status %s with courier %v", step.action, moved.Status, moved.Courier)
		}
	}

	rows, err := db.Query(t.Context(),
		`SELECT payload FROM bookings.events WHERE shipment_id = $1 ORDER BY id`, shipment.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var saved []string
	for rows.Next() {
		var payload []byte
		if err = rows.Scan(&payload); err != nil {
			t.Fatal(err)
		}
		var event waybill.Shipment
		if err = json.Unmarshal(payload, &event); err != nil {
			t.Fatal(err)
		}
		saved = append(saved, string(event.Status))
	}
	if got, want := strings.Join(saved, " "), "booked assigned picked_up delivered"; got != want {
		t.Errorf("events: got %q, want %q", got, want)
	}
}

func TestBookingsStopWhileTooManyWait(t *testing.T) {
	db := openDB(t)
	s := newShipments(db)
	if _, err := db.Exec(t.Context(), "TRUNCATE bookings.shipments CASCADE"); err != nil {
		t.Fatal(err)
	}
	var last waybill.Shipment
	var lastQuote string
	for range maxWaiting {
		var err error
		lastQuote = newQuote(t, db, "10 minutes")
		if last, err = book(t, s, lastQuote, lastQuote); err != nil {
			t.Fatal(err)
		}
	}
	quoteID := newQuote(t, db, "10 minutes")
	if _, err := book(t, s, quoteID, quoteID); !rest.Is(err, http.StatusTooManyRequests) {
		t.Fatalf("booking past the cap: got %v, want too many requests", err)
	}
	if repeated, err := book(t, s, lastQuote, lastQuote); err != nil || repeated.ID != last.ID {
		t.Errorf("repeating a booking at the cap: got %s, %v, want %s", repeated.ID, err, last.ID)
	}
	if _, err := move(t, s, last.ID, "cancel", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := book(t, s, quoteID, quoteID); err != nil {
		t.Errorf("booking the same quote once there is room: %v", err)
	}
}

func TestNameLimitCountsCharacters(t *testing.T) {
	request := bookRequest{
		QuoteID: "0198c0de-0000-7000-8000-000000000000", Sender: strings.Repeat("雪", 80),
		Recipient: "Lin", RecipientEmail: "lin@example.com",
	}
	if err := request.validate(); err != nil {
		t.Errorf("80 characters: %v", err)
	}
	request.Sender += "雪"
	if err := request.validate(); !rest.Is(err, http.StatusBadRequest) {
		t.Errorf("81 characters: got %v, want a bad request", err)
	}
}
