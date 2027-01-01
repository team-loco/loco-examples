"""Documents prints shipping labels and keeps labels and courier statements in a bucket.

It is the only service with the bucket's keys. Everyone else gets a link that expires.
"""

import io
import logging
import os
from collections.abc import Iterator
from contextlib import contextmanager
from typing import Annotated

import boto3
from botocore.config import Config
from botocore.exceptions import ClientError
from fastapi import Body, FastAPI, Path
from opentelemetry import trace
from pydantic import BaseModel
from reportlab.graphics.barcode.code128 import Code128
from reportlab.lib.pagesizes import A6
from reportlab.lib.units import mm
from reportlab.pdfgen.canvas import Canvas

log = logging.getLogger("documents")
log.setLevel(logging.INFO)
tracer = trace.get_tracer("waybill")

BUCKET = os.environ["S3_BUCKET"]
# The bucket's name in loco.yaml.
BUCKET_RESOURCE = os.environ["BUCKET_RESOURCE"]
LINK_SECONDS = 600
MAX_STATEMENTS = 48

s3 = boto3.client(
    "s3",
    endpoint_url=os.environ["S3_ENDPOINT"],
    region_name=os.environ["S3_REGION"],
    aws_access_key_id=os.environ["S3_ACCESS_KEY_ID"],
    aws_secret_access_key=os.environ["S3_SECRET_ACCESS_KEY"],
    config=Config(connect_timeout=3, read_timeout=5, retries={"total_max_attempts": 2}),
)

ShipmentId = Annotated[str, Path(pattern=r"^WB-[A-Z2-7]{10}$")]
Period = Annotated[str, Path(pattern=r"^\d{4}-\d{2}-\d{2}T\d{2}$")]


class Place(BaseModel):
    name: str


class Shipment(BaseModel):
    id: str
    service: str
    sender: str
    recipient: str
    pickup: Place
    dropoff: Place
    weightGrams: int


class Link(BaseModel):
    name: str
    url: str


@contextmanager
def bucket_call(name: str) -> Iterator[None]:
    """A span whose peer.service is the bucket, which draws the line to it on Loco's service map.

    The S3 client's own spans name the region's S3 address, which every bucket shares.
    """
    with tracer.start_as_current_span(
        name, kind=trace.SpanKind.CLIENT, attributes={"peer.service": BUCKET_RESOURCE}
    ):
        yield


def exists(key: str) -> bool:
    try:
        s3.head_object(Bucket=BUCKET, Key=key)
    except ClientError as error:
        if error.response["ResponseMetadata"]["HTTPStatusCode"] == 404:
            return False
        raise
    return True


def store_once(key: str, content_type: str, body: bytes) -> bool:
    """Stores an object unless it is there already, and reports whether it did."""
    with bucket_call("store object"):
        if exists(key):
            return False
        s3.put_object(Bucket=BUCKET, Key=key, Body=body, ContentType=content_type)
        return True


def link(key: str) -> Link:
    url = s3.generate_presigned_url(
        "get_object", Params={"Bucket": BUCKET, "Key": key}, ExpiresIn=LINK_SECONDS
    )
    return Link(name=key.rsplit("/", 1)[-1], url=url)


def printable(text: str) -> str:
    """The PDF's built-in fonts hold Latin-1 only."""
    return text.encode("latin-1", "replace").decode("latin-1")


def render_label(shipment: Shipment) -> bytes:
    output = io.BytesIO()
    width, height = A6
    page = Canvas(output, pagesize=A6, invariant=True)
    page.setTitle(shipment.id)
    page.setFont("Helvetica-Bold", 18)
    page.drawString(8 * mm, height - 14 * mm, "WAYBILL")
    page.drawRightString(width - 8 * mm, height - 14 * mm, shipment.service.upper())
    page.line(8 * mm, height - 18 * mm, width - 8 * mm, height - 18 * mm)
    top = height - 28 * mm
    for title, person, place in (
        ("FROM", shipment.sender, shipment.pickup.name),
        ("TO", shipment.recipient, shipment.dropoff.name),
    ):
        page.setFont("Helvetica", 8)
        page.drawString(8 * mm, top, title)
        page.setFont("Helvetica-Bold", 13)
        page.drawString(8 * mm, top - 6 * mm, printable(person)[:36])
        page.setFont("Helvetica", 12)
        page.drawString(8 * mm, top - 12 * mm, place)
        top -= 26 * mm
    page.setFont("Helvetica", 10)
    page.drawString(8 * mm, top, f"{shipment.weightGrams / 1000:.1f} kg")
    barcode = Code128(shipment.id, barHeight=20 * mm, barWidth=0.42 * mm, humanReadable=True)
    barcode.drawOn(page, (width - barcode.width) / 2, 12 * mm)
    page.save()
    return output.getvalue()


app = FastAPI()


@app.get("/healthz")
def health() -> dict[str, str]:
    return {"status": "ok"}


@app.put("/labels/{shipment_id}")
def label(shipment_id: ShipmentId, shipment: Shipment) -> Link:
    key = f"labels/{shipment_id}.pdf"
    if store_once(key, "application/pdf", render_label(shipment)):
        log.info("printed label %s", shipment_id)
    return link(key)


@app.put("/statements/{period}")
def save_statement(
    period: Period, statement: Annotated[bytes, Body(media_type="text/csv")]
) -> dict[str, bool]:
    """Saves the statement of one hour. A statement is final: saving it again changes nothing."""
    stored = store_once(f"statements/{period}.csv", "text/csv", statement)
    if stored:
        log.info("saved statement %s", period)
    return {"stored": stored}


@app.get("/statements")
def statements() -> list[Link]:
    """The newest statements first."""
    with bucket_call("list statements"):
        pages = s3.get_paginator("list_objects_v2").paginate(Bucket=BUCKET, Prefix="statements/")
        keys = [item["Key"] for page in pages for item in page.get("Contents", [])]
    return [link(key) for key in sorted(keys, reverse=True)[:MAX_STATEMENTS]]
