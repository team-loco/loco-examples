// Traces and logs. Import it first.
import { isSpanContextValid, trace } from "@opentelemetry/api";
import { UndiciInstrumentation } from "@opentelemetry/instrumentation-undici";
import { startNodeSdk } from "@opentelemetry/sdk-node";

// The SDK reads the exporters, the sampler and the service name from the OTEL_* variables Loco sets.
// The instrumentation puts the trace on every fetch.
export const sdk = startNodeSdk({ instrumentations: [new UndiciInstrumentation()] });

/** Prints one JSON line. Loco links it to its trace by trace_id and span_id. */
export function log(level: "info" | "error", message: string, fields: Record<string, string | number> = {}) {
  const span = trace.getActiveSpan()?.spanContext();
  const ids = span && isSpanContextValid(span) && { trace_id: span.traceId, span_id: span.spanId };
  console.log(JSON.stringify({ time: new Date().toISOString(), level, message, ...fields, ...ids }));
}
