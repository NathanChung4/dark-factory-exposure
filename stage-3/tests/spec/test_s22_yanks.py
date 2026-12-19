"""Stage 2, Yanked releases."""
import pytest

from support import (FEED, IN_FLIGHT, OPS, deployment, fleet, like, named, ok, recorded, refused,
                     together)
from versions import CRANE, HERON, WREN


def upgrades(svc, day, slots=1000):
    return sorted((u["deployment_id"], u["ecosystem"], u["version"])
                  for u in ok(svc.plan(day, slots), 201)["plan"]["upgrades"])


@pytest.mark.parametrize("package,released,yanked", [
    ((HERON, "libz"), "2.0", "2.0.0"), ((WREN, "libz"), "1.0.0+b1", "1.0.0"),
    ((CRANE, "libz"), "1.0", "0:1.0-0"), ("libz", "1.0.0", "1.0.0")])
def test_a_yank_names_the_release_as_released(svc, package, released, yanked):
    ok(svc.release(package, released, 1), 201)
    got = ok(svc.yank(package, yanked, 9))["yank"]
    like(got, {"ecosystem": "plain", **named(package), "version": released, "day": 9})    # D17
    assert svc.summary()["day"] == 9
    refused(svc.yank(package, released, 10), 409, "already_yanked")
    refused(svc.yank(package, yanked, 10), 409, "already_yanked")
    assert svc.summary()["day"] == 9


def test_only_released_versions_can_be_yanked(svc):
    ok(svc.release((HERON, "libz"), "2.0"), 201)
    refused(svc.yank((HERON, "libz"), "2.0.1", 3), 409, "unknown_release")
    refused(svc.yank((HERON, "nope"), "2.0", 3), 409, "unknown_release")
    refused(svc.yank((CRANE, "libz"), "2.0", 3), 409, "unknown_release")
    assert svc.summary()["day"] == 0


def test_no_plan_upgrades_to_a_yanked_release(svc):
    p = (HERON, "libz")
    for version in ("1.0", "2.0", "3.0"):
        ok(svc.release(p, version), 201)
    ok(svc.advise("A1", p, [(None, "2.0")]), 201)
    ok(svc.scan("d2", {p: "1.0"}))
    ok(svc.yank(p, "2.0.0", 1))
    assert upgrades(svc, 1) == [("d2", HERON, "3.0")]
    ok(svc.yank(p, "3.0", 2))
    assert upgrades(svc, 2) == []                       # nothing left: rule 4 is kept
    ok(svc.release(p, "2.1", 3), 201)
    assert upgrades(svc, 3) == [("d2", HERON, "2.1")]


def test_a_yank_leaves_the_rest_alone(svc):
    """The release is still released, can be scanned, and its exposures stay."""
    p = (WREN, "libz")
    for version in ("1.0.0", "2.0.0"):
        ok(svc.release(p, version), 201)
    ok(svc.advise("A1", p, [(None, "2.0.0")]), 201)
    ok(svc.scan("d1", {p: "1.0.0"}))
    before = svc.exposures(), svc.deployment("d1")
    ok(svc.yank(p, "1.0.0"))
    assert (svc.exposures(), svc.deployment("d1")) == before
    refused(svc.release(p, "1.0.0"), 409, "already_released")                       # D15
    refused(svc.release(p, "1.0.0+again"), 409, "already_released")
    ok(svc.scan("d2", {p: "1.0.0+x"}))
    like(svc.deployment("d2"), {"packages": recorded({p: "1.0.0+x"})})
    assert [e["deployment_id"] for e in svc.exposures()] == ["d1", "d2"]
    assert upgrades(svc, 0) == [("d1", WREN, "2.0.0"), ("d2", WREN, "2.0.0")]        # still left


def test_a_yank_does_not_change_a_plan_already_made(svc):
    p = (HERON, "libz")
    for version in ("1.0", "2.0"):
        ok(svc.release(p, version), 201)
    ok(svc.advise("A1", p, [(None, "2.0")]), 201)
    ok(svc.scan("d2", {p: "1.0"}))
    first = svc.plan(0, 5, key="P")
    ok(svc.yank(p, "2.0"))
    assert svc.plan(0, 5, key="P").content == first.content
    refused(svc.plan(0, 5), 409, "already_planned")
    ok(svc.scan("d2", {p: "2.0"}))                       # the team carried it out


def test_a_repeated_yank(svc):
    ok(svc.release((HERON, "libz"), "2.0"), 201)
    first = svc.yank((HERON, "libz"), "2.0", 4, key="K")
    ok(first)
    ok(svc.release("later", "1.0.0", 9), 201)
    assert svc.yank((HERON, "libz"), "2.0", 4, key="K").content == first.content
    refused(svc.yank((HERON, "libz"), "2.0.0", 4, key="K"), 409, "idempotency_key_reuse")
    refused(svc.post("/releases", FEED, {"ecosystem": HERON, "package": "libz", "version": "2.0",
                                         "day": 4}, key="K"), 409, "idempotency_key_reuse")


def test_yanks_and_plans_at_once(svc):
    """A plan made while its target is being yanked holds one state or the other."""
    ids = [f"d{n}" for n in range(20)]
    ok(svc.reset(fleet([deployment(d) for d in ids])), 204)
    p = (CRANE, "libz")
    for version in ("1", "2", "3"):
        ok(svc.release(p, version), 201)
    ok(svc.advise("A1", p, [(None, "2")]), 201)
    for d in ids:
        ok(svc.scan(d, {p: "1"}))
    calls = [lambda: ok(svc.yank(p, "2", 0))] + \
        [lambda: svc.plan(0, 1)] * (IN_FLIGHT - 1)
    plans = [a for a in together(calls[25:] + calls[:25]) if not isinstance(a, dict)]
    made = [a for a in plans if a.status_code == 201]
    assert len(made) == 1
    ups = made[0].json()["plan"]["upgrades"]
    assert len(ups) == 20 and len({u["version"] for u in ups}) == 1
    assert svc.get("/summary", OPS).status_code == 200
