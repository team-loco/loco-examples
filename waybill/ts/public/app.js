const main = document.querySelector("main");
const SVG = "http://www.w3.org/2000/svg";
const CITY_KM = 10;
const REFRESH_MS = 3000;

const statusText = {
  booked: "Waiting for a courier",
  assigned: "Courier on the way to pickup",
  picked_up: "On the way",
  delivered: "Delivered",
  cancelled: "Cancelled",
};

/** Builds an element. Children are text or nodes, so nothing a visitor types becomes HTML. */
function h(tag, attributes = {}, ...children) {
  const element = document.createElement(tag);
  fill(element, attributes, children);
  return element;
}

function s(tag, attributes = {}, ...children) {
  const element = document.createElementNS(SVG, tag);
  fill(element, attributes, children);
  return element;
}

function fill(element, attributes, children) {
  for (const [name, value] of Object.entries(attributes)) {
    if (typeof value === "function") element.addEventListener(name, value);
    else if (value !== false) element.setAttribute(name, value === true ? "" : value);
  }
  element.append(...children.filter((child) => child !== null));
}

async function api(path, { body, headers, method = body ? "POST" : "GET" } = {}) {
  const response = await fetch(`/api${path}`, {
    method,
    headers: { "content-type": "application/json", ...headers },
    ...(body ? { body: JSON.stringify(body) } : {}),
  }).catch(() => null);
  const answer = await response?.json().catch(() => null);
  if (!response?.ok) throw new Error(answer?.error ?? "Waybill is not answering. Check your connection and try again.");
  return answer;
}

const money = (cents) => `$${(cents / 100).toFixed(2)}`;
const time = (at) => new Date(at).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit" });
const errorText = (error) => h("p", { class: "error", role: "alert" }, error.message);

/** Shows a page, unless the visitor has left it while it loaded. */
function paint(signal, ...nodes) {
  if (!signal.aborted) main.replaceChildren(...nodes);
}

/** Runs draw now and every few seconds until the visitor leaves the page. */
function refresh(signal, draw) {
  const next = async () => {
    await draw();
    if (!signal.aborted) setTimeout(() => !signal.aborted && next(), REFRESH_MS);
  };
  void next();
}

const at = ({ x, y }) => [x, CITY_KM - y];

function cityMap(places) {
  const roads = [1.5, 3.2, 4.9, 6.6, 8.4].flatMap((km) => [
    s("path", { class: "road", d: `M1 ${km}H10` }),
    s("path", { class: "road", d: `M${km} 0V10` }),
  ]);
  const routes = s("g");
  const couriers = s("g");
  const marks = places.map((place) => {
    const [x, y] = at(place);
    const left = x > 8;
    return s(
      "g",
      {},
      s("circle", { class: "place", cx: x, cy: y, r: 0.08 }),
      s("text", { x: x + (left ? -0.16 : 0.16), y: y + 0.08, "text-anchor": left ? "end" : "start" }, place.name),
    );
  });
  const svg = s(
    "svg",
    { class: "map", viewBox: "0 0 10 10", role: "img", "aria-label": "Map of Port Alder with its couriers" },
    s("path", { class: "water", d: "M0 0H0.5C0.3 1.6 0.9 2.6 0.5 3.9S0.2 6 0.5 7.2 1 8.9 2.3 9.2 4.2 9.5 4.6 10H0Z" }),
    ...roads,
    ...marks,
    routes,
    couriers,
  );
  const markers = new Map();
  const update = (board) => {
    const shipments = new Map(board.shipments.map((shipment) => [shipment.id, shipment]));
    routes.replaceChildren();
    for (const courier of board.couriers) {
      if (!markers.has(courier.id)) {
        const marker = s("g", { class: "courier" }, s("circle", { r: 0.17 }), s("text", { x: 0.24, y: -0.14 }, courier.name));
        markers.set(courier.id, marker);
        couriers.append(marker);
      }
      const marker = markers.get(courier.id);
      const [x, y] = at(courier);
      marker.setAttribute("transform", `translate(${x} ${y})`);
      marker.classList.toggle("busy", courier.shipmentId !== null);
      const shipment = shipments.get(courier.shipmentId);
      if (!shipment || !["assigned", "picked_up"].includes(shipment.status)) continue;
      const stops = shipment.status === "assigned" ? [shipment.pickup, shipment.dropoff] : [shipment.dropoff];
      const points = [courier, ...stops].map((stop) => at(stop).join(" ")).join("L");
      routes.append(s("path", { class: "route", fill: "none", d: `M${points}` }));
    }
  };
  return { svg, update };
}

