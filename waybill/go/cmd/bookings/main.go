// Bookings owns quotes, shipments and their history, and publishes an event for each status change.
package main

import (
	"context"
	"fmt"
	"net/http"
	"sync"

	"github.com/team-loco/loco-examples/waybill/go/internal/bus"
	"github.com/team-loco/loco-examples/waybill/go/internal/postgres"
	"github.com/team-loco/loco-examples/waybill/go/internal/rest"
	"github.com/team-loco/loco-examples/waybill/go/internal/service"
)

func main() { service.Main(run) }

func run(ctx context.Context) error {
	db, err := postgres.Open(ctx, service.Env("DATABASE_URL"), schema)
	if err != nil {
		return err
	}
	defer db.Close()
	events, err := bus.Connect(service.Env("NATS_URL"), service.Env("NATS_TOKEN"))
	if err != nil {
		return err
	}
	defer events.Close()

	outbox := &outbox{db: db, bus: events, wake: make(chan struct{}, 1)}
	shipments := &shipments{db: db, outbox: outbox, documentsURL: service.Env("DOCUMENTS_URL")}
	quotes := &quotes{db: db, pricingURL: service.Env("PRICING_URL")}

	var background sync.WaitGroup
	background.Go(func() { outbox.run(ctx) })
	background.Go(func() { removeOld(ctx, db) })
	defer background.Wait()

	mux := http.NewServeMux()
	mux.Handle("GET /places", rest.Handler(func(*http.Request) (any, error) { return places, nil }))
	mux.Handle("POST /quotes", rest.Handler(quotes.create))
	mux.Handle("POST /shipments", rest.Handler(shipments.book))
	mux.Handle("GET /shipments", rest.Handler(shipments.list))
	mux.Handle("GET /shipments/{id}", rest.Handler(shipments.get))
	mux.Handle("GET /shipments/{id}/label", rest.Handler(shipments.label))
	for action := range transitions {
		mux.Handle(fmt.Sprintf("POST /shipments/{id}/%s", action), rest.Handler(shipments.move(action)))
	}
	return service.Serve(ctx, ":8080", mux)
}
