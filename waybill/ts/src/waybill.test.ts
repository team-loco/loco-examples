import assert from "node:assert/strict";
import { test } from "node:test";

import type { Shipment } from "./api.ts";
import { Budget } from "./budget.ts";
import { emailFor } from "./email.ts";
import { travel } from "./travel.ts";

test("a budget refuses calls until time has earned more", () => {
  const budget = new Budget(2, 0);
  assert.deepEqual([budget.take(0), budget.take(0), budget.take(0)], [true, true, false]);
  assert.equal(budget.take(29_000), false);
  assert.equal(budget.take(31_000), true);
});

test("an idle budget holds one minute of calls", () => {
  const budget = new Budget(2, 0);
  const hour = 3_600_000;
  assert.deepEqual([budget.take(hour), budget.take(hour), budget.take(hour)], [true, true, false]);
});

test("a courier stops at the target instead of passing it", () => {
  assert.deepEqual(travel({ x: 0, y: 0 }, { x: 3, y: 4 }, 2.5), { x: 1.5, y: 2, arrived: false });
  assert.deepEqual(travel({ x: 0, y: 0 }, { x: 3, y: 4 }, 6), { x: 3, y: 4, arrived: true });
});

test("the recipient hears about a pickup and not about the courier choice", () => {
  const place = { id: "a", name: "Observatory", x: 0, y: 0 };
  const shipment: Shipment = {
    id: "WB-ABCDEFGHIJ",
    status: "picked_up",
    service: "standard",
    sender: "Ada",
    recipient: "Lin",
    recipientEmail: "lin@example.com",
    pickup: place,
    dropoff: place,
    weightGrams: 1,
    distanceKm: 1,
    priceCents: 1,
    courier: { id: "amara", name: "Amara" },
    bookedAt: "",
  };
  const email = emailFor(shipment);
  assert.match(email?.subject ?? "", /WB-ABCDEFGHIJ/);
  assert.match(email?.text ?? "", /Amara has your parcel/);
  assert.equal(emailFor({ ...shipment, status: "assigned" }), null);
});
