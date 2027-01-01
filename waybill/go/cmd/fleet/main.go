// Fleet knows the couriers: who is free, and where each one is.
package main

import (
	"context"
	"fmt"
	"net/http"

	"github.com/valkey-io/valkey-go"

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
	options, err := valkey.ParseURL(service.Env("VALKEY_URL"))
	if err != nil {
		return fmt.Errorf("parse VALKEY_URL: %w", err)
	}
	options.Dialer.Timeout = valkeyTimeout
	positions := &positions{options: options}
	defer positions.close()
	couriers := &couriers{db: db, positions: positions, dispatchURL: service.Env("DISPATCH_URL")}

	mux := http.NewServeMux()
	mux.Handle("GET /couriers", rest.Handler(couriers.list))
	mux.Handle("GET /utilisation", rest.Handler(couriers.utilisation))
	mux.Handle("PUT /couriers/{id}/position", rest.Handler(couriers.move))
	mux.Handle("POST /couriers/{id}/release", rest.Handler(couriers.release))
	mux.Handle("POST /reservations", rest.Handler(couriers.reserve))
	return service.Serve(ctx, ":8080", mux)
}
