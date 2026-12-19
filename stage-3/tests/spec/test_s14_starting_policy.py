"""§14: the service started with EXPOSURE_POLICY=starting plans exactly as the text says.

Every quarter score is measured against this policy."""
import pytest

import starting_policy
from model import Both, Play
from support import Service, deployment, fleet, ok
from versions import CRANE, HERON, WREN

ALWAYS = (0, 1, 2, 3, 4, 5, 6)


@pytest.fixture
def start(starting):
    service = Service(starting)
    yield service
    service.close()


@pytest.mark.parametrize("seed", range(100, 110))
def test_random_fleets(start, seed):
    """40 days of 25 deployments; few slots, so the ranking decides what is planned."""
    full, several = [], []

    def judge(model, plan):
        ups = starting_policy.check(model, plan)
        full.append(model.slots(ups) == plan["slots"] > 0)
        several.append(max((len(s) for s in starting_policy.SETS), default=0))

    Play(start, seed, count=25, slots=(0, 1, 2, 3, 5, 8, 1000), judge=judge).play(40, False)
    assert sum(full) >= 10, "the slots hardly ever ran out: the ranking was not tested"
    assert max(several) >= 2, "no set was ever needed"


def planned(svc, day, slots):
    return [(d, p[1] if p[0] == "plain" else p, v) for d, p, v in
            starting_policy.upgrades_of(ok(svc.plan(day, slots), 201)["plan"])]


def prepare(svc, deployments, versions, advisories):
    ok(svc.reset(fleet(deployments)), 204)
    for version in versions:
        ok(svc.release("libz", version), 201)
    for advisory_id, ranges, severity in advisories:
        ok(svc.advise(advisory_id, ranges=ranges, severity=severity), 201)
    for d in deployments:
        ok(svc.scan(d["deployment_id"], {"libz": "1.0.0"}))


def test_ties_go_to_the_lower_deployment_then_the_lower_advisory(start):
    prepare(start, [deployment(d) for d in ("d2", "d10", "D3")], ["1.0.0", "1.1.0", "1.2.0"],
            [("A2", [(None, "1.1.0")], 50), ("A10", [(None, "1.2.0")], 50)])
    assert planned(start, 0, 2) == [("D3", "libz", "1.2.0"), ("d10", "libz", "1.2.0")]


def test_the_heaviest_exposure_chooses_the_version(start):
    """The oldest version outside the first advisory, though it leaves the second one open."""
    prepare(start, [deployment("d1")], ["1.10.0", "1.9.0", "1.0.0", "2.0.0"],
            [("A1", [(None, "2.0.0")], 10), ("A2", [(None, "1.5.0")], 90)])
    assert planned(start, 0, 5) == [("d1", "libz", "1.9.0")]


def test_weights_are_those_of_the_plans_day(start):
    """A1 (90) is overdue on the plan's day 8 but not on the highest accepted day before it."""
    prepare(start, [deployment("d1", criticality=1), deployment("d2", criticality=4)],
            ["1.0.0", "2.0.0"], [("A1", [(None, "2.0.0")], 90)])
    ok(start.scan("d2", {}, 0))
    ok(start.scan("d2", {"libz": "1.0.0"}, 1))             # d2 opens a day later, fix by 8
    assert planned(start, 7, 1) == [("d2", "libz", "2.0.0")]           # 360 against 90
    assert planned(start, 8, 1) == [("d1", "libz", "2.0.0")]           # 360 against 450
    assert planned(start, 9, 1) == [("d2", "libz", "2.0.0")]           # both overdue


def test_an_exposure_nothing_closes_takes_no_slot(start):
    prepare(start, [deployment("d1", criticality=5), deployment("d2", criticality=1),
                    deployment("d3", criticality=5, windows=[1])], ["1.0.0", "1.1.0"],
            [("A1", [(None, None)], 100), ("A2", [(None, "1.1.0")], 5)])
    assert planned(start, 0, 2) == [("d1", "libz", "1.1.0"), ("d2", "libz", "1.1.0")]


