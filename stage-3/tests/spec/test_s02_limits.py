"""§2: the full data volume, 1 s per request, 50 in flight, restart within 60 s.

`Service.send` holds every answer to 1 s (10 s for reset and import), so these checks only
have to load the service. The export has no longer limit in §2."""
import random
import time

import pytest

from model import Model
from support import (FEED, IN_FLIGHT, OPS, REPORT, SCANNER, Service, advisory, deployment,
                     kill_and_start, like, ok, team_token, together)
from versions import ECOSYSTEMS

TEAMS = [f"t{n}" for n in range(20)]
DEPLOYMENTS = [f"d{n}" for n in range(300)]
NAMES = [(ECOSYSTEMS[n % 4], f"lib{n}") for n in range(100)]
BROKEN = []     # what plans broke rules 3 and 4
PLANS = []      # how long each plan took
SCANS = {}      # what some of the scans reported: {(deployment, day): running}


def text(name, n):
    """The n-th release of a package, in the way of its ecosystem."""
    return {"plain": f"1.{n}.0", "wren": f"1.{n}.0-rc.1+build.{n}", "heron": f"1!1.{n}.0.post1",
            "crane": f"1:1.{n}~rc1-1"}[name[0]]


@pytest.fixture(scope="module")
def full():
    """20 teams, 300 deployments of 30 packages, 100 packages, 3,000 releases, 600 advisories
    and 180 days, with a plan of 1,000 slots a day and a scan of every deployment a day: 54,000
    scans, whose answers the service keeps for retries."""
    rng = random.Random(5)
    svc = Service()
    body = {"teams": [{"team_id": t, "token": team_token(t)} for t in TEAMS],
            "deployments": [deployment(d, rng.choice(TEAMS), rng.randint(1, 5),
                                       rng.sample(range(7), 3)) for d in DEPLOYMENTS],
            "feed_token": FEED, "scanner_token": SCANNER, "ops_token": OPS}
    ok(svc.reset(body), 204)
    model = Model(body)
    scans = 0

    number = {name: n for n, name in enumerate(NAMES)}

    def below(name):
        """What it requires: a client three of its ecosystem's six libraries, and the upper
        three of those one of the lower three."""
        mine, e = divmod(number[name], 4)
        return [NAMES[4 * lib + e] for lib in ({mine % 3, 3 + mine % 2, 5} if mine >= 6 else
                                               {mine - 3} if mine >= 3 else ())]

    def some_packages():
        """30 packages, each with all that it requires."""
        chosen = set()
        while len(chosen) < 30:
            more, todo = set(), [rng.choice(NAMES)]
            while todo:
                name = todo.pop()
                if name not in more:
                    more.add(name)
                    todo += below(name)
            if len(chosen | more) <= 30:
                chosen |= more
        return sorted(chosen)

    def release(name, n, day):
        """Every fourth release of a client moves the lower ends of its ranges up."""
        requires = [(q[1], text(name, n // 4 * 4) if n >= 12 else None, None) for q in below(name)]
        ok(svc.release(name, text(name, n), day, requires=requires), 201)
        model.release(name, text(name, n), day, requires)

    for name in NAMES:
        for n in range(12):
            release(name, n, 0)
    for d in DEPLOYMENTS:
        running = {p: text(p, rng.randint(0, 5)) for p in some_packages()}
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
                            [(text(name, low), text(name, low + rng.randint(2, 20)))
                             if n % 2 else (None, None)],            # half stay open for ever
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
        plan, took = svc.timed_plan(day, 1000)
        PLANS.append(took)
        model.day = day
        if day % 30 == 0:
            try:
                model.check_plan(plan, day, 1000)
            except AssertionError as error:     # told apart from the limits: a check of its own
                BROKEN.append(str(error))
        moved = {}
        for up in plan["upgrades"]:
            if up["deployment_id"] in moved or len(moved) < 20:
                moved.setdefault(up["deployment_id"], {})[
                    (up["ecosystem"], up["package"])] = up["version"]
        for d, new in moved.items():
            running = {**model.deployments[d]["running"], **new}
            ok(svc.scan(d, running, day))
            model.scan(d, running, day)
        # The others run what they ran, so for the model nothing changes.
        rest = [d for d in DEPLOYMENTS if d not in moved] if day else DEPLOYMENTS
        scans += len(moved) if day else 0
        for answer in together([lambda d=d: svc.scan(d, model.deployments[d]["running"], day,
                                                     key=f"{d} on {day}") for d in rest],
                               width=8):              # more only wait for this client
            ok(answer)
        for d in rest:
            model.deployments[d]["last_scan_day"] = day
        SCANS.update({(d, day): model.deployments[d]["running"] for d in rest[::25]
                      if day % 30 == 0})
        scans += len(rest)
    assert scans == 54_000
    yield svc, model
    svc.close()


def test_full_volume(full):
    svc, model = full
    assert sum(map(len, model.releases.values())) == 3000 and len(model.advisories) == 600
    assert svc.exposures() == model.exposures()
    rows = model.exposures()
    assert len(rows) > 20_000 and sum(len(e["via"]) > 1 for e in rows) > 5_000
    for e in ECOSYSTEMS:
        assert svc.exposures(ecosystem=e) == [x for x in model.exposures() if x["ecosystem"] == e]
    like(svc.summary(), model.summary())


def test_plans_at_full_volume(full):
    """Rules 3 and 4 on seven of the 180 plans, and the time of them all (D33)."""
    assert full and not BROKEN, BROKEN[0][:600]
    REPORT.append(f"54,000 scans: slowest of 180 plans {max(PLANS):.3f} s")
    assert max(PLANS) <= 0.6, f"a plan took {max(PLANS):.2f} s, D33 allows 0.6 s"


def test_fifty_in_flight_at_full_volume(full):
    svc, model = full
    day = model.day
    start = svc.summary()

    def call(n):
        d, team = DEPLOYMENTS[n % 300], TEAMS[n % 20]
        kind, then = n % 10, n * 7 % 180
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
        if kind == 6:
            return lambda: ok(svc.get("/exposures", OPS, as_of=then, limit=500))
        if kind == 7:
            return lambda: ok(svc.get("/exposures", team_token(team), as_of=then, limit=500,
                                      after=f"{d}/A5"))
        if kind == 8:
            return lambda: ok(svc.get("/summary", OPS, as_of=then))
        if kind == 9 and n % 20 == 9:
            return lambda: ok(svc.get(f"/deployments/{d}", OPS, as_of=then))
        return lambda: ok(svc.get(f"/advisories/A{n % 600}", OPS))

    together([call(n) for n in range(2100)])
    assert svc.summary() == start                      # the writes repeated what was there
    plans = together([lambda: svc.plan(day + 1, 1000)] * IN_FLIGHT)
    assert sorted(p.status_code for p in plans) == [201] + [409] * (IN_FLIGHT - 1)
    model.day = day + 1


def test_the_past_at_full_volume(full):
    """Every part of the 180 days, also the early ones; each read within 1 s."""
    svc, model = full
    for day in (0, 1, 45, 90, 135, 178, 179):
        assert svc.exposures(as_of=day) == model.exposures(day), day
        like(svc.summary(as_of=day), model.summary(day))
        for d in DEPLOYMENTS[::50]:
            like(svc.deployment(d, as_of=day), model.record(d, day))


def test_export_and_import_at_full_volume(full):
    svc, model = full

    def stored():
        """The kept answers of old scans. The scans are stale by now, so a lost answer shows."""
        answers = [svc.scan(d, running, day, key=f"{d} on {day}")
                   for (d, day), running in SCANS.items()]
        return [(ok(a), a.content)[1] for a in answers]

    first = stored()
    assert len(first) > 60
    began = time.perf_counter()
    document = svc.get("/_test/export")                # 1 s: §2 gives the export no more
    exported = time.perf_counter() - began
    ok(document)
    began = time.perf_counter()
    ok(svc.send("POST", "/_test/import", raw=document.text), 204)
    REPORT.append(f"54,000 scans: export {exported:.3f} s, {len(document.content) / 1e6:.1f} MB; "
                  f"import {time.perf_counter() - began:.3f} s")
    assert svc.exposures() == model.exposures()
    assert stored() == first
    for day in (0, 90, 178):
        assert svc.exposures(as_of=day) == model.exposures(day)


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
