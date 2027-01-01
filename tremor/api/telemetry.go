package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/contrib/exporters/autoexport"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/trace"
)

// startTelemetry reads the exporters, the sampler and the service name from the OTEL_* variables Loco
// sets. The function it returns sends what is still in memory.
func startTelemetry(ctx context.Context) (func(), error) {
	spans, err := autoexport.NewSpanExporter(ctx)
	if err != nil {
		return nil, fmt.Errorf("create span exporter: %w", err)
	}
	records, err := autoexport.NewLogExporter(ctx)
	if err != nil {
		return nil, fmt.Errorf("create log exporter: %w", err)
	}
	tracer := trace.NewTracerProvider(trace.WithBatcher(spans))
	logger := log.NewLoggerProvider(log.WithProcessor(log.NewBatchProcessor(records)))
	otel.SetTracerProvider(tracer)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	slog.SetDefault(slog.New(slog.NewMultiHandler(
		slog.NewJSONHandler(os.Stdout, nil),
		otelslog.NewHandler("tremor", otelslog.WithLoggerProvider(logger)),
	)))
	return func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		for _, shutdown := range []func(context.Context) error{tracer.Shutdown, logger.Shutdown} {
			if err := shutdown(ctx); err != nil {
				slog.WarnContext(ctx, "send last telemetry", "error", err)
			}
		}
	}, nil
}
