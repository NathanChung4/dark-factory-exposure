"""§1 rules 1, 3 and 4, and §10: what a plan may and must hold."""
import pytest

from model import Model, number, play
from support import deployment, fleet, like, ok, refused

ALWAYS = (0, 1, 2, 3, 4, 5, 6)


@pytest.mark.parametrize("seed", range(8))
def test_random_fleets_match_the_model(svc, seed):
    """Every day the records, exposures and summary match the model, and the plan keeps
    rules 3 and 4."""
    for model, _ in play(svc, seed):
        assert svc.exposures() == model.exposures()
        like(svc.summary(), model.summary())
    for d in model.deployments:
        like(svc.deployment(d), model.record(d))


def upgrades(svc, day=0, slots=1000):
    plan = ok(svc.plan(day, slots), 201)["plan"]
    assert (plan["day"], plan["slots"]) == (day, slots)
    return sorted((u["deployment_id"], u["package"], u["version"]) for u in plan["upgrades"])


def one(svc, versions, runs, ranges, windows=ALWAYS, extra=()):
    """One deployment running `runs` of libz, with one advisory per list of ranges."""
    ok(svc.reset(fleet([deployment("d1", windows=windows)])), 204)
    for version in versions:
        ok(svc.release("libz", version), 201)
    for n, pairs in enumerate([ranges, *extra]):
        ok(svc.advise(f"A{n}", ranges=pairs), 201)
    ok(svc.scan("d1", {"libz": runs}))


@pytest.mark.parametrize("versions,runs,ranges,want", [
    (["1.0.0", "1.2.0"], "1.0.0", [("1.0.0", "1.2.0")], "1.2.0"),
    (["1.0.0", "1.1.0"], "1.0.0", [("1.0.0", "1.2.0")], None),                 # not released yet
    (["1.0.0", "0.9.0"], "1.0.0", [("1.0.0", None)], None),                    # only an older one
    (["1.9.0", "1.10.0"], "1.9.0", [("1.0.0", "1.10.0")], "1.10.0"),           # as numbers
    (["1.10.0", "1.9.0"], "1.10.0", [("1.10.0", None)], None),
    (["1.0.0", "1.2.5", "1.3.0"], "1.0.0", [("1.0.0", "1.2.0"), ("1.3.0", "1.4.0")], "1.2.5"),
    (["1.0.0", "1.3.0"], "1.0.0", [("1.0.0", "1.2.0"), ("1.3.0", "1.4.0")], None),  # still inside
    (["1.0.0", "9.0.0"], "1.0.0", [(None, None)], None),
])
def test_an_upgrade_that_closes_the_exposure(svc, versions, runs, ranges, want):
    """With no version that closes it the plan may be empty, or use the slot on any other
    upgrade rule 3 allows; it never names an older or unreleased version."""
    one(svc, versions, runs, ranges)
    got = upgrades(svc)
    if want:
        assert got == [("d1", "libz", want)]
    else:
        newer = [("d1", "libz", v) for v in versions if number(v) > number(runs)]
        assert got == [] or (len(got) == 1 and got[0] in newer)


def test_rule_4_holds_even_if_the_upgrade_opens_another(svc):
    """The only newer release closes A0 and is inside A1: it is still an upgrade that closes
    an open exposure, so a plan with a free slot has it."""
    one(svc, ["1.0.0", "2.0.0"], "1.0.0", [("1.0.0", "1.5.0")], extra=[[("2.0.0", "2.5.0")]])
    assert upgrades(svc) == [("d1", "libz", "2.0.0")]


def test_several_advisories_on_one_package(svc):
    """One upgrade per deployment and package, whatever the number of advisories."""
    one(svc, ["1.0.0", "1.1.0", "1.2.0"], "1.0.0", [("1.0.0", "1.1.0")],
        extra=[[(None, "1.2.0")], [(None, None)]])
    (up,) = upgrades(svc)
    assert up[:2] == ("d1", "libz") and up[2] in ("1.1.0", "1.2.0")


def test_windows(svc):
    one(svc, ["1.0.0", "2.0.0"], "1.0.0", [(None, "2.0.0")], windows=[2, 6])
    for day in range(16):
        assert upgrades(svc, day) == ([("d1", "libz", "2.0.0")] if day % 7 in (2, 6) else []), day


def test_slots(svc):
    ok(svc.reset(fleet([deployment(f"d{n}") for n in range(30)])), 204)
    for version in ("1.0.0", "2.0.0"):
        ok(svc.release("libz", version), 201)
    ok(svc.advise("A1"), 201)
    for n in range(30):
        ok(svc.scan(f"d{n}", {"libz": "1.0.0"}))
    for day, (slots, size) in enumerate([(0, 0), (1, 1), (29, 29), (30, 30), (31, 30),
                                         (1000, 30)]):
        assert len(upgrades(svc, day, slots)) == size


def test_a_plan_changes_nothing_but_the_day(svc):
    one(svc, ["1.0.0", "2.0.0"], "1.0.0", [(None, "2.0.0")])
    before = svc.snapshot(("d1",), ("A0",))
    assert upgrades(svc, 3)
    after = svc.snapshot(("d1",), ("A0",))
    assert after.pop("summary") == {**before.pop("summary"), "day": 3}
    assert after == before
    assert upgrades(svc, 4) == [("d1", "libz", "2.0.0")]          # still what the scan said


def test_a_plan_follows_the_latest_scan_change_and_release(svc):
    one(svc, ["1.0.0"], "1.0.0", [(None, "2.0.0")], windows=[1])
    assert upgrades(svc, 1) == []
    ok(svc.release("libz", "2.0.0", 1), 201)
    assert upgrades(svc, 2) == []
    ok(svc.change("d1", 3, windows=[3, 4, 5]))
    assert upgrades(svc, 3) == [("d1", "libz", "2.0.0")]
    ok(svc.scan("d1", {"libz": "2.0.0"}, 4))
    assert upgrades(svc, 4) == []
    ok(svc.scan("d1", {}, 5))
    assert upgrades(svc, 5) == []


def test_one_plan_per_day(svc):
    ok(svc.plan(7, 12), 201)
    refused(svc.plan(7, 12), 409, "already_planned")
    refused(svc.plan(7, 3), 409, "already_planned")
    refused(svc.plan(6, 3), 409, "stale_time")
    ok(svc.plan(9, 12), 201)
    assert svc.summary()["day"] == 9


def test_the_model_catches_bad_plans():
    """The oracle itself: it must refuse each kind of broken plan."""
    body = fleet([deployment("d1", windows=[0]), deployment("d2", windows=[1])])
    model = Model(body)
    for v in ("1.0.0", "1.5.0", "2.0.0"):
        model.release("libz", v, 0)
    model.publish({"advisory_id": "A1", "package": "libz", "severity": 50, "likelihood": 1, "day": 0,
                   "ranges": [{"introduced": None, "fixed": "2.0.0"}]})
    for d in ("d1", "d2"):
        model.scan(d, {"libz": "1.5.0"}, 0)

    def plan(*ups, slots=5):
        return {"day": 0, "slots": slots, "upgrades": [
            {"deployment_id": d, "package": p, "version": v} for d, p, v in ups]}
    good = ("d1", "libz", "2.0.0")
    model.check_plan(plan(good), 0, 5)
    for bad in (plan(), plan(good, good), plan(("d1", "libz", "1.0.0")),
                plan(("d1", "libz", "3.0.0")), plan(good, ("d2", "libz", "2.0.0")),
                plan(good, ("d1", "libq", "2.0.0"))):
        with pytest.raises((AssertionError, KeyError)):
            model.check_plan(bad, 0, 5)
