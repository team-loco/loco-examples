// Web serves the pages and the public API. The services behind it have no public address.
import { env, log, onStop, reason } from "./telemetry.ts";

import { serve } from "@hono/node-server";
import { serveStatic } from "@hono/node-server/serve-static";
import { httpInstrumentationMiddleware } from "@hono/otel";
import { type Context, Hono } from "hono";
import { bodyLimit } from "hono/body-limit";
import { secureHeaders } from "hono/secure-headers";

import { ApiError, call, type Courier, type Place, type Shipment } from "./api.ts";
import { Budget } from "./budget.ts";

const bookings = env("BOOKINGS_URL");
const fleet = env("FLEET_URL");
const documents = env("DOCUMENTS_URL");
const mail = env("MAIL_URL");

// Anyone can reach this service, and nobody signs in. The budgets keep a visitor from filling the
// database.
const quoteBudget = new Budget(120);
const bookingBudget = new Budget(30);

const app = new Hono();

app.get("/healthz", (c) => c.json({ status: "ok" }));
app.use(httpInstrumentationMiddleware());
app.use(secureHeaders({ contentSecurityPolicy: { defaultSrc: ["'self'"] } }));
app.use("/api/*", bodyLimit({ maxSize: 16 * 1024 }));

app.onError((error, c) => {
  if (error instanceof ApiError && error.status < 500) {
    return c.json({ error: error.message }, error.status as 400);
  }
  log("error", "request failed", { path: c.req.path, error: reason(error) });
  return c.json({ error: "Something behind this page is not answering. Try again in a moment." }, 503);
});

async function body(c: Context): Promise<Record<string, unknown>> {
  const value: unknown = await c.req.json().catch(() => null);
  if (typeof value !== "object" || value === null) throw new ApiError(400, "Send a JSON object.");
  return value as Record<string, unknown>;
}

const shipmentUrl = (c: Context) => `${bookings}/shipments/${encodeURIComponent(c.req.param("id") ?? "")}`;

app.get("/api/places", async (c) => c.json(await call<Place[]>(`${bookings}/places`)));

app.post("/api/quotes", async (c) => {
  if (!quoteBudget.take()) throw new ApiError(429, "Too many quotes right now. Try again in a minute.");
  return c.json(await call<object>(`${bookings}/quotes`, { method: "POST", body: await body(c) }));
});

app.post("/api/shipments", async (c) => {
  const request = await body(c);
  if (!String(request.recipientEmail).endsWith("@example.com")) {
    throw new ApiError(400, "Use an address that ends in @example.com. This demo sends no real email.");
  }
  if (!bookingBudget.take()) throw new ApiError(429, "Too many bookings right now. Try again in a minute.");
  const headers = { "idempotency-key": c.req.header("idempotency-key") ?? "" };
  return c.json(await call<Shipment>(`${bookings}/shipments`, { method: "POST", body: request, headers }));
});

app.get("/api/board", async (c) => {
  const [shipments, couriers] = await Promise.all([
    call<Shipment[]>(`${bookings}/shipments`),
    call<Courier[]>(`${fleet}/couriers`),
  ]);
  // The board leaves out who sends what to whom.
  const open = shipments.map(({ id, status, service, pickup, dropoff, courier, bookedAt }) => ({
    id, status, service, pickup, dropoff, courier, bookedAt,
  }));
  return c.json({ shipments: open, couriers });
});

app.get("/api/shipments/:id", async (c) => c.json(await call<Shipment>(shipmentUrl(c))));

app.post("/api/shipments/:id/cancel", async (c) =>
  c.json(await call<Shipment>(`${shipmentUrl(c)}/cancel`, { method: "POST" })),
);

app.get("/api/shipments/:id/label", async (c) => {
  const { url } = await call<{ url: string }>(`${shipmentUrl(c)}/label`);
  return c.redirect(url);
});

interface MailSearch {
  messages: { ID: string; Subject: string; Snippet: string; Created: string }[];
}

app.get("/api/shipments/:id/emails", async (c) => {
  const { id } = await call<Shipment>(shipmentUrl(c));
  const query = new URLSearchParams({ query: `subject:"${id}"` });
  const { messages } = await call<MailSearch>(`${mail}/api/v1/search?${query}`);
  return c.json(messages.map((m) => ({ id: m.ID, subject: m.Subject, text: m.Snippet, at: m.Created })));
});

app.get("/api/statements", async (c) =>
  c.json(await call<{ name: string; url: string }[]>(`${documents}/statements`)),
);

app.all("/api/*", () => {
  throw new ApiError(404, "There is nothing at this address.");
});
app.use(serveStatic({ root: "./public" }));

const server = serve({ fetch: app.fetch, port: 8080 }, () => log("info", "listening", { port: 8080 }));
onStop(() => new Promise((resolve) => server.close(resolve)));
