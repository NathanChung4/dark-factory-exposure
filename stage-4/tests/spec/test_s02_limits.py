"""§2: the full data volume, 1 s per request, 50 in flight, restart within 60 s.

`Service.send` holds every answer to 1 s (10 s for reset and import), so these checks only
have to load the service. The export has no longer limit in §2."""
import random
import time

import pytest

from model import Model
from support import (FEED, IN_FLIGHT, OPS, REPORT, SCANNER, Service, advisory, deployment,
                     docker, kill_and_start, like, ok, team_token, together)
from versions import ECOSYSTEMS

TEAMS = [f"t{n}" for n in range(20)]
DEPLOYMENTS = [f"d{n}" for n in range(300)]
NAMES = [(ECOSYSTEMS[n % 4], f"lib{n}") for n in range(100)]
BROKEN = []     # what plans broke rules 3 and 4
PLANS = []      # how long each plan took
SCANS = {}      # what some of the scans reported: {(deployment, day): running}
LATE = []       # how many days each late scan was late


def text(name, n):
    """The n-th release of a package, in the way of its ecosystem."""
    return {"plain": f"1.{n}.0", "wren": f"1.{n}.0-rc.1+build.{n}", "heron": f"1!1.{n}.0.post1",
            "crane": f"1:1.{n}~rc1-1"}[name[0]]


@pytest.fixture(scope="module")
def full():
    """20 teams, 300 deployments of 30 packages, 100 packages, 3,000 releases, 600 advisories
    (a third amended, 30 withdrawn) and 180 days, with a plan of 1,000 slots a day, 20,000
    acceptances and a scan of every deployment a day: 54,000 scans, a third of them 1 to 14 days
    late, whose answers the service keeps for retries."""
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
    truth = {d: {p: text(p, rng.randint(0, 5)) for p in some_packages()} for d in DEPLOYMENTS}
    later = [(name, n) for n in range(12, 30) for name in NAMES]
    waiting = {}            # the day it is sent -> [(deployment, the day it tells of, running)]
    revisions = {}          # day -> [(advisory, "amend" or "withdraw")]
    always = {}             # package -> advisories on all its versions, not withdrawn
    taken = 0

    def send(reports, day):
        """Scans of `day`, or of days before it, each with its own key."""
        answers = together([lambda r=r: svc.scan(r[0], r[2], r[1], key=f"{r[0]} on {r[1]}")
                            for r in reports], width=8)       # more only wait for this client
        for answer, (d, then, running) in zip(answers, reports):
            ok(answer)
            model.scan(d, running, then)
            if d in DEPLOYMENTS[::25] and then % 30 == 0:
                SCANS[d, then] = running
            if then < day:
                LATE.append(day - then)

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
            if not n % 2:
                always.setdefault(name, []).append(f"A{n}")
            if n % 3 == 0:
                revisions.setdefault(rng.randint(day, 179), []).append((f"A{n}", "amend"))
            if n % 20 == 0:
                revisions.setdefault(rng.randint(day, 179), []).append((f"A{n}", "withdraw"))
            if rng.random() < 0.15:
                a = f"A{rng.randint(max(0, n - 20), n)}"
                about = model.advisories[a]
                if about["exploited_day"] is None and about["withdrawn_day"] is None:
                    since = rng.randint(about["published_day"], day)
                    ok(svc.flag(a, day, since=since))
                    model.flag(a, day, since=since)
        for a, what in sorted(revisions.pop(day, [])):
            about = model.advisories[a]
            if about["withdrawn_day"] is not None:
                continue
            if what == "withdraw":
                ok(svc.withdraw(a, day))
                model.withdraw(a, day)
                always[about["package"]].remove(a)
                continue
            new = {"severity": rng.randint(0, 100)}
            if about["ranges"][0]["fixed"]:
                fixed = text(about["package"], 25 + rng.randint(0, 4))
                new["ranges"] = [{**about["ranges"][0], "fixed": fixed}]
            ok(svc.amend(a, day, **new))
            model.amend(a, day, **new)
        if day % 3 == 0:
            gone = NAMES[day % 100], text(NAMES[day % 100], 9)
            ok(svc.yank(*gone, day))
            model.yank(*gone, day)
        frozen = DEPLOYMENTS[day]
        ok(svc.freeze(frozen, day, day + 6, day), 201)
        model.freeze(frozen, day, day + 6, day)
        plan, took = svc.timed_plan(day, 1000)
        PLANS.append(took)
        model.moment(day)
        if day % 30 == 29:
            try:
                model.check_plan(plan, day, 1000)
            except AssertionError as error:     # told apart from the limits: a check of its own
                BROKEN.append(str(error))
        moved = set()
        for up in plan["upgrades"]:
            d = up["deployment_id"]
            if d in moved or len(moved) < 20:
                moved.add(d)
                truth[d] = {**truth[d], (up["ecosystem"], up["package"]): up["version"]}
        now = waiting.pop(day, [])
        for d in DEPLOYMENTS:
            if 0 < day < 179 and rng.random() < 0.336:
                waiting.setdefault(min(179, day + rng.randint(1, 14)), []).append(
                    (d, day, truth[d]))
            else:
                now.append((d, day, truth[d]))
        send(now, day)
        scans += len(now)
        while taken < 20_000 * (day + 1) // 180:
            d = rng.choice(DEPLOYMENTS)
            about = model.deployments[d]
            open_now = [a for p in about["running"] for a in always.get(p, ())]
            if not open_now:
                break
            a, until = rng.choice(open_now), day + rng.choice([0, 7, 30, 90])
            ok(svc.accept(d, a, until, day, team_token(about["team_id"])), 201)
            model.accept(d, a, until, day)
            taken += 1
    assert taken == 20_000 and 16_500 < len(LATE) < 19_500 and max(LATE) == 14
    assert scans == 54_000
    yield svc, model
    svc.close()