async function livePage(signal) {
  const map = cityMap(await api("/places"));
  const problem = h("div");
  const couriers = h("ul", { class: "couriers" });
  const rows = h("ul", { class: "rows" });
  paint(
    signal,
    h("h1", {}, "Parcels in Port Alder right now"),
    problem,
    h(
      "div",
      { class: "split" },
      h("section", { class: "panel" }, map.svg, couriers),
      h("section", { class: "panel" }, h("h2", {}, "Latest parcels"), h("div", { class: "scroll" }, rows)),
    ),
  );
  refresh(signal, async () => {
    try {
      const board = await api("/board");
      problem.replaceChildren();
      map.update(board);
      couriers.replaceChildren(
        ...board.couriers.map((courier) =>
          h("li", {}, h("strong", {}, courier.name), ` ${courier.vehicle}, `, h("span", { class: "muted" }, courier.shipmentId ? "busy" : "free")),
        ),
      );
      rows.replaceChildren(
        ...board.shipments.map((shipment) =>
          h(
            "li",
            {},
            h(
              "a",
              { href: `#/parcels/${shipment.id}` },
              h("strong", {}, shipment.id),
              h("span", { class: `status ${shipment.status}` }, statusText[shipment.status]),
              h("span", { class: "muted" }, `${shipment.pickup.name} to ${shipment.dropoff.name}`),
            ),
          ),
        ),
      );
      if (board.shipments.length === 0) rows.append(h("li", { class: "muted" }, "No parcels yet. Send the first one."));
    } catch (error) {
      problem.replaceChildren(errorText(error));
    }
  });
}

/** Runs a form's work with its button disabled and shows what went wrong under it. */
function submit(problem, work) {
  return async (event) => {
    event.preventDefault();
    const form = event.currentTarget;
    const button = form.querySelector("button");
    button.disabled = true;
    problem.replaceChildren();
    try {
      await work(Object.fromEntries(new FormData(form)));
    } catch (error) {
      problem.replaceChildren(errorText(error));
    } finally {
      button.disabled = false;
    }
  };
}

const field = (label, control) => h("label", {}, label, control);

async function sendPage(signal) {
  const places = await api("/places");
  const choice = (name, selected) =>
    h("select", { name }, ...places.map((place) => h("option", { value: place.id, selected: place.id === selected }, place.name)));
  const quoteProblem = h("div");
  const second = h("div");

  const showQuote = (quote) => {
    const bookProblem = h("div");
    const book = submit(bookProblem, async (person) => {
      // The quote can be booked once, so its ID makes a repeated click safe.
      const shipment = await api("/shipments", { body: { ...person, quoteId: quote.id }, headers: { "idempotency-key": quote.id } });
      location.hash = `#/parcels/${shipment.id}`;
    });
    second.replaceChildren(
      h(
        "section",
        { class: "panel stack" },
        h(
          "table",
          {},
          ...quote.lines.map((line) => h("tr", {}, h("td", {}, line.label), h("td", {}, money(line.cents)))),
          h("tr", { class: "total" }, h("td", {}, "Total"), h("td", {}, money(quote.priceCents))),
        ),
        h("p", { class: "muted" }, `This price holds until ${time(quote.expiresAt)}.`),
        h(
          "form",
          { submit: book },
          field("Your name", h("input", { name: "sender", required: true, maxlength: 60 })),
          field("Who is it for?", h("input", { name: "recipient", required: true, maxlength: 60 })),
          field("Their email, ending in @example.com", h("input", { name: "recipientEmail", type: "email", required: true, maxlength: 80, placeholder: "sam@example.com" })),
          h("button", {}, "Book the courier"),
          bookProblem,
        ),
      ),
    );
  };

  const getQuote = submit(quoteProblem, async ({ kilograms, ...request }) => {
    second.replaceChildren();
    showQuote(await api("/quotes", { body: { ...request, weightGrams: Math.round(Number(kilograms) * 1000) } }));
  });
  paint(
    signal,
    h("h1", {}, "Send a parcel across town"),
    h(
      "div",
      { class: "split" },
      h(
        "section",
        { class: "panel" },
        h(
          "form",
          { submit: getQuote },
          field("Pick up at", choice("pickup", "harbour-market")),
          field("Deliver to", choice("dropoff", "observatory")),
          h(
            "div",
            { class: "pair" },
            field("Weight in kg", h("input", { name: "kilograms", type: "number", min: 0.1, max: 25, step: 0.1, value: 1, required: true })),
            field("Service", h("select", { name: "service" }, h("option", { value: "standard" }, "Standard"), h("option", { value: "express" }, "Express"))),
          ),
          h("button", {}, "Get a price"),
          quoteProblem,
        ),
      ),
      second,
    ),
  );
}

