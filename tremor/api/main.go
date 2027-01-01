// Api answers questions about recent earthquakes from memory. It reads the archive bucket when it starts
// and every minute after that, so each replica has its own copy and a restart loses nothing.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

const (
	address        = ":8080"
	refreshEvery   = time.Minute
	retryEvery     = 5 * time.Second
	refreshTimeout = 30 * time.Second
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		slog.ErrorContext(ctx, "api stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	flush, err := startTelemetry(ctx)
	if err != nil {
		return err
	}
	defer flush()
	archive, err := openArchive()
	if err != nil {
		return err
	}
	s := &server{}
	go s.refresh(ctx, archive)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /quakes", s.list)
	mux.HandleFunc("GET /quakes/{id}", s.get)
	httpServer := &http.Server{
		Addr: address,
		Handler: otelhttp.NewHandler(mux, "", otelhttp.WithFilter(func(r *http.Request) bool {
			return r.URL.Path != "/healthz"
		})),
		ReadHeaderTimeout: 5 * time.Second,
	}
	failed := make(chan error, 1)
	go func() { failed <- httpServer.ListenAndServe() }()
	slog.InfoContext(ctx, "listening", "address", address)
	select {
	case err := <-failed:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}
	drain, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()
	return httpServer.Shutdown(drain)
}

type server struct {
	catalog atomic.Pointer[catalog]
}

// refresh keeps the last catalog when the bucket cannot be read.
func (s *server) refresh(ctx context.Context, archive *archive) {
	for {
		wait := refreshEvery
		reading, cancel := context.WithTimeout(ctx, refreshTimeout)
		next, err := archive.read(reading, s.catalog.Load())
		cancel()
		if err != nil {
			slog.WarnContext(ctx, "read the archive, trying again", "error", err)
			wait = retryEvery
		} else {
			s.catalog.Store(next)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// health fails until the first read of the bucket, which keeps a new replica out of traffic until it has
// something to answer with. Later failures to read do not matter to it.
func (s *server) health(w http.ResponseWriter, r *http.Request) {
	if s.catalog.Load() == nil {
		answer(r.Context(), w, http.StatusServiceUnavailable, problem{"the archive has not been read yet"})
		return
	}
	answer(r.Context(), w, http.StatusOK, map[string]string{"status": "ok"})
}

type problem struct {
	Error string `json:"error"`
}

func (s *server) list(w http.ResponseWriter, r *http.Request) {
	days, daysErr := number(r, "days", 7, 1, 30)
	magnitude, magnitudeErr := number(r, "minMagnitude", 2.5, 0, 10)
	for _, err := range []error{daysErr, magnitudeErr} {
		if err != nil {
			answer(r.Context(), w, http.StatusBadRequest, problem{err.Error()})
			return
		}
	}
	if current := s.ready(w, r); current != nil {
		answer(r.Context(), w, http.StatusOK, current.search(time.Now(), int(days), magnitude))
	}
}

func (s *server) get(w http.ResponseWriter, r *http.Request) {
	current := s.ready(w, r)
	if current == nil {
		return
	}
	found, ok := current.find(r.PathValue("id"))
	if !ok {
		answer(r.Context(), w, http.StatusNotFound, problem{"no such earthquake in the last 30 days"})
		return
	}
	answer(r.Context(), w, http.StatusOK, found)
}

// ready returns the catalog, or answers the request itself when there is none yet.
func (s *server) ready(w http.ResponseWriter, r *http.Request) *catalog {
	current := s.catalog.Load()
	if current == nil {
		answer(r.Context(), w, http.StatusServiceUnavailable, problem{"the archive has not been read yet"})
	}
	return current
}

// number reads a query parameter within bounds.
func number(r *http.Request, name string, fallback, low, high float64) (float64, error) {
	text := r.URL.Query().Get(name)
	if text == "" {
		return fallback, nil
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil || !(value >= low && value <= high) {
		return 0, fmt.Errorf("%s must be a number from %g to %g", name, low, high)
	}
	return value, nil
}

func answer(ctx context.Context, w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.WarnContext(ctx, "write response", "error", err)
	}
}
