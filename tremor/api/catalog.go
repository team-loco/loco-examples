package main

import (
	"cmp"
	"math"
	"slices"
	"time"
)

const (
	// listed is the most earthquakes one answer holds.
	listed = 500
	// nearKm is how close two earthquakes are to count as neighbours.
	nearKm        = 100
	earthRadiusKm = 6371
)

// quake is one entry of a day's object, which collector/main.py writes. Change both together.
type quake struct {
	ID        string    `json:"id"`
	Time      time.Time `json:"time"`
	Magnitude float64   `json:"magnitude"`
	Place     string    `json:"place"`
	Longitude float64   `json:"longitude"`
	Latitude  float64   `json:"latitude"`
	DepthKm   float64   `json:"depthKm"`
	URL       string    `json:"url"`
}

type day struct {
	etag   string
	quakes []quake
}

// catalog is a copy of the bucket that never changes. A refresh replaces it whole.
type catalog struct {
	days map[string]day
	// updatedAt is when the collector last wrote to the bucket.
	updatedAt time.Time
}

type dayCount struct {
	Day   string `json:"day"`
	Count int    `json:"count"`
}

type result struct {
	// Total counts every match. Quakes holds the newest of them.
	Total     int        `json:"total"`
	UpdatedAt *time.Time `json:"updatedAt"`
	Strongest *quake     `json:"strongest"`
	PerDay    []dayCount `json:"perDay"`
	Quakes    []quake    `json:"quakes"`
}

func (c *catalog) all(yield func(quake) bool) {
	for _, day := range c.days {
		for _, quake := range day.quakes {
			if !yield(quake) {
				return
			}
		}
	}
}

// search finds the earthquakes of today and the days before it, in UTC.
func (c *catalog) search(now time.Time, days int, minMagnitude float64) result {
	now = now.UTC()
	first := time.Date(now.Year(), now.Month(), now.Day()-days+1, 0, 0, 0, 0, time.UTC)
	found := result{Quakes: []quake{}, PerDay: make([]dayCount, days)}
	if !c.updatedAt.IsZero() {
		found.UpdatedAt = &c.updatedAt
	}
	for i := range found.PerDay {
		found.PerDay[i].Day = first.AddDate(0, 0, i).Format(time.DateOnly)
	}
	for quake := range c.all {
		index := int(quake.Time.Sub(first) / (24 * time.Hour))
		if quake.Magnitude < minMagnitude || quake.Time.Before(first) || index >= days {
			continue
		}
		found.PerDay[index].Count++
		found.Quakes = append(found.Quakes, quake)
		if found.Strongest == nil || quake.Magnitude > found.Strongest.Magnitude {
			found.Strongest = &quake
		}
	}
	found.Total = len(found.Quakes)
	sortNewest(found.Quakes)
	found.Quakes = found.Quakes[:min(len(found.Quakes), listed)]
	return found
}

type details struct {
	quake
	Nearby []quake `json:"nearby"`
}

// find returns an earthquake with those of the last 30 days that were close to it, strongest first.
func (c *catalog) find(id string) (details, bool) {
	for quake := range c.all {
		if quake.ID == id {
			return details{quake: quake, Nearby: c.near(quake)}, true
		}
	}
	return details{}, false
}

func (c *catalog) near(to quake) []quake {
	found := []quake{}
	for quake := range c.all {
		if quake.ID != to.ID && distanceKm(quake, to) <= nearKm {
			found = append(found, quake)
		}
	}
	slices.SortFunc(found, func(a, b quake) int {
		return cmp.Or(cmp.Compare(b.Magnitude, a.Magnitude), b.Time.Compare(a.Time))
	})
	return found[:min(len(found), 20)]
}

func sortNewest(quakes []quake) {
	slices.SortFunc(quakes, func(a, b quake) int {
		return cmp.Or(b.Time.Compare(a.Time), cmp.Compare(a.ID, b.ID))
	})
}

// distanceKm is the distance along the surface, by the haversine formula.
func distanceKm(a, b quake) float64 {
	radians := func(degrees float64) float64 { return degrees * math.Pi / 180 }
	lat := math.Sin(radians(b.Latitude-a.Latitude) / 2)
	lon := math.Sin(radians(b.Longitude-a.Longitude) / 2)
	h := lat*lat + math.Cos(radians(a.Latitude))*math.Cos(radians(b.Latitude))*lon*lon
	return 2 * earthRadiusKm * math.Asin(math.Sqrt(min(h, 1)))
}
