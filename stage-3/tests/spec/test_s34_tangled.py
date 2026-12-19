"""§2 and Plans: a plan within 1 s at the full volume when releases require each other closely.

300 deployments run 30 packages each, 100 packages have 30 releases each, there are 600
advisories, and every release requires others of its block of 30, up to the ten allowed. One
upgrade then moves many packages, or cannot be made at all."""
import random
import time

import pytest

from model import Model
from support import (FEED, OPS, REPORT, SCANNER, Service, advisory, deployment, ok, team_token,
                     together)
from versions import CRANE, PLAIN

DEPLOYMENTS = [f"d{n}" for n in range(300)]
BLOCK = 30


def near(n, under, over):
    """The releases from `under` before the n-th up to `over` after it, without the last."""
    return (n - under if n > under else None), (n + over if n + over < 30 else None)


def links(shape, rng, i, n):
    """What the n-th release of the i-th package of a block requires: [(package, (low, high))]."""
    if shape == "chain":                        # moving one package moves a run of the others
        return [(i + 1, near(n, 2, 3))] if i + 1 < BLOCK else []
    if shape == "steps":                        # any move to a newer release moves all above
        return [(i + 1, (n or None, None))] if i + 1 < BLOCK else []
    if shape == "ring of tens":                 # each requires the ten after it, all round
        return [((i + k) % BLOCK, near(n, 8, 9)) for k in range(1, 11)]
    return [(j, near(n, rng.randint(1, 12), rng.randint(2, 12)))          # "random tens"
            for j in rng.sample([j for j in range(BLOCK) if j != i], 10)]


def fleet(url, shape, ecosystem):
    rng = random.Random(shape)
    svc = Service(url) if url else Service()
    body = {"teams": [{"team_id": f"t{n}", "token": team_token(f"t{n}")} for n in range(20)],
            "deployments": [deployment(d, f"t{n % 20}", 1 + n % 5) for n, d in
                            enumerate(DEPLOYMENTS)],
            "feed_token": FEED, "scanner_token": SCANNER, "ops_token": OPS}
    ok(svc.reset(body), 204)
    model = Model(body)

    def text(n):
        return None if n is None else f"1.{n}.0" if ecosystem == PLAIN else f"1.{n}"
    calls = []
    for block in range(4):
        names = [(ecosystem, f"lib{block * BLOCK + i}") for i in range(BLOCK)
                 if block * BLOCK + i < 100]
        for i, name in enumerate(names):
            for n in range(30):
                wants = [] if block == 3 else [
                    (names[j][1], text(low), text(high))
                    for j, (low, high) in links(shape, rng, i, n)]
                model.release(name, text(n), 0, wants)
                calls.append(lambda name=name, n=n, wants=wants: svc.release(
                    name, text(n), 0, requires=wants))
    for n in range(600):
        sent = advisory(f"A{n}", (ecosystem, f"lib{n % 100}"), [(None, text(rng.randint(1, 29)))],
                        rng.randint(1, 100), rng.randint(0, 1000), 0)
        model.publish(sent)
        calls.append(lambda sent=sent: svc.post("/advisories", FEED, sent))
    for answer in together(calls, width=8):
        ok(answer, 201)
    for n, d in enumerate(DEPLOYMENTS):
        runs = text(n * 7 % 29)                 # one release number throughout: all hold
        running = {(ecosystem, f"lib{n % 3 * BLOCK + i}"): runs for i in range(BLOCK)}
        ok(svc.scan(d, running, 0))
        model.scan(d, running, 0)
    return svc, model


@pytest.mark.parametrize("ecosystem", [PLAIN, CRANE])
@pytest.mark.parametrize("shape", ["chain", "steps", "ring of tens", "random tens"])
@pytest.mark.parametrize("policy", ["default", "starting"])
def test_plans_with_many_requirements(request, policy, shape, ecosystem):
    """Each answer is in time (`Service.send`) and keeps rule 3 and the slots."""
    url = request.getfixturevalue("starting") if policy == "starting" else None
    svc, model = fleet(url, shape, ecosystem)
    slowest, sizes = 0, []
    for day, slots in enumerate((1000, 300, 60, 5)):
        began = time.perf_counter()
        plan = ok(svc.plan(day, slots), 201)["plan"]
        slowest = max(slowest, time.perf_counter() - began)
        model.day = day
        model.check_plan(plan, day, slots, sets=False)
        sizes.append(len(plan["upgrades"]))
    svc.close()
    REPORT.append(f"tangled, {policy}, {shape}, {ecosystem}: slowest plan {slowest:.3f} s; "
                  f"upgrades {sizes}")
