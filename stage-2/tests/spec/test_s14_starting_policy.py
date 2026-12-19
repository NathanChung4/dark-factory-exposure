"""§14: the service started with EXPOSURE_POLICY=starting plans exactly as the text says.

Every quarter score is measured against this policy."""
import pytest

import starting_policy
from model import play
from support import Service, deployment, fleet, ok

ALWAYS = (0, 1, 2, 3, 4, 5, 6)


@pytest.fixture
def start(starting):
    service = Service(starting)
    yield service
    service.close()


@pytest.mark.parametrize("seed", range(100, 110))
def test_random_fleets(start, seed):
    """40 days of 25 deployments; few slots, so the ranking decides what is planned."""
    full = []

    def judge(model, plan):
        want = starting_policy.plan(plan["day"], plan["slots"], model.deployments, model.releases,
                                    model.advisories, model.open)
        assert starting_policy.named(plan) == want
        full.append(len(want) == plan["slots"] > 0)

    for _ in play(start, seed, count=25, slots=(0, 1, 2, 3, 5, 8, 1000), judge=judge):
        pass
    assert sum(full) >= 10, "the slots hardly ever ran out: the ranking was not tested"


def planned(svc, day, slots):
    return starting_policy.named(ok(svc.plan(day, slots), 201)["plan"])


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
