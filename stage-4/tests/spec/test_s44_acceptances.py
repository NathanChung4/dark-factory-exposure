"""Stage 4, Accepted risk: the request, what it does to records, weights and the summary, and
plans that leave accepted exposures alone."""
import pytest

import starting_policy
from model import Both
from support import (OPS, Service, deployment, kill_and_start, like, ok, refused, team_token,
                     together)
from versions import WREN

T1, T2 = team_token("t1"), team_token("t2")
LIBZ = (WREN, "libz")
OLD, NEW = {LIBZ: "1.0.0"}, {LIBZ: "2.0.0"}


def prepared(svc):
    """libz 1.0.0 and 2.0.0; A1 (90) and A2 (50) below 2.0.0; d1 (t1, 2) and d2 (t2, 3) run
    1.0.0 from day 1, d3 (t1) has no scan."""
    both = Both(svc, [deployment("d1", "t1", 2), deployment("d2", "t2", 3),
                      deployment("d3", "t1", 1)])
    for version in ("1.0.0", "2.0.0"):
        both.release(LIBZ, version)
    both.advise("A1", LIBZ, [(None, "2.0.0")], 90)
    both.advise("A2", LIBZ, [(None, "2.0.0")], 50)
    for d in ("d1", "d2"):
        both.scan(d, OLD, 1)
    return both


@pytest.fixture
def both(svc):
    return prepared(svc)


def row(both, d="d1", a="A1", **when):
    [found] = [e for e in both.svc.exposures(deployment_id=d, **when) if e["advisory_id"] == a]
    return found


def test_the_answer(both):
    """`from` is the request's `day`. A team may accept for its own deployments, ops for all."""
    for n, (token, d) in enumerate(((T1, "d1"), (T2, "d2"), (OPS, "d1"), (OPS, "d2"))):
        got = ok(both.svc.accept(d, "A1", 40 + n, 12, token), 201)
        want = {"acceptance": {"deployment_id": d, "advisory_id": "A1", "from": 12,
                               "until": 40 + n}}
        like(got, want)
        both.model.accept(d, "A1", 40 + n, 12)
    assert both.svc.summary()["day"] == 12
    both.compare(past=True)


def test_the_body(both):                                                    # D46
    svc = both.svc
    good = {"deployment_id": "d1", "advisory_id": "A1", "until": 12, "day": 12}
    before = svc.snapshot(["d1"], ["A1"])
    for body in (*({k: v for k, v in good.items() if k != gone} for gone in good),
                 {**good, "until": 11}, {**good, "until": 0}, {**good, "from": 12},
                 {**good, "reason": "x"}, {**good, "until": None}, {**good, "until": 2 ** 70}):
        refused(svc.post("/acceptances", OPS, body), 422, "validation_failed")
    assert svc.snapshot(["d1"], ["A1"]) == before
    ok(svc.post("/acceptances", OPS, good), 201)                           # its own day is enough


def test_not_found(both):
    """Another team's deployment is like one that is not there, whatever the advisory."""
    svc, before = both.svc, both.svc.snapshot(["d1", "d2"], ["A1"])
    for token, d in ((T1, "d2"), (T2, "d1"), (T1, "nope"), (OPS, "nope"), (OPS, "D1")):
        for a in ("A1", "A9"):
            refused(svc.accept(d, a, 20, 12, token), 404, "not_found")
    assert svc.snapshot(["d1", "d2"], ["A1"]) == before


