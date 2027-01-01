package main

import (
	"math"
	"testing"
	"time"
)

var now = time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)

func sample() *catalog {
	at := func(day, hour int) time.Time { return time.Date(2026, 3, day, hour, 0, 0, 0, time.UTC) }
	return &catalog{days: map[string]day{
		"days/2026-03-02.json": {quakes: []quake{
			{ID: "suva", Time: at(2, 8), Magnitude: 5.1, Longitude: 179.8, Latitude: -18},
			{ID: "tiny", Time: at(2, 1), Magnitude: 0.4},
		}},
		"days/2026-03-01.json": {quakes: []quake{
			{ID: "midnight", Time: at(1, 0), Magnitude: 3, Longitude: -179.9, Latitude: -18},
		}},
		"days/2026-02-28.json": {quakes: []quake{{ID: "old", Time: at(0, 23), Magnitude: 7}}},
	}}
}

func TestSearchCountsWholeDaysAndKeepsTheNewestFirst(t *testing.T) {
	found := sample().search(now, 2, 1)
	if found.Total != 2 || found.Quakes[0].ID != "suva" || found.Quakes[1].ID != "midnight" {
		t.Fatalf("got %d: %v", found.Total, found.Quakes)
	}
	if found.Strongest.ID != "suva" {
		t.Errorf("strongest is %s, want suva", found.Strongest.ID)
	}
	want := []dayCount{{"2026-03-01", 1}, {"2026-03-02", 1}}
	if found.PerDay[0] != want[0] || found.PerDay[1] != want[1] {
		t.Errorf("per day: got %v, want %v", found.PerDay, want)
	}
}

func TestSearchOfAnEmptyBucket(t *testing.T) {
	found := (&catalog{}).search(now, 7, 0)
	if found.Total != 0 || found.Strongest != nil || found.UpdatedAt != nil || len(found.PerDay) != 7 {
		t.Errorf("got %+v", found)
	}
}

func TestFindLooksAcrossTheDateLine(t *testing.T) {
	found, ok := sample().find("suva")
	if !ok || len(found.Nearby) != 1 || found.Nearby[0].ID != "midnight" {
		t.Errorf("got %v, want the neighbour on the other side of 180 degrees", found.Nearby)
	}
}

func TestDistance(t *testing.T) {
	sanFrancisco, losAngeles := quake{Latitude: 37.77, Longitude: -122.42}, quake{Latitude: 34.05, Longitude: -118.24}
	if got := distanceKm(sanFrancisco, losAngeles); math.Abs(got-559) > 3 {
		t.Errorf("got %.0f km, want 559", got)
	}
}
