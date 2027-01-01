// Web renders every page on the server. The pages work without JavaScript.
import { log, sdk } from "./telemetry.ts";

import { serve } from "@hono/node-server";
import { serveStatic } from "@hono/node-server/serve-static";
import { httpInstrumentationMiddleware } from "@hono/otel";
import { Hono } from "hono";
import { secureHeaders } from "hono/secure-headers";

import { details, NotFound, search } from "./api.ts";
import { filters } from "./filters.ts";
import { homePage, messagePage, quakePage } from "./pages.ts";

const app = new Hono();

app.get("/healthz", (c) => c.json({ status: "ok" }));
app.use(httpInstrumentationMiddleware());
app.use(secureHeaders({ contentSecurityPolicy: { defaultSrc: ["'self'"] } }));

app.onError((error, c) => {
  log("error", "page failed", { path: c.req.path, error: error.message });
  return c.html(messagePage("The data is not available", "Try again in a moment."), 503);
});
app.notFound((c) => c.html(messagePage("Page not found", "There is nothing at this address."), 404));

app.get("/", async (c) => {
  const chosen = filters(c.req.query("days"), c.req.query("magnitude"));
  return c.html(homePage(await search(chosen.days, chosen.magnitude), chosen));
});

app.get("/quakes/:id", async (c) => {
  try {
    return c.html(quakePage(await details(c.req.param("id"))));
  } catch (error) {
    if (!(error instanceof NotFound)) throw error;
    return c.html(messagePage("Earthquake not found", "Tremor keeps the last 30 days."), 404);
  }
});

// The probe job reads how fresh the data is.
app.get("/status", async (c) => {
  const { total, updatedAt } = await search(30, 0);
  return c.json({ quakes: total, updatedAt });
});

app.use(serveStatic({ root: "./public" }));

const server = serve({ fetch: app.fetch, port: 8080 }, () => log("info", "listening", { port: 8080 }));

process.once("SIGTERM", () => {
  server.close(async () => {
    await sdk.shutdown();
    process.exit();
  });
});