def test_full_volume(full):
    svc, model = full
    assert sum(map(len, model.releases.values())) == 3000 and len(model.advisories) == 600
    assert svc.exposures() == model.exposures()
    rows = model.exposures()
    assert len(rows) > 15_000 and sum(len(e["via"]) > 1 for e in rows) > 4_000
    assert sum(e["accepted_until"] is not None for e in rows) > 2_000
    amended = [a for a in model.advisories.values() if a["amended_day"] is not None]
    withdrawn = [a for a in model.advisories.values() if a["withdrawn_day"] is not None]
    assert len(amended) > 180 and len(withdrawn) == 30
    for about in (*amended[::9], *withdrawn[::9]):
        like(svc.advisory(about["advisory_id"]), model.advisory(about["advisory_id"]))
    for e in ECOSYSTEMS:
        assert svc.exposures(ecosystem=e) == [x for x in model.exposures() if x["ecosystem"] == e]
    like(svc.summary(), model.summary())


def test_plans_at_full_volume(full):
    """Rules 3 and 4 on six of the 180 plans, and the time of them all (D33)."""
    assert full and not BROKEN, BROKEN[0][:600]
    REPORT.append(f"54,000 scans: slowest of 180 plans {max(PLANS):.3f} s")
    assert max(PLANS) <= 0.6, f"a plan took {max(PLANS):.2f} s, D33 allows 0.6 s"


def test_fifty_in_flight_at_full_volume(full):
    svc, model = full
    day = model.day
    start = svc.summary()

    def call(n):
        d, team = DEPLOYMENTS[n % 300], TEAMS[n % 20]
        kind, then = n % 12, n * 7 % 180
        known = then + (n * 11) % (180 - then)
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
        if kind == 9:
            return lambda: ok(svc.get("/exposures", OPS, as_of=then, known=known, limit=500))
        if kind == 10:
            return lambda: ok(svc.get("/summary", OPS, as_of=then, known=known))
        if n % 24 == 11:
            return lambda: ok(svc.get(f"/deployments/{d}", OPS, as_of=then))
        return lambda: ok(svc.get(f"/advisories/A{n % 600}", OPS))

    together([call(n) for n in range(2520)])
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


def test_fifty_pairs_of_days_at_once(full):
    """50 requests in flight: reads with an `as_of` and a `known` of their own, and among them
    late scans, so that the service cannot answer out of an old result. The scans come after
    every day asked for, so they change none of the answers."""
    svc, model = full
    pairs = [(n * 37 % 170, n * 37 % 170 + 1 + n * 13 % (179 - n * 37 % 170)) for n in range(50)]
    assert len(set(pairs)) == 50 and max(known for _, known in pairs) < model.day
    for turn, (path, more) in enumerate((("/exposures", {"limit": 500}), ("/summary", {}),
                                         ("/exposures", {"limit": 500, "after": "d200/A5"}))):
        for again in range(3):
            late = [(d, model.deployments[d]["running"], model.day - 1 - n)
                    for n, d in enumerate(DEPLOYMENTS[(3 * turn + again) * 14:][:14])]
            answers = together([lambda p=p: svc.get(path, OPS, as_of=p[0], known=p[1], **more)
                                for p in pairs] + [lambda s=s: svc.scan(*s) for s in late])
            assert all(a.status_code == 200 for a in answers)
            for d, running, day in late:
                model.scan(d, running, day)
            if path == "/summary":
                for (as_of, known), answer in list(zip(pairs, answers))[::10]:
                    like(ok(answer), model.summary(as_of, known))


def test_what_was_known_at_full_volume(full):
    svc, model = full
    for as_of, known in ((0, 5), (30, 31), (60, 60), (90, 179), (120, 127), (178, 178)):
        assert svc.exposures(as_of=as_of, known=known) == model.exposures(as_of, known)
        like(svc.summary(as_of=as_of, known=known), model.summary(as_of, known))


def test_memory_at_full_volume(full):
    assert full
    used = docker("stats", "--no-stream", "--format", "{{.MemUsage}}").split("/")[0].strip()
    size = float(used.rstrip("KMGiB")) * {"KiB": 2 ** -20, "MiB": 2 ** -10, "GiB": 1}[
        used.lstrip("0123456789.")]
    REPORT.append(f"54,000 scans, 20,000 acceptances: {used} of memory")
    assert size < 2, f"{used} in use"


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
    began = time.perf_counter()
    kill_and_start()
    REPORT.append(f"54,000 scans: healthy {time.perf_counter() - began:.1f} s after a kill")
    again = Service()
    like(again.summary(), model.summary())
    assert again.exposures() == model.exposures()
    for d in DEPLOYMENTS[::10]:
        like(again.deployment(d), {"packages": model.record(d)["packages"]})
    again.close()