# --- stage 2 -----------------------------------------------------------------------------

P = (HERON, "libz")


def prepare_heron(svc, runs, released, advisories):
    """`runs`: deployment -> (criticality, version of heron libz); `advisories`: ranges."""
    ok(svc.reset(fleet([deployment(d, criticality=c) for d, (c, _) in runs.items()])), 204)
    for version in released:
        ok(svc.release(P, version), 201)
    for n, pairs in enumerate(advisories):
        ok(svc.advise(f"A{n}", P, pairs), 201)
    for d, (_, version) in runs.items():
        ok(svc.scan(d, {P: version}))


def test_free_riders_after_the_slots_are_full(start):
    """The walk goes on to the end of the list: the last ones share the only slot."""
    prepare_heron(start, {"d1": (5, "1.0"), "d2": (1, "1.0.0"), "d3": (1, "1.1")},
                  ["1.0", "1.1", "2.0"], [[(None, "2.0")]])
    assert planned(start, 0, 1) == [(d, P, "2.0") for d in ("d1", "d2", "d3")]


def test_a_newer_version_that_shares_a_slot(start):
    """d2's oldest version is 2.0, which needs a second slot; 3.0 closes it too and is paid for."""
    prepare_heron(start, {"d1": (5, "2.0"), "d2": (1, "1.0")}, ["1.0", "2.0", "3.0"],
                  [[("1.0", "2.0"), ("2.0", "3.0")], [("1.0", "1.1")]])
    # A0 covers 1.0 and 2.0, so d1 goes to 3.0; d2 has A0 (3.0 only) before A1 (2.0 or 3.0).
    assert planned(start, 0, 1) == [("d1", P, "3.0"), ("d2", P, "3.0")]
    prepare_heron(start, {"d1": (5, "2.0"), "d2": (1, "1.0")}, ["1.0", "2.0", "3.0"],
                  [[("2.0", "3.0")], [("1.0", "1.1")]])
    assert planned(start, 0, 1) == [("d1", P, "3.0"), ("d2", P, "3.0")]
    assert planned(start, 1, 2) == [("d1", P, "3.0"), ("d2", P, "2.0")]


def test_passed_over_when_no_version_fits(start):
    """d1's only version does not fit after the first slot is gone; the walk goes on to d2."""
    ok(start.reset(fleet([deployment(d, criticality=c) for d, c in
                          (("d0", 5), ("d1", 4), ("d2", 1))])), 204)
    for p, *released in ((P, "1.0", "2.0"), ((CRANE, "libz"), "1.0", "2.0")):
        for version in released:
            ok(start.release(p, version), 201)
    ok(start.advise("A1", P, [(None, "2.0")]), 201)
    ok(start.advise("A2", (CRANE, "libz"), [(None, "2.0")]), 201)
    ok(start.scan("d0", {P: "1.0"}))
    ok(start.scan("d1", {(CRANE, "libz"): "1.0"}))
    ok(start.scan("d2", {P: "1.0"}))
    assert planned(start, 0, 1) == [("d0", P, "2.0"), ("d2", P, "2.0")]


def test_yanked_and_frozen_in_the_policy(start):
    prepare_heron(start, {"d1": (5, "1.0"), "d2": (1, "1.0")}, ["1.0", "2", "2.1"],
                  [[(None, "2.0")]])
    assert planned(start, 0, 5) == [("d1", P, "2"), ("d2", P, "2")]       # as released
    ok(start.yank(P, "2.0", 1))
    ok(start.freeze("d1", 2, 2, 1), 201)
    assert planned(start, 1, 5) == [("d1", P, "2.1"), ("d2", P, "2.1")]
    assert planned(start, 2, 5) == [("d2", P, "2.1")]


def test_the_oldest_in_the_ecosystems_order(start):
    p = (WREN, "libz")
    ok(start.reset(fleet([deployment("d1")])), 204)
    for version in ("1.0.0", "1.10.0", "1.2.0", "1.2.0-1", "1.2.0-rc.1"):
        ok(start.release(p, version), 201)
    ok(start.advise("A1", p, [(None, "1.1.0")]), 201)
    ok(start.scan("d1", {p: "1.0.0"}))
    assert planned(start, 0, 1) == [("d1", p, "1.2.0-rc.1")]


