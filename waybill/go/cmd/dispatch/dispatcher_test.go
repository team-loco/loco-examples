package main

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/team-loco/loco-examples/waybill/go/internal/rest"
	"github.com/team-loco/loco-examples/waybill/go/internal/waybill"
)

// newDispatcher talks to a fleet whose only free courier carries 6 kg, and to bookings with the given
// shipments waiting. Assigning "cancelled" is a conflict.
func newDispatcher(t *testing.T, waiting []waybill.Shipment) (d *dispatcher, assigned, released *[]string) {
	t.Helper()
	assigned, released = new([]string), new([]string)
	mux := http.NewServeMux()
	mux.Handle("POST /reservations", rest.Handler(func(r *http.Request) (any, error) {
		request, err := rest.Decode[waybill.Reservation](r)
		if err != nil {
			return nil, err
		}
		if request.WeightGrams > 6000 {
			return nil, rest.Errorf(http.StatusConflict, "no free courier")
		}
		return waybill.Courier{ID: "amara", Name: "Amara"}, nil
	}))
	mux.Handle("POST /couriers/{id}/release", rest.Handler(func(r *http.Request) (any, error) {
		*released = append(*released, r.PathValue("id"))
		return struct{}{}, nil
	}))
	mux.Handle("GET /shipments", rest.Handler(func(*http.Request) (any, error) { return waiting, nil }))
	mux.Handle("POST /shipments/{id}/assign", rest.Handler(func(r *http.Request) (any, error) {
		if r.PathValue("id") == "cancelled" {
			return nil, rest.Errorf(http.StatusConflict, "shipment is cancelled")
		}
		*assigned = append(*assigned, r.PathValue("id"))
		return waybill.Shipment{}, nil
	}))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return &dispatcher{bookingsURL: server.URL, fleetURL: server.URL}, assigned, released
}

func TestHeavyShipmentDoesNotHoldUpLightOnes(t *testing.T) {
	d, assigned, _ := newDispatcher(t, []waybill.Shipment{
		{ID: "heavy", WeightGrams: 20_000}, {ID: "heavier", WeightGrams: 24_000}, {ID: "light", WeightGrams: 500},
	})
	if err := d.assignWaiting(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(*assigned, []string{"light"}) {
		t.Errorf("assigned %v, want only the light shipment", *assigned)
	}
}

func TestCancelledShipmentFreesItsCourier(t *testing.T) {
	d, _, released := newDispatcher(t, nil)
	if _, err := d.assign(t.Context(), waybill.Shipment{ID: "cancelled", WeightGrams: 500}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(*released, []string{"amara"}) {
		t.Errorf("released %v, want the reserved courier", *released)
	}
}
