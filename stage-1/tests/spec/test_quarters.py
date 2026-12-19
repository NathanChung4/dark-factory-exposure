"""Whole quarters played by the event's stage 1 simulator.

The simulator checks rules 3 and 4, the 1 s limit and the list of exposures every day;
`audit` compares every record at the end. Any difference is a `WorldError`, worth 0."""
import os
import pathlib
import sys

import pytest

import starting_policy
from support import BASE_URL, REPORT

KICKOFF = pathlib.Path(os.environ.get(
    "KICKOFF", "/Users/nathanchung/Projects/dark-factory/starfield-buildathon-2026"))
sys.path.insert(0, str(KICKOFF / "challenges/exposure/test"))

import held  # noqa: E402
import world_1 as sim  # noqa: E402

SEEDS = (501, 502, 503)


def play(quarter, url, world=sim.World):
    """Play and audit a quarter; returns (loss, slowest request, number of requests)."""
    service = sim.Http(url)
    try:
        played = world(quarter, service)
        played.play()
        sim.audit(played)
        return played.result.loss, service.slowest, service.calls
    finally:
        service.close()


class Starting(sim.World):
    """Also compares each plan with the starting policy written from §14."""

    def plan(self, slots):
        want = starting_policy.plan(
            self.day, slots, {d: {**row, "running": self.reported[d] or {}}
                              for d, row in self.deployments.items()},
            self.releases, self.advisories, {(d, a): e["opened_day"] for d, a, e in self.pairs()})
        super().plan(slots)
        got = starting_policy.named(self.last_answer[1]["plan"])
        assert got == want, f"day {self.day}"


def check(name, quarter, starting):
    base, _, _ = play(quarter, starting, Starting)
    loss, slowest, calls = play(quarter, BASE_URL)
    REPORT.append(f"quarter {name}: score {held.quarter_score(loss, base)}, loss {loss}, "
                  f"starting policy {base}, slowest request {slowest:.3f} s of {calls}")
    assert loss < base, "the planner loses more than the starting policy"


@pytest.mark.parametrize("seed", SEEDS)
def test_default_quarter(starting, seed):
    check(f"seed {seed}", sim.make_quarter(seed), starting)


def test_largest_quarter(starting):
    check("seed 504, largest", sim.make_quarter(504, **sim.largest()), starting)
