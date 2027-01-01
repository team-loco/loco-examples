import os
from datetime import UTC, datetime

import pytest

os.environ.update(
    FLEET_URL="http://fleet.test",
    S3_BUCKET="test",
    BUCKET_RESOURCE="files",
    S3_ENDPOINT="http://s3.test",
    S3_REGION="test",
    S3_ACCESS_KEY_ID="test",
    S3_SECRET_ACCESS_KEY="test",
)

import documents
import pricing
import settlement


@pytest.mark.parametrize(
    ("grams", "service", "busy_share", "cents"),
    [
        # 350 for the collection and 6.2 km at 90 cents.
        (1_000, "standard", 0.0, 908),
        (1_001, "standard", 0.0, 1_108),
        (1_000, "express", 0.0, 1_362),
        (1_000, "standard", 0.7, 908),
        (1_000, "standard", 0.8, 1_090),
    ],
)
def test_price(grams, service, busy_share, cents):
    request = pricing.PriceRequest(
        pickup={"x": 0, "y": 0}, dropoff={"x": 3, "y": 4}, weightGrams=grams, service=service
    )
    answer = pricing.price(request, busy_share)
    assert answer.priceCents == cents
    assert sum(line.cents for line in answer.lines) == cents


def test_settlement_leaves_out_the_current_hour():
    hours = settlement.full_hours(datetime(2026, 1, 1, 2, 5, tzinfo=UTC))
    assert hours[0] == datetime(2025, 12, 31, 20, tzinfo=UTC)
    assert hours[-1] == datetime(2026, 1, 1, 1, tzinfo=UTC)


def test_statement_pays_couriers_their_share():
    assert settlement.statement([("amara", "Amara", 3, 2_705)]).splitlines() == [
        "courier_id,courier,deliveries,revenue,payout",
        "amara,Amara,3,27.05,18.93",
    ]


def test_label_prints_names_outside_latin_1():
    shipment = documents.Shipment(
        id="WB-ABCDEFGHIJ",
        service="express",
        sender="Zoë",
        recipient="山田",
        pickup={"name": "Ferry Terminal"},
        dropoff={"name": "Observatory"},
        weightGrams=1_200,
    )
    assert documents.render_label(shipment).startswith(b"%PDF")