def test_not_exposed(both):
    """No scan, a package it does not run, a version not covered, an unknown advisory, a
    withdrawn one, one that was open: `409 not_exposed`, and the day does not rise."""
    svc = both.svc
    both.advise("A3", LIBZ, [("2.0.0", None)], day=2)
    both.advise("A4", (WREN, "other"), [(None, None)], day=2)
    both.advise("A5", LIBZ, [(None, None)], day=2)
    both.withdraw("A5", 3)
    both.scan("d2", NEW, 4)
    before = svc.snapshot(["d1", "d2", "d3"], ["A1"])
    for token, d, a in ((OPS, "d3", "A1"), (T1, "d1", "A3"), (T1, "d1", "A4"), (T1, "d1", "A5"),
                        (T1, "d1", "A9"), (OPS, "d1", "a1"), (T2, "d2", "A1"), (OPS, "d2", "A2")):
        refused(svc.accept(d, a, 20, 12, token), 409, "not_exposed")
    refused(svc.accept("d3", "A1", 20, 3), 409, "stale_time")
    assert svc.snapshot(["d1", "d2", "d3"], ["A1"]) == before
    both.accept("d2", "A3", 20, 12)                      # the new version is covered by A3


def test_the_first_and_the_last_day(both):
    """Accepted from day 12 to 14: not before, not after; and `accepted_until` is the highest
    `until` of those covering the day."""
    svc = both.svc
    both.accept("d1", "A1", 14, 12)
    both.plan(0, day=20)
    for day in range(1, 21):
        accepted, late = 12 <= day <= 14, day > 8
        like(row(both, as_of=day), {"accepted_until": 14 if accepted else None, "opened_day": 1,
                                    "fix_by": 8, "overdue": late and not accepted})
        assert row(both, "d2", as_of=day)["accepted_until"] is None
        assert row(both, "d1", "A2", as_of=day)["accepted_until"] is None
        factor = 5 if late else 1
        like(svc.summary(as_of=day), {
            "open_exposures": 4, "overdue": 2 * late - (late and accepted),
            "risk": (0 if accepted else 180 * factor) + 100 + 270 * factor + 150})
    both.compare(past=True)


def test_overlaps(both):
    for day, until in ((2, 10), (4, 5), (4, 12), (6, 8), (11, 11), (20, 22)):
        both.accept("d1", "A1", until, day)
    both.plan(0, day=24)
    want = [None, None, 10, 10, *[12] * 9, *[None] * 7, 22, 22, 22, None, None]
    for day, until in enumerate(want[1:], start=1):
        assert row(both, as_of=day)["accepted_until"] == until, day
    both.compare(past=True)


def test_a_shorter_one_after_a_longer_one(both):                            # D46
    """Nothing is taken back: the highest `until` still counts."""
    both.accept("d1", "A1", 30, 3)
    both.accept("d1", "A1", 3, 3)
    both.accept("d1", "A1", 9, 5)
    assert row(both)["accepted_until"] == 30
    both.compare(past=True)


def test_one_that_closes_and_opens_again(both):                             # D46
    """The acceptance is of the deployment and the advisory, so it covers the next exposure."""
    both.accept("d1", "A1", 20, 2)
    both.scan("d1", NEW, 4)
    assert both.svc.exposures(deployment_id="d1") == []
    refused(both.svc.accept("d1", "A1", 30, 5), 409, "not_exposed")
    both.scan("d1", OLD, 6)
    like(row(both), {"opened_day": 6, "accepted_until": 20})
    both.scan("d1", OLD, 4)                              # late: it never closed for long
    like(row(both), {"opened_day": 4, "accepted_until": 20})
    both.compare(past=True)


def test_exposures_that_a_late_scan_or_an_amendment_made(both):
    """Not exposed, then exposed on the same day: the state when the request arrives counts."""
    svc = both.svc
    both.plan(0, day=10)
    refused(svc.accept("d3", "A1", 12, 10), 409, "not_exposed")
    both.scan("d3", OLD, 3)
    both.accept("d3", "A1", 12)
    like(row(both, "d3"), {"opened_day": 3, "accepted_until": 12, "overdue": False})
    assert row(both, "d3", as_of=9)["accepted_until"] is None
    both.scan("d3", NEW, 4)
    refused(svc.accept("d3", "A1", 12, 10), 409, "not_exposed")
    both.amend("A1", 10, [(None, None)])
    both.accept("d3", "A1", 13)
    like(row(both, "d3"), {"opened_day": 10, "accepted_until": 13})
    both.compare(past=True)


