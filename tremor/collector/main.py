"""Collect is a job. Each run copies earthquakes from the US Geological Survey into a bucket.

The bucket holds one object per UTC day, and the bucket is the only store. A run writes whole days: today and
yesterday, which still change, and any of the last 30 days that is missing. So the first run fills an empty
bucket, and a run that fails halfway is finished by the next one.
"""

import json
import logging
import os
from datetime import UTC, date, datetime, timedelta
from typing import Any

import boto3
import httpx
from botocore.config import Config
from opentelemetry import trace

log = logging.getLogger("collect")
log.setLevel(logging.INFO)
tracer = trace.get_tracer("tremor")

FEED = "https://earthquake.usgs.gov/fdsnws/event/1/query"
KEPT_DAYS = 30
FOLDER = "days/"


def days_to_write(today: date, stored: set[str]) -> list[date]:
    """The newest days first, so that fresh data never waits for old data."""
    days = [today - timedelta(days=back) for back in range(KEPT_DAYS)]
    return days[:2] + [day for day in days[2:] if object_key(day) not in stored]


def object_key(day: date) -> str:
    return f"{FOLDER}{day.isoformat()}.json"


def quakes(feed: dict[str, Any]) -> list[dict[str, Any]]:
    """Reduces the feed to what api reads. api/catalog.go declares the same fields; change both together."""
    found = []
    for feature in feed["features"]:
        properties = feature["properties"]
        longitude, latitude, depth = feature["geometry"]["coordinates"]
        # The first reports of an event can lack a magnitude or a depth. A later run picks them up.
        if properties["type"] != "earthquake" or properties["mag"] is None or depth is None:
            continue
        found.append(
            {
                "id": feature["id"],
                "time": datetime.fromtimestamp(properties["time"] / 1000, UTC).isoformat(),
                "magnitude": properties["mag"],
                "place": properties["place"] or "Unknown place",
                "longitude": longitude,
                "latitude": latitude,
                "depthKm": depth,
                "url": properties["url"],
            }
        )
    return sorted(found, key=lambda quake: quake["time"])


def main() -> None:
    bucket = os.environ["S3_BUCKET"]
    s3 = boto3.client(
        "s3",
        endpoint_url=os.environ["S3_ENDPOINT"],
        region_name=os.environ["S3_REGION"],
        aws_access_key_id=os.environ["S3_ACCESS_KEY_ID"],
        aws_secret_access_key=os.environ["S3_SECRET_ACCESS_KEY"],
        config=Config(connect_timeout=5, read_timeout=20),
    )
    # peer.service names the bucket, which draws the line to it on Loco's service map.
    in_bucket = {"kind": trace.SpanKind.CLIENT, "attributes": {"peer.service": os.environ["BUCKET_RESOURCE"]}}
    with tracer.start_as_current_span("collect earthquakes"), httpx.Client(timeout=30) as usgs:
        with tracer.start_as_current_span("list days", **in_bucket):
            stored = s3.list_objects_v2(Bucket=bucket, Prefix=FOLDER).get("Contents", [])
        for day in days_to_write(datetime.now(UTC).date(), {item["Key"] for item in stored}):
            response = usgs.get(
                FEED,
                params={
                    "format": "geojson",
                    "starttime": day.isoformat(),
                    "endtime": (day + timedelta(days=1)).isoformat(),
                },
            )
            response.raise_for_status()
            found = quakes(response.json())
            with tracer.start_as_current_span("store day", **in_bucket):
                s3.put_object(
                    Bucket=bucket,
                    Key=object_key(day),
                    Body=json.dumps(found, ensure_ascii=False).encode(),
                    ContentType="application/json",
                )
            log.info("%s: %d earthquakes", day, len(found))


if __name__ == "__main__":
    main()