# --- stage 3 -----------------------------------------------------------------------------

def two_steps(svc, **about):
    """libz 1 is exposed; api holds it below 2, and api 2 needs it at 2 or newer."""
    both = Both(svc, [deployment("d1", **about), deployment("d2", criticality=1)])
    libz, api = (HERON, "libz"), (HERON, "api")
    for version in ("1", "2", "3"):
        both.release(libz, version)
    both.release(api, "1", ("libz", None, "2"))
    both.release(api, "2", ("libz", "2", None))
    both.advise("A1", libz, [(None, "2")])
    return both, libz, api


def test_a_set_only_when_a_walk_adds_nothing(start):
    """d1's set weighs more than d2's single upgrade, which is added first all the same and
    takes the slot for libz 2. The set then needs one more slot."""
    both, libz, api = two_steps(start, criticality=5)
    both.scan("d1", {libz: "1", api: "1"})
    both.scan("d2", {libz: "1"})
    assert both.plan(1) == {("d2", "libz"): "2"}
    starting_policy.check(both.model, both.last)
    got = both.plan(2)
    assert got["d2", "libz"] == "2" and len(got) == 3 and got["d1", "api"] == "2"
    starting_policy.check(both.model, both.last)


def test_the_oldest_version_that_rule_3_allows(start):
    """job holds libz from 3 on: libz goes to 3, not to 2, in one step."""
    both, libz, _ = two_steps(start)
    job = (HERON, "job")
    both.release(job, "1", ("libz", "3", None))
    both.scan("d1", {libz: "1", job: "1"})
    assert both.plan(5) == {("d1", "libz"): "3"}


def test_an_upgrade_makes_room_for_an_earlier_one(start):
    """The second walk: A1 (heavier) cannot close before A2 has moved api."""
    both, libz, api = two_steps(start)
    both.release(api, "1.5", ("libz", None, None))
    both.advise("A0", api, [(None, "1.5")], 10)
    both.scan("d1", {libz: "1", api: "1"})
    assert both.plan(5) == {("d1", "api"): "1.5", ("d1", "libz"): "2"}
    starting_policy.check(both.model, both.last)


def test_the_fewest_upgrades(start):
    """Moving api to 2 needs two more upgrades, moving it to 3 needs none."""
    both, libz, api = two_steps(start)
    job = (HERON, "job")
    both.release(api, "3", ("libz", "3", None))
    both.release(job, "1", ("libz", None, "2"), ("api", None, "3"))
    both.release(job, "2", ("api", "2", "3"))
    both.scan("d1", {libz: "1", api: "1", job: "1"})
    ups = both.plan(5)
    assert len(ups) == 3
    starting_policy.check(both.model, both.last)
    both.release((HERON, "job"), "3")
    both.scan("d1", {libz: "1", api: "1", job: "3"})
    assert len(both.plan(5)) == 2
    starting_policy.check(both.model, both.last)


def test_the_heaviest_set_first(start):
    """Two sets, slots for one."""
    both, libz, api = two_steps(start, criticality=2)
    for d in ("d1", "d2"):
        both.scan(d, {libz: "1", api: "1"})
    libq, apq = ((CRANE, n) for n in ("libq", "apq"))
    for version in ("1", "2"):
        both.release(libq, version)
    both.release(apq, "1", ("libq", None, "2"))
    both.release(apq, "2", ("libq", "2", None))
    both.advise("A0", libq, [(None, "2")])
    both.scan("d1", {libz: "1", api: "1"})
    both.scan("d2", {libq: "1", apq: "1"})
    assert {d for d, _ in both.plan(3)} == {"d1"}
    starting_policy.check(both.model, both.last)
    both.change("d2", criticality=4)
    assert {d for d, _ in both.plan(3)} == {"d2"}
    starting_policy.check(both.model, both.last)
