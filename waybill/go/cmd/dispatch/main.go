// Dispatch gives each booked shipment to a courier. It stores nothing: bookings knows which shipments
// wait, and fleet knows which couriers are free.
package main

import (
	"context"
	"net/http"
	"sync"

	"github.com/team-loco/loco-examples/waybill/go/internal/bus"
	"github.com/team-loco/loco-examples/waybill/go/internal/rest"
	"github.com/team-loco/loco-examples/waybill/go/internal/service"
	"github.com/team-loco/loco-examples/waybill/go/internal/waybill"
)

func main() { service.Main(run) }

func run(ctx context.Context) error {
	events, err := bus.Connect(service.Env("NATS_URL"), service.Env("NATS_TOKEN"))
	if err != nil {
		return err
	}
	defer events.Close()
	dispatcher := &dispatcher{bookingsURL: service.Env("BOOKINGS_URL"), fleetURL: service.Env("FLEET_URL")}

	var background sync.WaitGroup
	background.Go(func() {
		events.Consume(ctx, "dispatch", waybill.Booked, func(ctx context.Context, event waybill.Event) error {
			_, err := dispatcher.assign(ctx, event.Shipment)
			return err
		})
	})
	background.Go(func() { dispatcher.sweep(ctx) })
	defer background.Wait()

	mux := http.NewServeMux()
	mux.Handle("POST /openings", rest.Handler(dispatcher.opening))
	return service.Serve(ctx, ":8080", mux)
}
