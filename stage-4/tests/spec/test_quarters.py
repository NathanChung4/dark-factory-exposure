"""Whole quarters of every profile, played by the event's stage 4 simulator.

The simulator checks rules 3 and 4, the 1 s limit and the list of exposures every day;
`audit` compares every record at the end. Any difference is a `WorldError`, worth 0."""
import os
import pathlib
import sys

import pytest

import starting_policy
import versions
from model import Model
from support import BASE_URL, REPORT

KICKOFF = pathlib.Path(os.environ.get(
    "KICKOFF", "/Users/nathanchung/Projects/dark-factory/starfield-buildathon-2026"))
sys.path.insert(0, str(KICKOFF / "challenges/exposure/test"))

import held  # noqa: E402
import world_4 as sim  # noqa: E402

SEEDS = {"standard": (801, 802), "shared": (811, 812), "staggered": (821, 822),
         "interrupted": (831, 832)}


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


def key(text):
    return tuple(text.split("/"))


class Told(Model):
    """The model of what the world says, with the open exposures it gives."""
    showing = {}

    @property
    def open(self):
        return self.showing


class Starting(sim.World):
    """Also holds each plan to the starting policy written from the text."""
    mine = False        # carry out this file's own plan instead, where several are allowed

    def __init__(self, *args):
        self.model = Told({"deployments": []})
        super().__init__(*args)

    def fleet(self):
        """What the world knows, as the model."""
        model = self.model
        model.day = self.day
        model.deployments = {
            d: {**row, "freezes": self.frozen.get(d, ()),
                "running": {key(p): v for p, v in (self.reported[d] or {}).items()}}
            for d, row in self.deployments.items()}
        model.releases = {key(p): released for p, released in self.releases.items()}
        model.requires = {(key(p), v): [(key(q), wanted) for q, wanted in needs]
                          for p, made in self.wants.items() for v, needs in made}
        model.yanked = {(key(p), v) for p, gone in self.yanked.items() for v in self.releases[p]
                        if any(versions.same(key(p)[0], v, y) for y in gone)}
        model.advisories = {a: {**about, "package": (about["ecosystem"], about["package"])}
                            for a, about in self.advisories.items()}
        model.showing = {(e["deployment_id"], e["advisory_id"]): e["opened_day"]
                         for e in self.shown()}
        model.acceptances = {pair: [(0, a["from"], a["until"]) for a in made]
                             for pair, made in self.acceptances.items()}
        return model

    def send(self, path, *args):
        answer = super().send(path, *args)
        if path == "/plans":
            model, plan = self.fleet(), answer["plan"]
            starting_policy.check(model, plan)
            if self.mine:
                ups = starting_policy.plan(model, plan["day"], plan["slots"])
                return {"plan": {**plan, "upgrades": [
                    {"deployment_id": d, "ecosystem": e, "package": p, "version": v}
                    for d, (e, p), v in ups]}}
        return answer


class Mine(Starting):
    mine = True


def check(name, quarter, starting):
    base, _, _ = play(quarter, starting, Starting)
    loss, slowest, calls = play(quarter, BASE_URL)
    REPORT.append(f"quarter {name}: score {held.quarter_score(loss, base)}, loss {loss}, "
                  f"starting policy {base}, slowest request {slowest:.3f} s of {calls}")
    assert loss < base, "the planner loses more than the starting policy"


@pytest.mark.parametrize("profile,seed", [(p, s) for p, seeds in SEEDS.items() for s in seeds])
def test_default_quarter(starting, profile, seed):
    check(f"{profile} {seed}", sim.make_quarter(seed, profile=profile), starting)


@pytest.mark.parametrize("profile", sim.PROFILES)
def test_largest_quarter(starting, profile):
    quarter = sim.make_quarter(830, **sim.largest(profile), profile=profile)
    check(f"{profile} 830, largest", quarter, starting)


def test_the_policys_loss_with_the_other_smallest_sets(starting):
    """Where several smallest sets are equally good to the text (D31), the service's choice may
    not make its baseline much easier or harder than another choice does."""
    quarter = sim.make_quarter(811, profile="shared")
    service = sim.Http(starting)
    played = Mine(quarter, service)
    played.play()
    service.close()
    base, _, _ = play(quarter, starting, Starting)
    REPORT.append(f"starting policy on shared 811: the service's choices {base}, mine "
                  f"{played.result.loss}")
    assert abs(played.result.loss - base) < 0.1 * base
