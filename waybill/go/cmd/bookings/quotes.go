package main

import (
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/team-loco/loco-examples/waybill/go/internal/rest"
	"github.com/team-loco/loco-examples/waybill/go/internal/waybill"
)

const (
	quoteLifetime  = 10 * time.Minute
	maxWeightGrams = 25_000
)

type quotes struct {
	db         *pgxpool.Pool
	pricingURL string
}

type quoteRequest struct {
	Pickup      string `json:"pickup"`
	Dropoff     string `json:"dropoff"`
	WeightGrams int    `json:"weightGrams"`
	Service     string `json:"service"`
}

func (q quoteRequest) validate() error {
	switch {
	case q.Pickup == q.Dropoff:
		return rest.Errorf(http.StatusBadRequest, "pickup and dropoff are the same place")
	case q.WeightGrams < 1 || q.WeightGrams > maxWeightGrams:
		return rest.Errorf(http.StatusBadRequest, "weight must be between 1 g and %d kg", maxWeightGrams/1000)
	case q.Service != "standard" && q.Service != "express":
		return rest.Errorf(http.StatusBadRequest, "service must be standard or express")
	}
	return nil
}

type priceRequest struct {
	Pickup      waybill.Place `json:"pickup"`
	Dropoff     waybill.Place `json:"dropoff"`
	WeightGrams int           `json:"weightGrams"`
	Service     string        `json:"service"`
}

type price struct {
	DistanceKm float64 `json:"distanceKm"`
	PriceCents int     `json:"priceCents"`
	Lines      []struct {
		Label string `json:"label"`
		Cents int    `json:"cents"`
	} `json:"lines"`
}

type quote struct {
	ID        string    `json:"id"`
	ExpiresAt time.Time `json:"expiresAt"`
	price
}

// create saves the price, so that the booking charges what the customer was shown.
func (q *quotes) create(r *http.Request) (any, error) {
	request, err := rest.Decode[quoteRequest](r)
	if err != nil {
		return nil, err
	}
	if err = request.validate(); err != nil {
		return nil, err
	}
	pickup, err := placeByID(request.Pickup)
	if err != nil {
		return nil, err
	}
	dropoff, err := placeByID(request.Dropoff)
	if err != nil {
		return nil, err
	}
	priced, err := rest.Call[price](r.Context(), http.MethodPost, q.pricingURL+"/price", priceRequest{
		Pickup: pickup, Dropoff: dropoff, WeightGrams: request.WeightGrams, Service: request.Service,
	})
	if err != nil {
		return nil, fmt.Errorf("price the quote: %v", err)
	}
	answer := quote{price: priced, ExpiresAt: time.Now().Add(quoteLifetime)}
	err = q.db.QueryRow(r.Context(), `
		INSERT INTO bookings.quotes (pickup, dropoff, weight_grams, service, distance_km, price_cents, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`,
		pickup.ID, dropoff.ID, request.WeightGrams, request.Service,
		priced.DistanceKm, priced.PriceCents, answer.ExpiresAt).Scan(&answer.ID)
	if err != nil {
		return nil, fmt.Errorf("save quote: %w", err)
	}
	return answer, nil
}
