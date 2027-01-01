# Tremor

Tremor maps the earthquakes of the last 30 days, with data from the [US Geological Survey](https://earthquake.usgs.gov/fdsnws/event/1/). It keeps everything in a bucket and needs no database.

```mermaid
flowchart LR
  usgs([USGS]) --> collect --> archive[(archive)] --> api --> web
  probe --> web
```

| Resource | Language | What it does |
| --- | --- | --- |
| `collect` | Python | A job that runs every 5 minutes and writes one object per UTC day to the bucket |
| `archive` | bucket | The only store. Objects expire after 31 days |
| `api` | Go | Two replicas that hold the whole archive in memory and check the bucket for changes every minute |
| `web` | TypeScript | The public site. It renders pages and the map on the server and works without JavaScript |
| `probe` | Python | A job that opens the site every 5 minutes and fails when it is down or its data is older than 20 minutes. Loco can report a failed run with its `job.run.failed` [webhook](https://docs.loco.build/operations/webhooks/) |

## Why a bucket is enough

- Only `collect` writes, and it writes whole days. Running it twice gives the same result, and there is nothing to merge or lock.
- It writes today and yesterday each time, because the USGS still corrects recent events, and any older day that is missing. The first run fills an empty bucket.
- `api` can restart or scale at any time, because a replica loads the archive before it takes traffic: its health check fails until the first read is done.
- If the bucket or the USGS is unreachable, the site keeps showing the last data it read.

This suits data that fits in memory and has one writer. 30 days of earthquakes are about 2 MB.

## Deploy

Set your region and hostname in `loco.yaml` as the [main README](../README.md#deploy-one) describes. Then run these from this directory:

```sh
loco workspace create tremor
loco deploy --workspace tremor --wait
loco resource run collect --workspace tremor --wait
```

The last command fills the bucket without waiting for the schedule. The map shows the data within a minute.

There are no Dockerfiles. [Railpack](https://railpack.com) recognises each directory by its `package.json`, `go.mod` or `pyproject.toml`. It takes the Node.js and Go versions from there and the Python version from `.python-version`. The two jobs share one directory and differ in `args`, which replaces the start command.

## Work on it

```sh
(cd api && go test ./...)
(cd collector && uv run pytest)
(cd web && npm ci && npm run check && npm test)
```
