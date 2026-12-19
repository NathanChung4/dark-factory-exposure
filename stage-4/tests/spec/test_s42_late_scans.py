"""Stage 4, Late scans: which days a scan may have, what it answers and what it leaves alone.
What it does to exposures is in test_s41_moments."""
import pytest

from model import Both
from support import (OPS, SCANNER, deployment, kill_and_start, like, ok, recorded, refused,
                     together)
from versions import WREN

LIBZ = (WREN, "libz")
OLD, NEW = {LIBZ: "1.0.0"}, {LIBZ: "2.0.0"}


@pytest.fixture
def both(svc):
    """libz 1.0.0 and 2.0.0 and A1 below 2.0.0, all on day 0; d1 (t1) and d2 (t2)."""
    both = Both(svc, [deployment("d1", "t1", 2), deployment("d2", "t2", 3)])
    for version in ("1.0.0", "2.0.0"):
        both.release(LIBZ, version)
    both.advise("A1", LIBZ, [(None, "2.0.0")], 90)
    return both


def test_fourteen_days_and_not_fifteen(both):                               # D41
    svc = both.svc
    both.plan(0, day=30)
    before = svc.snapshot(["d1", "d2"], ["A1"])
    for day in (15, 14, 0):
        refused(svc.scan("d1", OLD, day), 409, "stale_time")
    assert svc.snapshot(["d1", "d2"], ["A1"]) == before
    both.scan("d1", OLD, 16)
    assert svc.summary()["day"] == 30                    # it does not lower the highest day
    like(svc.exposures(), [{"opened_day": 16, "fix_by": 23, "overdue": True}])
    both.scan("d1", NEW, 31)                             # and the next day moves the bound
    refused(svc.scan("d2", OLD, 16), 409, "stale_time")
    both.scan("d2", OLD, 17)
    both.compare(past=True)


def test_before_day_fourteen(both):
    both.plan(0, day=14)
    both.scan("d1", OLD, 0)
    both.plan(0, day=15)
    refused(both.svc.scan("d1", OLD, 0), 409, "stale_time")
    refused(both.svc.scan("d1", OLD, -1), 422, "validation_failed")
    both.compare(past=True)


def test_every_day_of_the_fifteen(both):
    both.plan(0, day=40)
    for n, day in enumerate((33, 26, 40, 30, 28, 39, 27, 35, 31, 29, 38, 34, 32, 37, 36)):
        both.scan("d1", OLD if n % 2 else NEW, day)
        assert both.svc.deployment("d1")["last_scan_day"] == both.model.record("d1")[
            "last_scan_day"]
    both.compare(past=True)


def test_the_answer_shows_what_runs_now(both):                              # D41
    svc = both.svc
    both.scan("d1", NEW, 10)
    now = {"packages": recorded(NEW), "last_scan_day": 10}
    like(ok(svc.scan("d1", OLD, 4))["deployment"], now)
    both.model.scan("d1", OLD, 4)
    like(svc.deployment("d1"), now)
    both.plan(0, day=20)
    like(ok(svc.scan("d1", OLD, 12))["deployment"], {"packages": recorded(OLD),
                                                     "last_scan_day": 12})
    both.model.scan("d1", OLD, 12)                       # late, and yet its latest
    like(ok(svc.scan("d1", {}, 12))["deployment"], {"packages": [], "last_scan_day": 12})
    both.model.scan("d1", {}, 12)
    for day, packages, last in ((3, {}, None), (4, OLD, 4), (9, OLD, 4), (10, NEW, 10),
                                (12, {}, 12), (20, {}, 12)):
        like(svc.deployment("d1", as_of=day), {"packages": recorded(packages),
                                               "last_scan_day": last})
    both.compare(past=True)


def test_every_other_request_keeps_its_rule(both):
    """One day below the highest is already stale for all but scans."""
    svc = both.svc
    both.scan("d1", OLD, 20)
    before = svc.snapshot(["d1", "d2"], ["A1"])
    for answer in (
            svc.release("libq", "1.0.0", 19), svc.yank(LIBZ, "1.0.0", 19),
            svc.advise("A2", day=19), svc.flag("A1", 19), svc.flag("A1", 19, since=3),
            svc.amend("A1", 19, severity=1), svc.withdraw("A1", 19),
            svc.accept("d1", "A1", 30, 19), svc.freeze("d1", 30, 31, 19),
            svc.change("d1", 19, criticality=1), svc.new_token("new", 19, role="feed"),
            svc.plan(19, 1)):
        refused(answer, 409, "stale_time")
    assert svc.snapshot(["d1", "d2"], ["A1"]) == before


