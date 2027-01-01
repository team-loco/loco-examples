package main

import (
	"net/http"

	"github.com/team-loco/loco-examples/waybill/go/internal/rest"
	"github.com/team-loco/loco-examples/waybill/go/internal/waybill"
)

// places are the addresses of Port Alder, a city that does not exist, 10 km on each side.
var places = []waybill.Place{
	{ID: "harbour-market", Name: "Harbour Market", X: 1.4, Y: 2.1},
	{ID: "ferry-terminal", Name: "Ferry Terminal", X: 0.7, Y: 4.6},
	{ID: "old-customs-house", Name: "Old Customs House", X: 2.3, Y: 3.4},
	{ID: "cannery-lofts", Name: "Cannery Lofts", X: 1.1, Y: 7.2},
	{ID: "central-station", Name: "Central Station", X: 4.8, Y: 4.9},
	{ID: "city-library", Name: "City Library", X: 4.1, Y: 6.0},
	{ID: "alder-square", Name: "Alder Square", X: 5.3, Y: 5.8},
	{ID: "st-brigids-hospital", Name: "St Brigid's Hospital", X: 6.4, Y: 4.2},
	{ID: "university-north", Name: "University North", X: 4.6, Y: 8.7},
	{ID: "botanic-garden", Name: "Botanic Garden", X: 6.9, Y: 7.8},
	{ID: "millrace-studios", Name: "Millrace Studios", X: 3.2, Y: 1.2},
	{ID: "southgate-depot", Name: "Southgate Depot", X: 5.9, Y: 0.9},
	{ID: "foundry-park", Name: "Foundry Park", X: 8.3, Y: 2.4},
	{ID: "eastfield-arena", Name: "Eastfield Arena", X: 9.2, Y: 5.1},
	{ID: "hillcrest-school", Name: "Hillcrest School", X: 8.6, Y: 8.9},
	{ID: "observatory", Name: "Observatory", X: 9.4, Y: 7.3},
}

func placeByID(id string) (waybill.Place, error) {
	for _, place := range places {
		if place.ID == id {
			return place, nil
		}
	}
	return waybill.Place{}, rest.Errorf(http.StatusBadRequest, "unknown place %q", id)
}
