// Package waybill holds the types the Go services exchange over HTTP and NATS.
package waybill

import "time"

// Place is an address in the city. X and Y are kilometres from its south-west corner.
type Place struct {
	ID   string  `json:"id"`
	Name string  `json:"name"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
}

type Status string

const (
	Booked    Status = "booked"
	Assigned  Status = "assigned"
	PickedUp  Status = "picked_up"
	Delivered Status = "delivered"
	Cancelled Status = "cancelled"
)

// Courier is the courier a shipment is assigned to.
type Courier struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Shipment struct {
	ID             string    `json:"id"`
	Status         Status    `json:"status"`
	Service        string    `json:"service"`
	Sender         string    `json:"sender"`
	Recipient      string    `json:"recipient"`
	RecipientEmail string    `json:"recipientEmail"`
	Pickup         Place     `json:"pickup"`
	Dropoff        Place     `json:"dropoff"`
	WeightGrams    int       `json:"weightGrams"`
	DistanceKm     float64   `json:"distanceKm"`
	PriceCents     int       `json:"priceCents"`
	Courier        *Courier  `json:"courier"`
	BookedAt       time.Time `json:"bookedAt"`
	Timeline       []Step    `json:"timeline,omitempty"`
}

// Step is one entry of a shipment's history.
type Step struct {
	Status Status    `json:"status"`
	At     time.Time `json:"at"`
}

// Event is published on the subject "shipments.<status>" each time a shipment changes status.
type Event struct {
	ID       string    `json:"id"`
	At       time.Time `json:"at"`
	Shipment Shipment  `json:"shipment"`
}

// Reservation asks fleet for the nearest free courier that can carry the weight.
type Reservation struct {
	ShipmentID  string  `json:"shipmentId"`
	X           float64 `json:"x"`
	Y           float64 `json:"y"`
	WeightGrams int     `json:"weightGrams"`
}

// Opening tells dispatch that a courier became free.
type Opening struct {
	CourierID string `json:"courierId"`
}
