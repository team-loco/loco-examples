// Simulator stands in for the people of Port Alder. Its customers book through the public API, and its
// couriers do what a courier's phone would: report a position, pick up, deliver.
import { env, log, onStop, reason, sleep, span, stopping } from "./telemetry.ts";

import { ApiError, call, type Courier, type Place, type Shipment } from "./api.ts";
import { travel } from "./travel.ts";

const web = env("WEB_URL");
const bookings = env("BOOKINGS_URL");
const fleet = env("FLEET_URL");

const TICK_MS = 5_000;
// A courier crosses the city in about 3 minutes, faster than life, so that a visitor sees deliveries.
const KM_PER_TICK = 0.3;
// A free courier reports every sixth tick.
const IDLE_TICKS = 6;
const BOOKING_MS = { min: 30_000, max: 60_000 };

const names = ["Ines", "Jonas", "Keiko", "Luca", "Maya", "Noor", "Oskar", "Priya", "Quinn", "Rosa", "Sami", "Tove"];

function pick<T>(items: readonly T[]): T {
  const item = items[Math.floor(Math.random() * items.length)];
  if (item === undefined) throw new Error("cannot pick from an empty list");
  return item;
}

const between = (min: number, max: number) => min + Math.random() * (max - min);

async function book() {
  const places = await call<Place[]>(`${web}/api/places`);
  const pickup = pick(places);
  const dropoff = pick(places.filter((place) => place.id !== pickup.id));
  const quote = await call<{ id: string }>(`${web}/api/quotes`, {
    method: "POST",
    body: {
      pickup: pickup.id,
      dropoff: dropoff.id,
      // Most parcels are light enough for a bike.
      weightGrams: Math.round(Math.random() < 0.7 ? between(200, 5_000) : between(6_000, 25_000)),
      service: Math.random() < 0.3 ? "express" : "standard",
    },
  });
  const [sender, recipient] = [pick(names), pick(names)];
  const shipment = await call<Shipment>(`${web}/api/shipments`, {
    method: "POST",
    headers: { "idempotency-key": quote.id },
    body: { quoteId: quote.id, sender, recipient, recipientEmail: `${recipient.toLowerCase()}@example.com` },
  });
  log("info", "booked a parcel", { shipment: shipment.id });
  const label = await fetch(`${web}/api/shipments/${shipment.id}/label`, { redirect: "manual" });
  await label.body?.cancel();
  if (label.status !== 302) throw new Error(`label answered ${label.status}`);
}

async function customers() {
  while (!stopping.signal.aborted) {
    await sleep(between(BOOKING_MS.min, BOOKING_MS.max));
    if (stopping.signal.aborted) return;
    await span("customer books a parcel", {}, book).catch((error) =>
      log("warn", "booking failed", { error: reason(error) }),
    );
  }
}

async function findShipment(id: string): Promise<Shipment | null> {
  try {
    return await call<Shipment>(`${bookings}/shipments/${id}`);
  } catch (error) {
    if (error instanceof ApiError && error.status === 404) return null;
    throw error;
  }
}

const report = (courier: Courier, at: { x: number; y: number }) =>
  call(`${fleet}/couriers/${courier.id}/position`, { method: "PUT", body: { x: at.x, y: at.y } });

const release = (courier: Courier) =>
  call(`${fleet}/couriers/${courier.id}/release`, { method: "POST", body: { shipmentId: courier.shipmentId } });

/** Takes a courier one tick further. The state lives in fleet and bookings, so a restart loses nothing. */
async function work(courier: Courier, shipmentId: string) {
  const shipment = await findShipment(shipmentId);
  // Dispatch reserves the courier first and assigns the shipment a moment later.
  if (shipment?.status === "booked") return;
  const carrying = shipment?.status === "picked_up";
  if (shipment === null || shipment.courier?.id !== courier.id || !(carrying || shipment.status === "assigned")) {
    await release(courier);
    return;
  }
  const next = travel(courier, carrying ? shipment.dropoff : shipment.pickup, KM_PER_TICK);
  await report(courier, next);
  if (!next.arrived) return;
  await call(`${bookings}/shipments/${shipment.id}/${carrying ? "deliver" : "pickup"}`, { method: "POST" });
  log("info", carrying ? "delivered a parcel" : "picked up a parcel", { shipment: shipment.id, courier: courier.id });
  if (carrying) await release(courier);
}

async function couriers() {
  for (let tick = 0; !stopping.signal.aborted; tick++) {
    await span("couriers move", {}, async () => {
      const all = await call<Courier[]>(`${fleet}/couriers`);
      const moves = all.map(async (courier) => {
        if (courier.shipmentId !== null) await work(courier, courier.shipmentId);
        else if (tick % IDLE_TICKS === 0) await report(courier, courier);
      });
      const failed = (await Promise.allSettled(moves)).filter((move) => move.status === "rejected");
      if (failed[0]) throw new Error(`${failed.length} couriers are stuck: ${reason(failed[0].reason)}`);
    }).catch((error) => log("warn", "couriers did not move", { error: reason(error) }));
    await sleep(TICK_MS);
  }
}

const running = Promise.all([customers(), couriers()]);
onStop(() => running);
