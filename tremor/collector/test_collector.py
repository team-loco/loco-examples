from datetime import UTC, date, datetime

from main import days_to_write, object_key, quakes
from probe import problem

TODAY = date(2026, 3, 1)


def test_an_empty_bucket_gets_every_day():
    days = days_to_write(TODAY, set())
    assert len(days) == 30
    assert days[0] == TODAY


def test_recent_days_are_written_again_and_old_ones_only_when_missing():
    stored = {object_key(day) for day in days_to_write(TODAY, set())} - {"days/2026-02-10.json"}
    assert days_to_write(TODAY, stored) == [TODAY, date(2026, 2, 28), date(2026, 2, 10)]


def feature(id: str, **properties):
    return {
        "id": id,
        "properties": {
            "type": "earthquake",
            "mag": 4.5,
            "place": "Fiji",
            "time": 0,
            "url": "u",
            **properties,
        },
        "geometry": {"coordinates": [178.1, -17.9, 540.0]},
    }


def test_blasts_and_unmeasured_events_are_left_out():
    feed = {
        "features": [
            feature("late", time=1000),
            feature("blast", type="quarry blast"),
            feature("raw", mag=None),
            feature("early"),
        ]
    }
    assert [quake["id"] for quake in quakes(feed)] == ["early", "late"]


def test_probe_reports_old_or_missing_data():
    now = datetime(2026, 3, 1, 12, 0, tzinfo=UTC)
    assert problem({"quakes": 9, "updatedAt": "2026-03-01T11:45:00Z"}, now) is None
    assert (
        problem({"quakes": 9, "updatedAt": "2026-03-01T11:30:00Z"}, now)
        == "the newest data is 30 minutes old"
    )
    assert problem({"quakes": 0, "updatedAt": None}, now) == "the site has no earthquakes"
