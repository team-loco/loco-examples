import { geoGraticule10, geoNaturalEarth1, geoPath } from "d3-geo";
import { html } from "hono/html";
import { feature } from "topojson-client";
import type { GeometryCollection, Topology } from "topojson-specification";
import land from "world-atlas/land-110m.json" with { type: "json" };

import type { Quake } from "./api.ts";

const WIDTH = 960;
const HEIGHT = 490;

const topology = land as unknown as Topology<{ land: GeometryCollection }>;
const projection = geoNaturalEarth1().fitSize([WIDTH, HEIGHT], { type: "Sphere" });
const path = geoPath(projection).digits(1);
const outline = {
  sphere: path({ type: "Sphere" }) ?? "",
  grid: path(geoGraticule10()) ?? "",
  land: path(feature(topology, topology.objects.land)) ?? "",
};

/** Shallow earthquakes do the most damage, so the map tells them apart. */
export const depthClass = (km: number) => (km < 70 ? "shallow" : km < 300 ? "middle" : "deep");

/** Each whole magnitude makes the dot 1.6 times as wide. */
export const radius = (magnitude: number) => Math.max(1.5, 1.2 * 1.6 ** (magnitude - 2));

function dot(quake: Quake, selected: boolean) {
  const [x, y] = projection([quake.longitude, quake.latitude]) ?? [0, 0];
  return html`<a href="/quakes/${quake.id}"
    ><circle
      class="${depthClass(quake.depthKm)}${selected ? " selected" : ""}"
      cx="${x.toFixed(1)}"
      cy="${y.toFixed(1)}"
      r="${radius(quake.magnitude).toFixed(1)}"
    ><title>${quake.magnitude.toFixed(1)}, ${quake.place}</title></circle></a
  >`;
}

/** Small dots are drawn last, so that a large one never hides them. */
export function worldMap(quakes: Quake[], selected?: Quake) {
  const ordered = quakes.toSorted((a, b) => b.magnitude - a.magnitude);
  return html`<svg class="world" viewBox="0 0 ${WIDTH} ${HEIGHT}" role="img" aria-label="World map of earthquakes">
    <path class="sea" d="${outline.sphere}" />
    <path class="grid" d="${outline.grid}" />
    <path class="land" d="${outline.land}" />
    ${ordered.map((quake) => dot(quake, false))} ${selected ? dot(selected, true) : ""}
  </svg>`;
}
