"""Settlement is a job. Each run works out what couriers earned in the past hours.

It looks back several hours, so an hour that a failed or missed run skipped is settled by the next one.
Documents keeps the first statement of an hour, which makes a repeated run harmless.
"""

import csv
import io
import logging
import os
from datetime import UTC, datetime, timedelta

import httpx
import psycopg
from opentelemetry import trace

log = logging.getLogger("settlement")
log.setLevel(logging.INFO)

HOURS = 6
COURIER_SHARE_PERCENT = 70

# A delivered shipment never changes again, so updated_at is when it was delivered.
DELIVERIES = """
SELECT courier_id, courier_name, count(*), sum(price_cents)
FROM bookings.shipments
WHERE status = 'delivered' AND updated_at >= %s AND updated_at < %s
GROUP BY courier_id, courier_name
ORDER BY courier_id
"""


def full_hours(now: datetime) -> list[datetime]:
    """The starts of the past hours, oldest first. The current hour is not over and is left out."""
    current = now.replace(minute=0, second=0, microsecond=0)
    return [current - timedelta(hours=back) for back in range(HOURS, 0, -1)]


def dollars(cents: int) -> str:
    return f"{cents // 100}.{cents % 100:02d}"


def statement(rows: list[tuple[str, str, int, int]]) -> str:
    output = io.StringIO()
    writer = csv.writer(output, lineterminator="\n")
    writer.writerow(["courier_id", "courier", "deliveries", "revenue", "payout"])
    for courier_id, name, deliveries, revenue in rows:
        payout = revenue * COURIER_SHARE_PERCENT // 100
        writer.writerow([courier_id, name, deliveries, dollars(revenue), dollars(payout)])
    return output.getvalue()


def main() -> None:
    with (
        trace.get_tracer("waybill").start_as_current_span("settle couriers"),
        psycopg.connect(os.environ["DATABASE_URL"], connect_timeout=5) as db,
        httpx.Client(base_url=os.environ["DOCUMENTS_URL"], timeout=10) as documents,
    ):
        for hour in full_hours(datetime.now(UTC)):
            rows = db.execute(DELIVERIES, (hour, hour + timedelta(hours=1))).fetchall()
            period = hour.strftime("%Y-%m-%dT%H")
            if not rows:
                log.info("%s: no deliveries", period)
                continue
            response = documents.put(
                f"/statements/{period}", content=statement(rows), headers={"Content-Type": "text/csv"}
            )
            response.raise_for_status()
            result = "saved" if response.json()["stored"] else "already settled"
            log.info("%s: %d couriers, %s", period, len(rows), result)


if __name__ == "__main__":
    main()
