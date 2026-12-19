"""§1 rules 1, 3 and 4, and §10: what a plan may and must hold."""
import pytest

from model import Model, Play
from support import deployment, fleet, ok, refused
from versions import older

ALWAYS = (0, 1, 2, 3, 4, 5, 6)


@pytest.mark.parametrize("seed", range(8))
def test_random_fleets_match_the_model(svc, seed):
    """Packages of every ecosystem, with yanks and freezes: every day the records, exposures
    and summary match the model, and the plan keeps rules 3 and 4."""
    played = Play(svc, seed)
    played.play(40)
    played.compare_records()


def test_a_fleet_of_plain_packages_matches_the_model(svc):
    """Stage 1 as it was: every upgrade takes a slot."""
    played = Play(svc, 50, pool=[("plain", f"p{n}") for n in range(6)])
    played.play(40)
    played.compare_records()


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
        newer = [("d1", "libz", v) for v in versions if older("plain", runs, v)]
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
    model = Model(fleet([deployment(f"d{n}", windows=[1] if n == 2 else [0]) for n in range(6)]))
    heron, plain = ("heron", "libz"), ("plain", "libz")
    for v in ("1.0", "1.5", "2.0", "2.1", "2.2"):
        model.release(heron, v, 0)
    model.release(plain, "1.0.0", 0)
    model.release(plain, "2.0.0", 0)
    model.yank(heron, "2.1", 0)
    model.freeze("d3", 0, 0, 0)
    for a, e, fixed in (("A1", "heron", "2"), ("A2", "plain", "2.0.0")):
        model.publish({"advisory_id": a, "ecosystem": e, "package": "libz", "severity": 50,
                       "likelihood": 1, "day": 0, "ranges": [{"introduced": None, "fixed": fixed}]})
    for d in model.deployments:
        model.scan(d, {heron: "1.5.0", plain: "1.0.0"} if d != "d5" else {plain: "1.0.0"}, 0)

    def check(slots, *ups):
        model.check_plan({"day": 0, "slots": slots, "upgrades": [
            {"deployment_id": d, "ecosystem": e, "package": p, "version": v}
            for d, (e, p), v in ups]}, 0, slots)

    h = [(d, heron, "2.0") for d in ("d0", "d1", "d4")]
    p = [(d, plain, "2.0.0") for d in ("d0", "d1", "d4", "d5")]
    check(5, *h, *p)                                # one shared slot and four of their own
    check(9, *h, *p)
    check(1, h[0])                                  # full: the free riders are not required
    check(2, ("d0", heron, "2.0.0"), ("d1", heron, "2.2"))
    for slots, bad in ((4, [*h, *p]), (9, [*h, *p[:3]]), (9, [*h[:2], *p]), (5, []),
                       (1, [h[0], ("d1", heron, "2.2")]),
                       (9, [*h, *p, h[0]]), (9, [*h, *p, ("d0", heron, "2.2")]),
                       (9, [*h[:2], *p, ("d4", heron, "2.1")]),          # yanked
                       (9, [*h[:2], *p, ("d4", heron, "1.0")]),          # older
                       (9, [*h[:2], *p, ("d4", heron, "1.5")]),          # the same version
                       (9, [*h[:2], *p, ("d4", heron, "3.0")]),          # not released
                       (9, [*h, *p, ("d2", heron, "2.0")]),              # outside its windows
                       (9, [*h, *p, ("d3", heron, "2.0")]),              # frozen
                       (9, [*h, *p, ("d5", heron, "2.0")])):             # does not run it
        with pytest.raises(AssertionError):
            check(slots, *bad)
