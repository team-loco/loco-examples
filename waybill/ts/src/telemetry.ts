// Traces, logs and shutdown for the three TypeScript services. Import it first.
import {
  type Attributes,
  context,
  logs,
  propagation,
  SeverityNumber,
  SpanKind,
  SpanStatusCode,
  trace,
} from "@opentelemetry/api";
import { UndiciInstrumentation } from "@opentelemetry/instrumentation-undici";
import { startNodeSdk } from "@opentelemetry/sdk-node";

// The SDK reads the exporters, the sampler and the service name from the OTEL_* variables Loco sets.
// The instrumentation puts the trace on every fetch.
const sdk = startNodeSdk({ instrumentations: [new UndiciInstrumentation()] });

const tracer = trace.getTracer("waybill");
const logger = logs.getLogger("waybill");

const severities = { info: SeverityNumber.INFO, warn: SeverityNumber.WARN, error: SeverityNumber.ERROR };

export function log(level: keyof typeof severities, message: string, fields: Record<string, string | number> = {}) {
  console.log(JSON.stringify({ time: new Date().toISOString(), level, msg: message, ...fields }));
  logger.emit({
    severityNumber: severities[level],
    severityText: level.toUpperCase(),
    body: message,
    attributes: fields,
  });
}

export const reason = (error: unknown) => (error instanceof Error ? error.message : String(error));

export function env(name: string): string {
  const value = process.env[name];
  if (value === undefined || value === "") throw new Error(`${name} is not set`);
  return value;
}

interface SpanOptions {
  kind?: SpanKind;
  attributes?: Attributes;
  /** Message headers that carry the trace of whoever sent the message. */
  parent?: Record<string, string>;
}

/** Runs work in a span, which fails when the work does. */
export async function span<T>(name: string, options: SpanOptions, work: () => Promise<T>): Promise<T> {
  const parent = options.parent ? propagation.extract(context.active(), options.parent) : context.active();
  const { kind = SpanKind.INTERNAL, attributes = {} } = options;
  return await tracer.startActiveSpan(name, { kind, attributes }, parent, async (active) => {
    try {
      return await work();
    } catch (error) {
      active.setStatus({ code: SpanStatusCode.ERROR, message: reason(error) });
      throw error;
    } finally {
      active.end();
    }
  });
}

/** Aborts when the process is told to stop. */
export const stopping = new AbortController();

/** Runs stop on SIGTERM or SIGINT, then sends the telemetry that is still in memory. */
export function onStop(stop: () => Promise<unknown>) {
  let stopped = false;
  const finish = async () => {
    if (stopped) return;
    stopped = true;
    stopping.abort();
    try {
      await stop();
      await sdk.shutdown();
    } catch (error) {
      console.error(JSON.stringify({ level: "error", msg: "shutdown failed", error: reason(error) }));
      process.exitCode = 1;
    }
    process.exit();
  };
  process.once("SIGTERM", finish);
  process.once("SIGINT", finish);
}

/** Waits, or returns early when the process is told to stop. */
export async function sleep(ms: number) {
  await new Promise<void>((resolve) => {
    const done = () => {
      clearTimeout(timer);
      stopping.signal.removeEventListener("abort", done);
      resolve();
    };
    const timer = setTimeout(done, ms);
    stopping.signal.addEventListener("abort", done);
  });
}
