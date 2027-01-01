import assert from "node:assert/strict";
import { test } from "node:test";

process.env.API_URL = "http://api.test";
const { filters } = await import("./filters.ts");
const { worldMap } = await import("./map.ts");
const { quakePage } = await import("./pages.ts");

const quake = {
  id: "us1",
  time: "2026-03-01T04:05:00Z",
  magnitude: 5.14,
  place: `<b>Fiji</b>`,
  longitude: 0,
  latitude: 0,
  depthKm: 540,
  url: "https://earthquake.usgs.gov/",
};

test("an address with an unknown filter shows the default", () => {
  assert.deepEqual(filters("30", "4.5"), { days: 30, magnitude: 4.5 });
  assert.deepEqual(filters("365", "x"), { days: 7, magnitude: 2.5 });
  assert.deepEqual(filters(undefined, undefined), { days: 7, magnitude: 2.5 });
});

test("the map puts the equator and the prime meridian in its middle", async () => {
  const svg = String(await worldMap([quake]));
  const [, x, y] = /cx="([\d.]+)"\s+cy="([\d.]+)"/.exec(svg) ?? [];
  assert.equal(Number(x), 480);
  assert.equal(Number(y), 245);
});

test("a place name cannot add markup to a page", async () => {
  const page = String(await quakePage({ ...quake, nearby: [] }));
  assert.ok(page.includes("&lt;b&gt;Fiji"));
  assert.ok(!page.includes("<b>Fiji"));
});
