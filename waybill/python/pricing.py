"""Pricing turns a pickup, a dropoff, a weight and a service level into a price."""

import logging
import math
import os
import time
from typing import Literal

import httpx
from fastapi import FastAPI
from pydantic import BaseModel, Field

log = logging.getLogger("pricing")
log.setLevel(logging.INFO)

FLEET_URL = os.environ["FLEET_URL"]

BASE_CENTS = 350
CENTS_PER_KM = 90
# A parcel costs the amount of the first limit it does not exceed.
WEIGHT_CENTS = [(1_000, 0), (5_000, 200), (10_000, 500), (25_000, 1_100)]
EXPRESS_RATE = 0.5
# Above this share of busy couriers, a delivery costs more.
BUSY_SHARE = 0.7
BUSY_RATE = 0.2
# Streets are longer than the straight line between two places.
STREET_FACTOR = 1.25
UTILISATION_SECONDS = 10


class Point(BaseModel):
    x: float
    y: float


class PriceRequest(BaseModel):
    pickup: Point
    dropoff: Point
    weightGrams: int = Field(gt=0, le=WEIGHT_CENTS[-1][0])
    service: Literal["standard", "express"]


class Line(BaseModel):
    label: str
    cents: int


class Price(BaseModel):
    distanceKm: float
    priceCents: int
    lines: list[Line]


def price(request: PriceRequest, busy_share: float) -> Price:
    straight = math.dist((request.pickup.x, request.pickup.y), (request.dropoff.x, request.dropoff.y))
    distance = round(straight * STREET_FACTOR, 1)
    lines = [
        Line(label="Collection", cents=BASE_CENTS),
        Line(label=f"Distance, {distance} km", cents=round(distance * CENTS_PER_KM)),
    ]
    weight = next(cents for limit, cents in WEIGHT_CENTS if request.weightGrams <= limit)
    if weight:
        lines.append(Line(label="Weight", cents=weight))
    subtotal = sum(line.cents for line in lines)
    if request.service == "express":
        lines.append(Line(label="Express", cents=round(subtotal * EXPRESS_RATE)))
    if busy_share > BUSY_SHARE:
        lines.append(Line(label="Busy period", cents=round(subtotal * BUSY_RATE)))
    return Price(distanceKm=distance, priceCents=sum(line.cents for line in lines), lines=lines)


class Utilisation:
    """The share of busy couriers, read from fleet at most every few seconds."""

    def __init__(self) -> None:
        self.client = httpx.AsyncClient(base_url=FLEET_URL, timeout=1)
        self.share = 0.0
        self.read_at = -math.inf

    async def busy_share(self) -> float:
        if time.monotonic() - self.read_at < UTILISATION_SECONDS:
            return self.share
        try:
            response = await self.client.get("/utilisation")
            response.raise_for_status()
            couriers = response.json()
            self.share = couriers["busy"] / couriers["total"]
        except httpx.HTTPError as error:
            # A quote without the busy surcharge is better than no quote.
            log.warning("fleet did not answer, pricing without a surcharge: %r", error)
            self.share = 0.0
        self.read_at = time.monotonic()
        return self.share


utilisation = Utilisation()
app = FastAPI()


@app.get("/healthz")
def health() -> dict[str, str]:
    return {"status": "ok"}


@app.post("/price")
async def quote(request: PriceRequest) -> Price:
    answer = price(request, await utilisation.busy_share())
    log.info("priced %s km at %d cents", answer.distanceKm, answer.priceCents)
    return answer
