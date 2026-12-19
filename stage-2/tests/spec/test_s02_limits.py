"""§2: the full data volume, 1 s per request, 50 in flight, restart within 60 s.

`Service.send` holds every answer to 1 s (10 s for reset and import), so these checks only
have to load the service. The export has no longer limit in §2."""
import random

import pytest

from model import Model
from support import (FEED, IN_FLIGHT, OPS, SCANNER, Service, advisory, deployment, kill_and_start,
                     like, ok, team_token, together)
from versions import ECOSYSTEMS

TEAMS = [f"t{n}" for n in range(20)]
DEPLOYMENTS = [f"d{n}" for n in range(300)]
NAMES = [(ECOSYSTEMS[n % 4], f"lib{n}") for n in range(100)]


def text(name, n):
    """The n-th release of a package, in the way of its ecosystem."""
    return {"plain": f"1.{n}.0", "wren": f"1.{n}.0-rc.1+build.{n}", "heron": f"1!1.{n}.0.post1",
            "crane": f"1:1.{n}~rc1-1"}[name[0]]


@pytest.fixture(scope="module")
def full():
    """20 teams, 300 deployments of 30 packages, 100 packages, 3,000 releases, 600 advisories
    and 180 days, with a plan of 1,000 slots a day and 20 scans a day."""
    rng = random.Random(5)
    svc = Service()
    body = {"teams": [{"team_id": t, "token": team_token(t)} for t in TEAMS],
            "deployments": [deployment(d, rng.choice(TEAMS), rng.randint(1, 5),
                                       rng.sample(range(7), 3)) for d in DEPLOYMENTS],
            "feed_token": FEED, "scanner_token": SCANNER, "ops_token": OPS}
    ok(svc.reset(body), 204)
    model = Model(body)

    def release(name, n, day):
        ok(svc.release(name, text(name, n), day), 201)
        model.release(name, text(name, n), day)

    for name in NAMES:
        for n in range(12):
            release(name, n, 0)
    for d in DEPLOYMENTS:
        running = {p: text(p, rng.randint(0, 5)) for p in rng.sample(NAMES, 30)}
        ok(svc.scan(d, running, 0))
        model.scan(d, running, 0)
    later = [(name, n) for n in range(12, 30) for name in NAMES]
    for day in range(180):
        for name, n in later[day * 10:(day + 1) * 10]:
            release(name, n, day)
        for n in range(day * 600 // 180, (day + 1) * 600 // 180):
            low = rng.randint(0, 8)
            name = rng.choice(NAMES)
            sent = advisory(f"A{n}", name,
                            [(text(name, low), text(name, low + rng.randint(2, 20)))],
                            rng.randint(0, 100), rng.randint(0, 1000), day)
            ok(svc.post("/advisories", FEED, sent), 201)
            model.publish(sent)
            if rng.random() < 0.15:
                ok(svc.flag(f"A{n}", day))
                model.flag(f"A{n}", day)
        if day % 3 == 0:
            gone = NAMES[day % 100], text(NAMES[day % 100], 9)
            ok(svc.yank(*gone, day))
            model.yank(*gone, day)
        frozen = DEPLOYMENTS[day]
        ok(svc.freeze(frozen, day, day + 6, day), 201)
        model.freeze(frozen, day, day + 6, day)
        plan = ok(svc.plan(day, 1000), 201)["plan"]
        model.day = day
        if day % 30 == 0:
            model.check_plan(plan, day, 1000)
        moved = {}
        for up in plan["upgrades"]:
            if up["deployment_id"] in moved or len(moved) < 20:
                moved.setdefault(up["deployment_id"], {})[
                    (up["ecosystem"], up["package"])] = up["version"]
        for d, new in moved.items():
            running = {**model.deployments[d]["running"], **new}
            ok(svc.scan(d, running, day))
            model.scan(d, running, day)
    yield svc, model
    svc.close()


def test_full_volume(full):
    svc, model = full
    assert sum(map(len, model.releases.values())) == 3000 and len(model.advisories) == 600
    assert svc.exposures() == model.exposures()
    for e in ECOSYSTEMS:
        assert svc.exposures(ecosystem=e) == [x for x in model.exposures() if x["ecosystem"] == e]
    like(svc.summary(), model.summary())


def test_fifty_in_flight_at_full_volume(full):
    svc, model = full
    day = model.day
    start = svc.summary()

    def call(n):
        d, team = DEPLOYMENTS[n % 300], TEAMS[n % 20]
        kind = n % 7
        if kind == 0:
            return lambda: ok(svc.summary() and svc.get("/exposures", OPS, limit=500))
        if kind == 1:
            return lambda: ok(svc.get("/exposures", team_token(team), limit=500))
        if kind == 2:
            return lambda: ok(svc.get(f"/deployments/{d}", OPS))
        if kind == 3:
            return lambda: ok(svc.scan(d, model.deployments[d]["running"], day))
        if kind == 4:
            return lambda: ok(svc.change(d, day, criticality=model.deployments[d]["criticality"]))
        if kind == 5:
            return lambda: ok(svc.get("/exposures", OPS, after=f"{d}/A5", limit=500))
        return lambda: ok(svc.get(f"/advisories/A{n % 600}", OPS))

    together([call(n) for n in range(2100)])
    assert svc.summary() == start                      # the writes repeated what was there
    plans = together([lambda: svc.plan(day + 1, 1000)] * IN_FLIGHT)
    assert sorted(p.status_code for p in plans) == [201] + [409] * (IN_FLIGHT - 1)
    model.day = day + 1


def test_export_and_import_at_full_volume(full):
    svc, model = full
    document = ok(svc.get("/_test/export"))            # 1 s: §2 gives the export no more
    ok(svc.send("POST", "/_test/import", body=document), 204)
    assert svc.exposures() == model.exposures()


def test_restart_at_full_volume(full):
    """Healthy within 60 s, and then ready: the first answers are complete and in time."""
    _, model = full
    kill_and_start()
    again = Service()
    like(again.summary(), model.summary())
    assert again.exposures() == model.exposures()
    for d in DEPLOYMENTS[::10]:
        like(again.deployment(d), {"packages": model.record(d)["packages"]})
    again.close()
