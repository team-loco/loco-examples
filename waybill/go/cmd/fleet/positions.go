package main

import (
	"context"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/valkey-io/valkey-go"
	"go.opentelemetry.io/otel/trace"

	"github.com/team-loco/loco-examples/waybill/go/internal/service"
)

const (
	positionsKey = "couriers:positions"
	// kmPerDegree is the length of a degree at the equator, where the city's corner sits. Valkey's geo
	// commands take longitude and latitude.
	kmPerDegree = 111.195
	cityKm      = 10
	// valkeyTimeout is short because a reservation works without positions.
	valkeyTimeout = time.Second
)

type point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// positions holds where each courier last was. Losing them is harmless: couriers report again within
// seconds.
type positions struct {
	options valkey.ClientOption
	mu      sync.Mutex
	client  valkey.Client
}

// connect dials on first use, because the client refuses to start while the server is down. Afterwards
// the client reconnects by itself.
func (p *positions) connect() (valkey.Client, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.client == nil {
		client, err := valkey.NewClient(p.options)
		if err != nil {
			return nil, fmt.Errorf("connect to Valkey: %w", err)
		}
		p.client = client
	}
	return p.client, nil
}

func (p *positions) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.client != nil {
		p.client.Close()
	}
}

// do runs one command in its own span.
func (p *positions) do(ctx context.Context, name string, command func(valkey.Client) valkey.Completed) (valkey.ValkeyResult, error) {
	var result valkey.ValkeyResult
	host, _, err := net.SplitHostPort(p.options.InitAddress[0])
	if err != nil {
		return result, fmt.Errorf("read the Valkey address: %w", err)
	}
	err = service.ClientSpan(ctx, name, host, trace.SpanKindClient, func(ctx context.Context) error {
		client, err := p.connect()
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(ctx, valkeyTimeout)
		defer cancel()
		result = client.Do(ctx, command(client))
		return result.Error()
	})
	return result, err
}

func (p *positions) set(ctx context.Context, courier string, at point) error {
	_, err := p.do(ctx, "GEOADD", func(c valkey.Client) valkey.Completed {
		return c.B().Geoadd().Key(positionsKey).LongitudeLatitudeMember().
			LongitudeLatitudeMember(at.X/kmPerDegree, at.Y/kmPerDegree, courier).Build()
	})
	return err
}

// nearest lists the couriers by their distance to a point.
func (p *positions) nearest(ctx context.Context, to point) ([]string, error) {
	result, err := p.do(ctx, "GEOSEARCH", func(c valkey.Client) valkey.Completed {
		return c.B().Geosearch().Key(positionsKey).Fromlonlat(to.X/kmPerDegree, to.Y/kmPerDegree).
			Byradius(2 * cityKm).Km().Asc().Build()
	})
	if err != nil {
		return nil, err
	}
	return result.AsStrSlice()
}

// all returns the position of every courier that reported one.
func (p *positions) all(ctx context.Context) (map[string]point, error) {
	result, err := p.do(ctx, "GEOSEARCH", func(c valkey.Client) valkey.Completed {
		return c.B().Geosearch().Key(positionsKey).Fromlonlat(0, 0).
			Byradius(2 * cityKm).Km().Withcoord().Build()
	})
	if err != nil {
		return nil, err
	}
	locations, err := result.AsGeosearch()
	if err != nil {
		return nil, fmt.Errorf("read positions: %w", err)
	}
	found := make(map[string]point, len(locations))
	for _, location := range locations {
		found[location.Name] = point{X: location.Longitude * kmPerDegree, Y: location.Latitude * kmPerDegree}
	}
	return found, nil
}
