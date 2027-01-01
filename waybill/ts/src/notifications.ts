// Notifications is a worker. It reads shipment events from NATS and emails the recipient.
import { env, log, onStop, reason, sleep, span, stopping } from "./telemetry.ts";

import { AckPolicy, type JsMsg, jetstream, jetstreamManager } from "@nats-io/jetstream";
import { connect, nanos } from "@nats-io/transport-node";
import { SpanKind } from "@opentelemetry/api";
import { Valkey } from "iovalkey";

import { call, type ShipmentEvent } from "./api.ts";
import { emailFor } from "./email.ts";

// The Go services declare the stream, in go/internal/bus/bus.go.
const STREAM = "SHIPMENTS";
const CONSUMER = "notifications";
const SENT_SECONDS = 86_400;

const mail = env("MAIL_URL");
const valkeyUrl = env("VALKEY_URL");
const valkey = new Valkey(valkeyUrl, { maxRetriesPerRequest: 1, connectTimeout: 2_000 });
valkey.on("error", (error) => log("warn", "valkey connection failed, trying again", { error: error.message }));

const nats = await connect({
  servers: env("NATS_URL"),
  token: env("NATS_TOKEN"),
  maxReconnectAttempts: -1,
  waitOnFirstConnect: true,
});

function inValkey<T>(name: string, command: () => Promise<T>): Promise<T> {
  const attributes = { "server.address": new URL(valkeyUrl).hostname };
  return span(name, { kind: SpanKind.CLIENT, attributes }, command);
}

/** Claims an event, so that one delivered twice sends one email. Without Valkey, a second email is the lesser evil. */
async function claim(eventId: string): Promise<boolean> {
  try {
    const key = `emailed:${eventId}`;
    return (await inValkey("SET", () => valkey.set(key, "1", "EX", SENT_SECONDS, "NX"))) === "OK";
  } catch (error) {
    log("warn", "cannot tell whether the email was sent, sending it", { error: reason(error) });
    return true;
  }
}

async function send(event: ShipmentEvent) {
  const { shipment } = event;
  const email = emailFor(shipment);
  if (email === null || !(await claim(event.id))) return;
  try {
    await call(`${mail}/api/v1/send`, {
      method: "POST",
      body: {
        From: { Name: "Waybill", Email: "parcels@example.com" },
        To: [{ Name: shipment.recipient, Email: shipment.recipientEmail }],
        Subject: email.subject,
        Text: email.text,
      },
    });
  } catch (error) {
    await inValkey("DEL", () => valkey.del(`emailed:${event.id}`)).catch(() => undefined);
    throw error;
  }
  log("info", "email sent", { shipment: shipment.id, status: shipment.status });
}

async function handle(message: JsMsg) {
  const parent = Object.fromEntries((message.headers?.keys() ?? []).map((k) => [k, message.headers?.get(k) ?? ""]));
  try {
    await span(`process ${message.subject}`, { kind: SpanKind.CONSUMER, parent }, () =>
      send(message.json<ShipmentEvent>()),
    );
    message.ack();
  } catch (error) {
    log("warn", "email failed, trying again", { error: reason(error) });
    message.nak(5_000);
  }
}

// The consumer is declared for each batch, because a NATS server that restarted has lost it.
async function readBatch() {
  const manager = await jetstreamManager(nats);
  await manager.consumers.add(STREAM, {
    durable_name: CONSUMER,
    filter_subject: "shipments.*",
    ack_policy: AckPolicy.Explicit,
    ack_wait: nanos(30_000),
    max_deliver: 5,
  });
  const consumer = await jetstream(nats).consumers.get(STREAM, CONSUMER);
  for await (const message of await consumer.fetch({ max_messages: 10, expires: 10_000 })) await handle(message);
}

async function run() {
  log("info", "reading events");
  while (!stopping.signal.aborted) {
    try {
      await readBatch();
    } catch (error) {
      if (stopping.signal.aborted) return;
      log("warn", "cannot read events, trying again", { error: reason(error) });
      await sleep(2_000);
    }
  }
}

onStop(async () => {
  await nats.drain();
  valkey.disconnect();
});
await run();
