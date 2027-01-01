// Traces and logs. Import it first.
import { logs, SeverityNumber } from "@opentelemetry/api";
import { UndiciInstrumentation } from "@opentelemetry/instrumentation-undici";
import { startNodeSdk } from "@opentelemetry/sdk-node";

// The SDK reads the exporters, the sampler and the service name from the OTEL_* variables Loco sets.
// The instrumentation puts the trace on every fetch.
export const sdk = startNodeSdk({ instrumentations: [new UndiciInstrumentation()] });

const logger = logs.getLogger("tremor");
const severities = { info: SeverityNumber.INFO, error: SeverityNumber.ERROR };

export function log(level: keyof typeof severities, message: string, fields: Record<string, string | number> = {}) {
  console.log(JSON.stringify({ time: new Date().toISOString(), level, msg: message, ...fields }));
  logger.emit({
    severityNumber: severities[level],
    severityText: level.toUpperCase(),
    body: message,
    attributes: fields,
  });
}
