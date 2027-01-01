package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/valkey-io/valkey-go"

	"github.com/team-loco/loco-examples/waybill/go/internal/postgres"
	"github.com/team-loco/loco-examples/waybill/go/internal/rest"
	"github.com/team-loco/loco-examples/waybill/go/internal/waybill"
)

// newCouriers has no Valkey server, which a reservation must survive.
func newCouriers(t *testing.T) *couriers {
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
	if _, err = db.Exec(t.Context(), `UPDATE fleet.couriers SET shipment_id = NULL`); err != nil {
		t.Fatal(err)
	}
	return &couriers{db: db, positions: &positions{options: valkey.ClientOption{InitAddress: []string{"127.0.0.1:1"}}}}
}

func reserve(t *testing.T, c *couriers, shipment string, grams int) (waybill.Courier, error) {
	t.Helper()
	body := fmt.Sprintf(`{"shipmentId":%q,"x":1,"y":1,"weightGrams":%d}`, shipment, grams)
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/reservations", strings.NewReader(body))
	answer, err := c.reserve(r)
	if err != nil {
		return waybill.Courier{}, err
	}
	return answer.(waybill.Courier), nil
}

func TestReserve(t *testing.T) {
	c := newCouriers(t)
	first, err := reserve(t, c, "WB-1", 20_000)
	if err != nil {
		t.Fatal(err)
	}
	again, err := reserve(t, c, "WB-1", 20_000)
	if err != nil {
		t.Fatal(err)
	}
	if again != first {
		t.Errorf("the same shipment got %v, then %v", first, again)
	}
	for _, shipment := range []string{"WB-2", "WB-3"} {
		if _, err = reserve(t, c, shipment, 20_000); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = reserve(t, c, "WB-4", 20_000); !rest.Is(err, http.StatusConflict) {
		t.Errorf("with every van busy: got %v, want a conflict", err)
	}
	if _, err = reserve(t, c, "WB-5", 500); err != nil {
		t.Errorf("a bike is free for a light parcel: %v", err)
	}
}