def test_the_summary_counts(both):                                          # D47
    """Accepted exposures count as open and as exploited, not as overdue, and weigh 0."""
    both.flag("A1", 10)
    like(both.svc.summary(), {"open_exposures": 4, "exploited_open": 2, "overdue": 2,
                              "risk": 5 * 90 * 50 + 5 * 50})
    both.accept("d1", "A1", 10, 10)
    like(both.svc.summary(), {"open_exposures": 4, "exploited_open": 2, "overdue": 1,
                              "risk": 3 * 90 * 50 + 5 * 50})
    both.accept("d2", "A1", 11, 10)
    both.accept("d2", "A2", 10, 10)
    like(both.svc.summary(), {"open_exposures": 4, "exploited_open": 2, "overdue": 0,
                              "risk": 100})
    like(row(both), {"exploited": True, "overdue": False, "accepted_until": 10})
    both.plan(0, day=11)
    like(both.svc.summary(), {"overdue": 1, "risk": 2 * 90 * 50 + 5 * 50})
    both.compare(past=True)


def test_retries(both):
    """§12: the first answer again, also when the exposure has closed since."""
    svc = both.svc
    bodies = {"yes": ("d1", "A1", 20), "no": ("d3", "A1", 20), "lost": ("nope", "A1", 20)}

    def send(key, until=0):
        d, a, last = bodies[key]
        return svc.accept(d, a, until or last, 5, OPS, key=key)
    first = {key: send(key) for key in bodies}
    assert [a.status_code for a in first.values()] == [201, 409, 404]
    both.model.accept("d1", "A1", 20, 5)
    both.scan("d1", NEW, 6)
    both.scan("d3", OLD, 6)
    before = svc.snapshot(["d1", "d3"], ["A1"])
    for _ in range(2):
        for key, was in first.items():
            assert (send(key).status_code, send(key).content) == (was.status_code, was.content)
            refused(send(key, 21), 409, "idempotency_key_reuse")
        assert svc.snapshot(["d1", "d3"], ["A1"]) == before
        kill_and_start()
        svc.reconnect()
    both.compare(past=True)


def test_many_at_once(both):
    svc = both.svc
    same = together([lambda: svc.accept("d1", "A1", 9, 2, T1, key="one")] * 50)
    assert len({(a.status_code, a.content) for a in same}) == 1
    ok(same[0], 201)
    for answer in together([lambda n=n: svc.accept("d1", "A1", 10 + n, 2) for n in range(50)]):
        ok(answer, 201)
    assert row(both)["accepted_until"] == 59


# --- plans ---------------------------------------------------------------------------------

def closes(plan, d):
    return (d, "libz") in plan


def test_rule_4_does_not_count_accepted_ones(both):
    """Both exposures of d1 accepted on the plan's day, so a plan may leave d1 alone; on the
    day after the last one it may not. `Both.plan` holds each plan to the rules."""
    for a in ("A1", "A2"):
        both.accept("d1", a, 5, 2)
    for day in (4, 5):
        assert closes(both.plan(10, day=day), "d2")
    assert closes(both.plan(10, day=6), "d1")


def test_one_of_two_accepted(both):
    """d1 still has A2, which is not accepted: the upgrade is due."""
    both.accept("d1", "A1", 9, 2)
    assert closes(both.plan(10, day=3), "d1")


def test_the_starting_policy_leaves_them_off(starting):
    """One release for both closes everything in one slot. While d2 is accepted, up to the
    plan's day, it is not on the list even then, and not with slots left over."""
    svc = Service(starting)
    both = prepared(svc)
    both.accept("d2", "A1", 4, 2)
    both.accept("d2", "A2", 4, 2)
    plans = []
    for day, slots in ((3, 1), (4, 5), (5, 1)):
        plans.append(both.plan(slots, day=day))
        starting_policy.check(both.model, both.last)
    d1, d2 = {("d1", "libz"): "2.0.0"}, {("d2", "libz"): "2.0.0"}
    assert plans == [d1, d1, {**d1, **d2}]
    svc.close()