def test_a_release_later_than_the_scan(both):                               # D41
    """Whether the version is released is asked when the scan arrives."""
    svc = both.svc
    both.plan(0, day=10)
    refused(svc.scan("d1", {LIBZ: "1.7.0"}, 5), 409, "unknown_release")
    both.release(LIBZ, "1.7.0", day=12)
    both.scan("d1", {LIBZ: "1.7.0"}, 5)
    like(svc.exposures(as_of=5), [{"version": "1.7.0", "opened_day": 5}])
    refused(svc.scan("d1", {LIBZ: "9.0.0"}, 1), 409, "unknown_release")
    both.plan(0, day=20)
    refused(svc.scan("d1", {LIBZ: "9.0.0"}, 5), 409, "stale_time")          # §4: stale first
    both.compare(past=True)


def test_a_retry_of_a_late_scan(both):
    """Repeated when its day has long been too old; the key on another day is refused."""
    svc = both.svc
    both.scan("d1", NEW, 20)
    body = {"day": 6, "packages": [{"ecosystem": WREN, "package": "libz", "version": "1.0.0"}]}
    first = svc.post("/deployments/d1/scans", SCANNER, body, key="late")
    stale = svc.post("/deployments/d1/scans", SCANNER, {**body, "day": 5}, key="stale")
    ok(first)
    refused(stale, 409, "stale_time")
    both.model.scan("d1", OLD, 6)
    both.plan(0, day=90)
    for _ in range(2):
        for key, day, was in (("late", 6, first), ("stale", 5, stale)):
            again = svc.post("/deployments/d1/scans", SCANNER, {**body, "day": day}, key=key)
            assert (again.status_code, again.content) == (was.status_code, was.content)
            refused(svc.post("/deployments/d1/scans", SCANNER, {**body, "day": 80}, key=key),
                    409, "idempotency_key_reuse")
        kill_and_start()
        svc.reconnect()
    both.compare()
    like(svc.exposures(as_of=19), [{"opened_day": 6}])


def test_past_days_of_everyone(both):
    """The late scan of one deployment leaves the other alone, and shows in the summary of
    every day it reaches."""
    svc = both.svc
    both.scan("d2", OLD, 3)
    both.plan(0, day=15)
    was = [svc.summary(as_of=day) for day in range(16)]
    both.scan("d1", OLD, 5)
    both.scan("d1", NEW, 8)
    for day in range(16):
        more = 5 <= day < 8
        like(svc.summary(as_of=day), {**was[day], "open_exposures": was[day]["open_exposures"]
                                      + more, "risk": was[day]["risk"] + more * 2 * 90})
        like(svc.exposures(as_of=day, deployment_id="d2"), [{"opened_day": 3}] * (day >= 3))
    both.compare(past=True)


def test_many_at_once(both):
    """50 late scans in flight for one deployment, each on a day of its own or sharing one:
    the last in day wins, and every day shows one of the scans of that day whole."""
    svc = both.svc
    both.plan(0, day=14)
    answers = together([lambda n=n: svc.scan("d1", OLD if n % 2 else NEW, n % 15)
                        for n in range(60)])
    assert all(a.status_code == 200 for a in answers)
    assert svc.deployment("d1")["last_scan_day"] == 14 and svc.summary()["day"] == 14
    for day in range(15):
        shown = svc.deployment("d1", as_of=day)
        assert shown["last_scan_day"] == day
        rows = svc.exposures(as_of=day)
        assert len(rows) == (shown["packages"] == recorded(OLD))
    before = svc.exposures(as_of=14), [svc.summary(as_of=day) for day in range(15)]
    kill_and_start()
    svc.reconnect()
    assert (svc.exposures(as_of=14), [svc.summary(as_of=day) for day in range(15)]) == before


def test_days_far_apart(both):
    """The bound is counted from any day the service takes."""
    far = 2 ** 62
    both.scan("d1", OLD, far)
    refused(both.svc.scan("d1", NEW, far - 15), 409, "stale_time")
    ok(both.svc.scan("d1", NEW, far - 14))
    ok(both.svc.scan("d2", OLD, far - 14))
    like(both.svc.exposures(), [{"deployment_id": "d1", "opened_day": far},
                                {"deployment_id": "d2", "opened_day": far - 14}])
    assert ok(both.svc.get("/summary", OPS, as_of=far - 1))["open_exposures"] == 1
