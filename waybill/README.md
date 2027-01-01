# Waybill

Waybill is a courier service for Port Alder, a made-up city 10 km across. You get a price, book a parcel and watch a courier carry it over a live map. Simulated customers and couriers keep the city busy.

```mermaid
flowchart LR
  simulator --> web & bookings & fleet
  web --> bookings & fleet & documents & mail
  bookings --> pricing & documents & postgres & nats
  bookings -. events .-> dispatch & notifications
  pricing --> fleet
  dispatch --> bookings
  dispatch <--> fleet
  fleet --> postgres & valkey
  notifications --> mail & valkey
  documents --> files[(files)]
  settlement --> postgres & documents
```

| Resource | Language | What it does |
| --- | --- | --- |
| `web` | TypeScript | The public site and API. The only resource with a public address |
| `bookings` | Go | Owns quotes, shipments and their history |
| `dispatch` | Go | Gives each booked shipment to a courier. Stores nothing |
| `fleet` | Go | Knows which couriers are free and where they are |
| `pricing` | Python | Prices a delivery, with a surcharge when most couriers are busy |
| `documents` | Python | Prints PDF labels and hands out links that expire. The only service with the bucket's keys |
| `notifications` | TypeScript | A worker that emails recipients |
| `simulator` | TypeScript | A worker that plays the customers and the couriers |
| `settlement` | Python | A job that writes each hour's courier pay to a CSV file, 5 minutes past the hour |
| `files` | bucket | Labels for 7 days, pay statements for 90 |
| `mail` | [Mailpit](https://mailpit.axllent.org/) | Catches the emails. None leaves the environment |
| `postgres` | PostgreSQL | One database, with a schema each for `bookings` and `fleet` |
| `valkey` | Valkey | Courier positions, and which emails were sent |
| `nats` | NATS JetStream | Carries shipment events |

## What happens to a parcel

1. `web` asks `bookings` for a quote. `bookings` gets the price from `pricing` and saves it for 10 minutes.
2. Booking the quote inserts the shipment and an event in one transaction. The request carries an `Idempotency-Key`, so a repeated request returns the same shipment.
3. `bookings` publishes the saved event to NATS. An event is not lost when NATS is down, and none is sent for a booking that failed.
4. `dispatch` reads the event and asks `fleet` for the nearest free courier who can carry the weight, then tells `bookings`.
5. The courier, played by `simulator`, reports positions to `fleet` and marks the pickup and the delivery in `bookings`.
6. `fleet` tells `dispatch` when the courier is free again, and `dispatch` gives them the oldest waiting shipment they can carry. This is why the two call each other.

## Deploy

Set your region and hostname in `loco.yaml` as the [main README](../README.md#deploy-one) describes. Then run these from this directory:

```sh
loco workspace create waybill
for name in POSTGRES_PASSWORD VALKEY_PASSWORD NATS_TOKEN; do
  openssl rand -hex 24 | tr -d '\n' | loco secret set --workspace waybill "$name"
done
loco deploy --workspace waybill --wait
```

The passwords become part of connection addresses, so use letters and digits only.

Everything together requests 1.3 CPU cores and about 1.6 GiB of memory, plus 0.1 cores and 192 MiB while the job runs. Run the job without waiting for its schedule:

```sh
loco resource run settlement --workspace waybill --wait
```

## The databases lose their data

Loco has no volumes yet. PostgreSQL, Valkey and NATS run as ordinary services, other services reach them by address, and their data lives inside the container. **Every restart, redeploy or move of `postgres` deletes all shipments.** Do not keep data you need this way. To use a database that lasts, run one elsewhere, store its address as a secret and set `DATABASE_URL: ${{ secrets.DATABASE_URL }}` for `bookings`, `fleet` and `settlement`.

Waybill recovers from such a restart by itself:

- **PostgreSQL.** `bookings` and `fleet` create their tables and the courier roster on every new connection, in [`postgres.go`](go/internal/postgres/postgres.go). A restart closes all connections, so the next query finds the tables again.
- **NATS.** Streams and consumers are declared again when they are missing. Every 30 seconds `dispatch` also asks `bookings` for shipments still waiting, which covers events that were lost.
- **Valkey.** Couriers report a new position within 30 seconds. Until then `fleet` gives out couriers without regard to distance.

The health checks test only that a process answers. If they tested the database, Loco would restart healthy services whenever the database was down.

## Limits

Labels print names in Western European letters. Any other character becomes `?`.

There is no sign-in. Anyone with the address can open any parcel. The site accepts 10 bookings a minute and only `@example.com` addresses, and `bookings` refuses new parcels while 40 wait for a courier. Put authentication in front of it before you build on it.

## Work on it

```sh
(cd go && go test ./...)
(cd python && uv run pytest)
(cd ts && npm ci && npm run check && npm test)
```

The Go tests that need a database run when `TEST_DATABASE_URL` points to an empty PostgreSQL 18. Run them with `-p 1`.
