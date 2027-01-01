"""Probe is a job. Each run opens the site as a visitor would and fails when the site or its data is stale.

A failed run shows on the job in Loco, where an alert can watch for it.
"""

import logging
import os
from datetime import UTC, datetime, timedelta

import httpx
from opentelemetry import trace

log = logging.getLogger("probe")
log.setLevel(logging.INFO)

# The collector runs every 5 minutes. Three missed runs are a problem.
MAX_AGE = timedelta(minutes=20)


def problem(status: dict[str, str | int | None], now: datetime) -> str | None:
    if not status["quakes"] or not status["updatedAt"]:
        return "the site has no earthquakes"
    age = now - datetime.fromisoformat(str(status["updatedAt"]))
    if age > MAX_AGE:
        return f"the newest data is {age.total_seconds() / 60:.0f} minutes old"
    return None


def main() -> None:
    with (
        trace.get_tracer("tremor").start_as_current_span("probe site"),
        httpx.Client(base_url=os.environ["WEB_URL"], timeout=10) as site,
    ):
        site.get("/").raise_for_status()
        status = site.get("/status").raise_for_status().json()
        found = problem(status, datetime.now(UTC))
        if found:
            log.error(found)
            raise SystemExit(1)
        log.info("the site shows %d earthquakes, updated at %s", status["quakes"], status["updatedAt"])


if __name__ == "__main__":
    main()
