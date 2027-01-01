package main

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"

	"github.com/team-loco/loco-examples/waybill/go/internal/rest"
	"github.com/team-loco/loco-examples/waybill/go/internal/waybill"
)

const sweepInterval = 30 * time.Second

type dispatcher struct {
	bookingsURL string
	fleetURL    string
}

// assign reserves the nearest free courier and gives them the shipment. It reports false when every
// courier is busy: the shipment stays booked until an opening or the next sweep. Both calls can be
// repeated, so an event delivered twice assigns one courier.
func (d *dispatcher) assign(ctx context.Context, shipment waybill.Shipment) (bool, error) {
	courier, err := rest.Call[waybill.Courier](ctx, http.MethodPost, d.fleetURL+"/reservations", waybill.Reservation{
		ShipmentID: shipment.ID, X: shipment.Pickup.X, Y: shipment.Pickup.Y, WeightGrams: shipment.WeightGrams,
	})
	if rest.Is(err, http.StatusConflict) {
		slog.InfoContext(ctx, "no free courier, shipment waits", "shipment", shipment.ID)
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("reserve a courier: %w", err)
	}
	_, err = rest.Call[waybill.Shipment](ctx, http.MethodPost,
		fmt.Sprintf("%s/shipments/%s/assign", d.bookingsURL, shipment.ID), courier)
	if rest.Is(err, http.StatusConflict) || rest.Is(err, http.StatusNotFound) {
		// The customer cancelled, or the event is old. The courier is free again.
		slog.InfoContext(ctx, "shipment no longer waits", "shipment", shipment.ID, "reason", err)
		return true, d.release(ctx, courier, shipment)
	}
	if err != nil {
		return false, fmt.Errorf("assign %s: %w", shipment.ID, err)
	}
	slog.InfoContext(ctx, "courier assigned", "shipment", shipment.ID, "courier", courier.ID)
	return true, nil
}

func (d *dispatcher) release(ctx context.Context, courier waybill.Courier, shipment waybill.Shipment) error {
	_, err := rest.Call[struct{}](ctx, http.MethodPost,
		fmt.Sprintf("%s/couriers/%s/release", d.fleetURL, courier.ID), map[string]string{"shipmentId": shipment.ID})
	if err != nil {
		return fmt.Errorf("release courier %s: %w", courier.ID, err)
	}
	return nil
}

// opening is called by fleet when a courier becomes free.
func (d *dispatcher) opening(r *http.Request) (any, error) {
	if _, err := rest.Decode[waybill.Opening](r); err != nil {
		return nil, err
	}
	return struct{}{}, d.assignWaiting(r.Context())
}

// assignWaiting gives out the waiting shipments, oldest first. Once every free courier is too small for
// a shipment, it skips those that weigh as much, so that a heavy parcel does not hold up a light one.
func (d *dispatcher) assignWaiting(ctx context.Context) error {
	waiting, err := rest.Call[[]waybill.Shipment](ctx, http.MethodGet, d.bookingsURL+"/shipments?status=booked", nil)
	if err != nil {
		return fmt.Errorf("list waiting shipments: %w", err)
	}
	refused := math.MaxInt
	for _, shipment := range waiting {
		if shipment.WeightGrams >= refused {
			continue
		}
		assigned, err := d.assign(ctx, shipment)
		if err != nil {
			return err
		}
		if !assigned {
			refused = shipment.WeightGrams
		}
	}
	return nil
}

// sweep finds the shipments whose event was lost, which happens when NATS restarts.
func (d *dispatcher) sweep(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(sweepInterval):
		}
		ctx, span := otel.Tracer("waybill").Start(ctx, "sweep waiting shipments")
		if err := d.assignWaiting(ctx); err != nil {
			span.SetStatus(codes.Error, err.Error())
			slog.WarnContext(ctx, "sweep failed, trying again", "error", err)
		}
		span.End()
	}
}