async function parcelPage(signal, id) {
  const path = `/shipments/${encodeURIComponent(id)}`;
  const problem = h("div");
  const status = h("p", {});
  const timeline = h("ol", { class: "timeline" });
  const emails = h("div");
  const facts = h("table");
  const cancel = h("button", { class: "quiet", hidden: true, click: async () => {
    cancel.disabled = true;
    try {
      await api(`${path}/cancel`, { method: "POST" });
    } catch (error) {
      problem.replaceChildren(errorText(error));
    }
    cancel.disabled = false;
  } }, "Cancel this parcel");
  const draw = async () => {
    const [shipment, inbox] = await Promise.all([api(path), api(`${path}/emails`).catch(() => null)]);
    status.replaceChildren(h("strong", {}, statusText[shipment.status]), shipment.courier ? ` with ${shipment.courier.name}` : "");
    timeline.replaceChildren(
      ...shipment.timeline.map((step) => h("li", {}, h("strong", {}, statusText[step.status]), h("div", { class: "muted" }, time(step.at)))),
    );
    facts.replaceChildren(
      ...[
        ["From", `${shipment.sender}, ${shipment.pickup.name}`],
        ["To", `${shipment.recipient}, ${shipment.dropoff.name}`],
        ["Distance", `${shipment.distanceKm} km`],
        ["Weight", `${shipment.weightGrams / 1000} kg`],
        ["Price", money(shipment.priceCents)],
      ].map(([name, value]) => h("tr", {}, h("td", { class: "muted" }, name), h("td", {}, value))),
    );
    emails.replaceChildren(
      ...(inbox ?? []).map((email) => h("div", { class: "email" }, h("strong", {}, email.subject), h("p", { class: "muted" }, email.text))),
    );
    if (inbox === null) emails.replaceChildren(h("p", { class: "muted" }, "The emails cannot be loaded right now."));
    else if (inbox.length === 0) emails.replaceChildren(h("p", { class: "muted" }, "No emails yet."));
    cancel.hidden = shipment.status !== "booked";
  };
  await draw();
  paint(
    signal,
    h("h1", {}, `Parcel ${id}`),
    problem,
    h(
      "div",
      { class: "split" },
      h("section", { class: "panel stack" }, status, timeline, h("div", { class: "actions" }, h("a", { href: `/api${path}/label`, target: "_blank", rel: "noopener" }, "Open the shipping label"), cancel)),
      h("div", { class: "stack" }, h("section", { class: "panel" }, h("h2", {}, "Details"), facts), h("section", { class: "panel" }, h("h2", {}, "Emails to the recipient"), emails)),
    ),
  );
  refresh(signal, async () => {
    try {
      await draw();
      problem.replaceChildren();
    } catch (error) {
      problem.replaceChildren(errorText(error));
    }
  });
}

async function statementsPage(signal) {
  const statements = await api("/statements");
  paint(
    signal,
    h("h1", {}, "What couriers earned"),
    h(
      "section",
      { class: "panel narrow" },
      h("p", { class: "muted" }, "A few minutes after each hour, Waybill writes one CSV file with every courier’s deliveries and pay. Hours are in UTC."),
      statements.length === 0
        ? h("p", {}, "No hour has been settled yet.")
        : h("ul", { class: "rows" }, ...statements.map(({ name, url }) => h("li", {}, h("a", { href: url }, h("strong", {}, name), h("span", { class: "status" }, "Download"))))),
    ),
  );
}

let leave = new AbortController();

async function show() {
  leave.abort();
  leave = new AbortController();
  const { signal } = leave;
  const [page = "", id] = location.hash.replace(/^#\//, "").split("/");
  for (const link of document.querySelectorAll("nav a")) {
    link.toggleAttribute("aria-current", link.getAttribute("href") === `#/${page}`);
  }
  const pages = { "": livePage, send: sendPage, parcels: parcelPage, statements: statementsPage };
  main.replaceChildren(h("p", { class: "muted" }, "Loading…"));
  try {
    await (pages[page] ?? livePage)(signal, id ? decodeURIComponent(id) : "");
  } catch (error) {
    if (!signal.aborted) main.replaceChildren(errorText(error), h("p", {}, h("button", { click: show }, "Try again")));
  }
}

addEventListener("hashchange", show);
void show();
