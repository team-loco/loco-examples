// Package service runs an HTTP service: telemetry, logging, health check and graceful shutdown.
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.opentelemetry.io/contrib/exporters/autoexport"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/trace"
	oteltrace "go.opentelemetry.io/otel/trace"
)

const healthPath = "/healthz"

// Env returns a required environment variable.
func Env(name string) string {
	value := os.Getenv(name)
	if value == "" {
		panic(name + " is not set")
	}
	return value
}

// Main runs run until it returns or the process is told to stop.
func Main(run func(ctx context.Context) error) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := runWithTelemetry(ctx, run); err != nil {
		slog.ErrorContext(ctx, "service stopped", "error", err)
		os.Exit(1)
	}
}

// runWithTelemetry reads the exporters, the sampler and the service name from the OTEL_* variables.
func runWithTelemetry(ctx context.Context, run func(ctx context.Context) error) error {
	spans, err := autoexport.NewSpanExporter(ctx)
	if err != nil {
		return fmt.Errorf("create span exporter: %w", err)
	}
	tracer := trace.NewTracerProvider(trace.WithBatcher(spans))
	otel.SetTracerProvider(tracer)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	slog.SetDefault(slog.New(traceHandler{slog.NewJSONHandler(os.Stdout, nil)}))

	err = run(ctx)

	flush, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return errors.Join(err, tracer.Shutdown(flush))
}

// traceHandler adds the IDs of the active span, by which Loco links a log line to its trace.
type traceHandler struct{ slog.Handler }

func (h traceHandler) Handle(ctx context.Context, record slog.Record) error {
	if span := oteltrace.SpanContextFromContext(ctx); span.IsValid() {
		record.AddAttrs(slog.String("trace_id", span.TraceID().String()), slog.String("span_id", span.SpanID().String()))
	}
	return h.Handler.Handle(ctx, record)
}

// Serve answers requests on addr until ctx ends, then lets the open requests finish.
//
// The health check says only that the process answers. Loco restarts a replica that fails it, and a
// restart does not help while a database is down.
func Serve(ctx context.Context, addr string, mux *http.ServeMux) error {
	mux.HandleFunc("GET "+healthPath, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	server := &http.Server{
		Addr: addr,
		Handler: otelhttp.NewHandler(mux, "", otelhttp.WithFilter(func(r *http.Request) bool {
			return r.URL.Path != healthPath
		})),
		ReadHeaderTimeout: 5 * time.Second,
	}
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	slog.InfoContext(ctx, "listening", "address", addr)
	select {
	case err := <-failed:
		return fmt.Errorf("serve %s: %w", addr, err)
	case <-ctx.Done():
	}
	drain, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()
	return server.Shutdown(drain)
}

// ClientSpan records call as a request to another resource. server.address holds that resource's
// private hostname, which is what Loco's service map matches to draw a line.
func ClientSpan(
	ctx context.Context, name, host string, kind oteltrace.SpanKind, call func(ctx context.Context) error,
) error {
	ctx, span := otel.Tracer("waybill").Start(ctx, name,
		oteltrace.WithSpanKind(kind), oteltrace.WithAttributes(attribute.String("server.address", host)))
	defer span.End()
	err := call(ctx)
	if err != nil {
		span.SetStatus(codes.Error, err.Error())
	}
	return err
}
