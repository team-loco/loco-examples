import { html } from "hono/html";
import type { HtmlEscapedString } from "hono/utils/html";

import type { Details, Quake, Search } from "./api.ts";
import { dayChoices, type Filters, magnitudeChoices } from "./filters.ts";
import { depthClass, worldMap } from "./map.ts";

type Html = HtmlEscapedString | Promise<HtmlEscapedString>;

const LISTED = 50;

const when = new Intl.DateTimeFormat("en", { dateStyle: "medium", timeStyle: "short", timeZone: "UTC" });
const weekday = new Intl.DateTimeFormat("en", { month: "short", day: "numeric", timeZone: "UTC" });
const utc = (time: string) => html`<time datetime="${time}">${when.format(new Date(time))} UTC</time>`;

const dayLabel = (days: number) => (days === 1 ? "Today" : `Last ${days} days`);
const magnitudeLabel = (magnitude: number) => (magnitude === 0 ? "All" : `${magnitude} and up`);

const layout = (title: string, body: Html) => html`<!doctype html>
  <html lang="en">
    <head>
      <meta charset="utf-8" />
      <meta name="viewport" content="width=device-width, initial-scale=1" />
      <title>${title}</title>
      <link rel="icon" href="/icon.svg" type="image/svg+xml" />
      <link rel="stylesheet" href="/style.css" />
    </head>
    <body>
      <header><a href="/">Tremor</a></header>
      <main>${body}</main>
      <footer>
        Data from the <a href="https://earthquake.usgs.gov/">US Geological Survey</a>, copied every 5 minutes.
      </footer>
    </body>
  </html>`;

const row = (quake: Quake) => html`<li>
  <a href="/quakes/${quake.id}">
    <strong class="${depthClass(quake.depthKm)}">${quake.magnitude.toFixed(1)}</strong>
    <span>${quake.place}</span>
    <span class="muted">${utc(quake.time)}</span>
  </a>
</li>`;

function perDay(counts: Search["perDay"]) {
  const most = Math.max(1, ...counts.map(({ count }) => count));
  const width = 100 / counts.length;
  return html`<svg class="days" viewBox="0 0 100 24" preserveAspectRatio="none" role="img" aria-label="Earthquakes per day">
      ${counts.map(({ day, count }, i) => {
        const height = (count / most) * 24;
        return html`<rect x="${i * width + width * 0.1}" y="${24 - height}" width="${width * 0.8}" height="${height}">
          <title>${weekday.format(new Date(day))}: ${count}</title>
        </rect>`;
      })}
    </svg>
    <p class="ends muted">
      <span>${weekday.format(new Date(counts[0]?.day ?? 0))}</span><span>${weekday.format(new Date(counts.at(-1)?.day ?? 0))}</span>
    </p>`;
}

const choice = (name: string, label: string, choices: number[], current: number, text: (value: number) => string) =>
  html`<label
    >${label}
    <select name="${name}">
      ${choices.map((value) => html`<option value="${value}" ${value === current ? "selected" : ""}>${text(value)}</option>`)}
    </select></label
  >`;

export const homePage = (found: Search, { days, magnitude }: Filters) =>
  layout(
    "Tremor: recent earthquakes",
    html`<div class="top">
        <h1>${found.total} ${found.total === 1 ? "earthquake" : "earthquakes"}</h1>
        <form>
          ${choice("days", "Period", dayChoices, days, dayLabel)}
          ${choice("magnitude", "Magnitude", magnitudeChoices, magnitude, magnitudeLabel)}
          <button>Show</button>
        </form>
      </div>
      ${worldMap(found.quakes)}
      <ul class="legend">
        <li class="shallow">Less than 70 km deep</li>
        <li class="middle">70 to 300 km</li>
        <li class="deep">Deeper than 300 km</li>
      </ul>
      ${found.total > found.quakes.length ? html`<p class="muted">The map shows the newest ${found.quakes.length}.</p>` : ""}
      <div class="columns">
        <section>
          <h2>Newest</h2>
          ${found.quakes.length === 0
            ? html`<p>None match. Pick a longer period or a lower magnitude.</p>`
            : html`<ul class="quakes">
                ${found.quakes.slice(0, LISTED).map(row)}
              </ul>`}
        </section>
        <div>
          ${found.strongest
            ? html`<section>
                <h2>Strongest</h2>
                <ul class="quakes">
                  ${row(found.strongest)}
                </ul>
              </section>`
            : ""}
          <section>
            <h2>Per day</h2>
            ${perDay(found.perDay)}
          </section>
          ${found.updatedAt ? html`<p class="muted">Updated ${utc(found.updatedAt)}</p>` : ""}
        </div>
      </div>`,
  );

export const quakePage = (quake: Details) =>
  layout(
    `Magnitude ${quake.magnitude.toFixed(1)}, ${quake.place}`,
    html`<h1>Magnitude ${quake.magnitude.toFixed(1)}, ${quake.place}</h1>
      ${worldMap(quake.nearby, quake)}
      <div class="columns">
        <section>
          <h2>Within 100 km in the last 30 days</h2>
          ${quake.nearby.length === 0
            ? html`<p>No others.</p>`
            : html`<ul class="quakes">
                ${quake.nearby.map(row)}
              </ul>`}
        </section>
        <section>
          <h2>Details</h2>
          <dl>
            <dt>Time</dt>
            <dd>${utc(quake.time)}</dd>
            <dt>Depth</dt>
            <dd>${quake.depthKm.toFixed(1)} km</dd>
            <dt>Position</dt>
            <dd>${quake.latitude.toFixed(2)}, ${quake.longitude.toFixed(2)}</dd>
          </dl>
          <p><a href="${quake.url}">Open at the USGS</a></p>
        </section>
      </div>`,
  );

export const messagePage = (title: string, text: string) =>
  layout(title, html`<h1>${title}</h1><p>${text}</p><p><a href="/">See recent earthquakes</a></p>`);
