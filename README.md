# Loco examples

Complete applications that run on [Loco](https://github.com/team-loco/loco). Each directory is one application with its own `loco.yaml`, and one command builds and deploys it.

| Application | What it is | What it shows |
| --- | --- | --- |
| [Waybill](waybill/) | A courier service for a made-up city: get a price, book a parcel, watch it cross the map | Twelve services in Go, TypeScript and Python, a shared PostgreSQL, a cache, a queue, a scheduled job, a bucket, and two services that call each other |
| [Tremor](tremor/) | A map of recent earthquakes | No database: a scheduled job fills a bucket and the services read it. No Dockerfiles: Railpack builds all three languages |

## Loco features by example

| Feature | Where |
| --- | --- |
| Public service with autoscaling | `web` in both |
| Private service | `bookings`, `dispatch`, `fleet`, `pricing` and `documents` in Waybill, `api` in Tremor |
| Worker, a service without a port | `notifications` and `simulator` in Waybill |
| Several replicas | `bookings` in Waybill, `api` in Tremor |
| Build from a Dockerfile | Waybill. Several services share a Dockerfile and differ in `command` or `args`. Loco builds an image for each |
| Build with Railpack | Tremor |
| Prebuilt public image | `mail`, `valkey` and `nats` in Waybill |
| Scheduled job | `settlement` in Waybill, `collect` and `probe` in Tremor |
| Bucket with expiry rules | `files` in Waybill, `archive` in Tremor |
| Secrets | The three passwords in Waybill |
| References, such as `${{ api.PRIVATE_URL }}` | Every address in both files |
| Traces with OpenTelemetry, and JSON log lines that carry the trace | Every service and job we wrote |

Loco does not store metrics that an application sends, so the examples send none. Loco measures CPU, memory and requests itself.

## Deploy one

[Install the CLI](https://docs.loco.build/getting-started/install/), then sign in and clone this repository:

```sh
loco login
git clone https://github.com/team-loco/loco-examples.git
cd loco-examples
```

Two values in each `loco.yaml` belong to one installation: the region, `us-ca-1`, and the domain under `onloco.app`. `loco region list` prints your regions. Hostnames are shared by everyone on an installation, so pick one that is free. This sets both for Tremor:

```sh
cd tremor
sed -i.bak -e 's/us-ca-1/<your region>/' -e 's/tremor.onloco.app/<name>.<your app domain>/' loco.yaml
```

Create a workspace, check the plan and deploy:

```sh
loco workspace create tremor
loco infra plan --workspace tremor
loco deploy --workspace tremor --wait
```

Waybill also needs three secrets before its first deploy. Its [README](waybill/README.md#deploy) has the commands.

To remove an application with its data, delete its workspace:

```sh
loco workspace delete tremor --confirm-delete-apps
```

## The service map

Loco draws a line on the service map when a trace shows one resource calling another. A call counts in two cases:

- A client or producer span names the called resource's private hostname in `server.address`. HTTP clients and PostgreSQL drivers do this on their own once they are instrumented. This is how the databases get their lines, since they send no traces.
- A server or consumer span has a parent span in another resource. The `traceparent` header carries the parent over HTTP. For queues, the message has to carry it, which Waybill does in [`bus.go`](waybill/go/internal/bus/bus.go).

A bucket's address names the region's object store and not the bucket, so the examples wrap bucket calls in a span with the bucket's name in `peer.service`.

## License

[Apache License 2.0](LICENSE)
