"""An independent model of §1, §8, §9 and §11, and the rules a plan must keep."""
from __future__ import annotations

import functools
import random

from support import advisory, deployment, fleet, packages

FIX_DAYS = ((90, 7), (70, 30), (40, 90), (0, 180))


@functools.lru_cache(maxsize=None)
def number(version):
    return tuple(int(part) for part in version.split("."))


def inside(version, ranges):
    v = number(version)
    return any((r["introduced"] is None or v >= number(r["introduced"]))
               and (r["fixed"] is None or v < number(r["fixed"])) for r in ranges)


class Model:
    def __init__(self, body):
        self.deployments = {d["deployment_id"]: {**d, "running": {}, "last_scan_day": None}
                            for d in body["deployments"]}
        self.day = 0
        self.releases = {}
        self.advisories = {}
        self.open = {}          # (deployment_id, advisory_id) -> opened day

    def release(self, package, version, day):
        self.day = day
        self.releases.setdefault(package, []).append(version)

    def publish(self, body):
        self.day = body["day"]
        self.advisories[body["advisory_id"]] = {**body, "exploited_day": None}
        for d in self.deployments:
            self._settle(d, body["advisory_id"])

    def flag(self, advisory_id, day):
        self.day = day
        self.advisories[advisory_id]["exploited_day"] = day

    def scan(self, deployment_id, running, day):
        self.day = day
        self.deployments[deployment_id].update(running=dict(running), last_scan_day=day)
        for a in self.advisories:
            self._settle(deployment_id, a)

    def change(self, deployment_id, day, **new):
        self.day = day
        self.deployments[deployment_id].update(new)

    def _settle(self, d, a):
        about = self.advisories[a]
        version = self.deployments[d]["running"].get(about["package"])
        if version is not None and inside(version, about["ranges"]):
            self.open.setdefault((d, a), self.day)
        else:
            self.open.pop((d, a), None)

    # what the service should answer

    def exposures(self):
        rows = []
        for (d, a), opened in sorted(self.open.items()):
            about = self.advisories[a]
            fix_by = opened + next(n for low, n in FIX_DAYS if about["severity"] >= low)
            rows.append({"deployment_id": d, "advisory_id": a, "package": about["package"],
                         "version": self.deployments[d]["running"][about["package"]],
                         "opened_day": opened, "fix_by": fix_by,
                         "exploited": about["exploited_day"] is not None,
                         "overdue": self.day > fix_by})
        return rows

    def summary(self):
        rows = self.exposures()
        risk = sum(self.deployments[r["deployment_id"]]["criticality"]
                   * self.advisories[r["advisory_id"]]["severity"]
                   * (10 if r["exploited"] else 1) * (5 if r["overdue"] else 1) for r in rows)
        return {"day": self.day, "open_exposures": len(rows), "risk": risk,
                "overdue": sum(r["overdue"] for r in rows),
                "exploited_open": sum(r["exploited"] for r in rows)}

    def record(self, d):
        about = self.deployments[d]
        return {"deployment_id": d, "team_id": about["team_id"], "windows": about["windows"],
                "criticality": about["criticality"], "last_scan_day": about["last_scan_day"],
                "packages": packages(dict(sorted(about["running"].items())))}

    # §1 rules 3 and 4

    def check_plan(self, plan, day, slots):
        """Assert that the plan keeps rules 3 and 4."""
        assert (plan["day"], plan["slots"]) == (day, slots)
        taken = set()
        for up in plan["upgrades"]:
            d, p, v = up["deployment_id"], up["package"], up["version"]
            about = self.deployments[d]
            assert day % 7 in about["windows"], f"{up}: day {day} is not in {about['windows']}"
            assert p in about["running"], f"{up}: the deployment does not run the package"
            assert v in self.releases[p], f"{up}: not released"
            assert number(v) > number(about["running"][p]), f"{up}: not newer than it runs"
            assert (d, p) not in taken, f"{up}: second upgrade of one deployment and package"
            taken.add((d, p))
        assert len(taken) <= slots
        if len(taken) < slots:
            missed = [(d, a) for d, a in self.closable(day)
                      if (d, self.advisories[a]["package"]) not in taken]
            assert not missed, f"{len(taken)} of {slots} slots used; could still close {missed[:5]}"

    def closable(self, day):
        """Open exposures some upgrade allowed by rule 3 would close."""
        for d, a in sorted(self.open):
            about, where = self.advisories[a], self.deployments[d]
            runs = number(where["running"][about["package"]])
            if day % 7 in where["windows"] and any(
                    number(v) > runs and not inside(v, about["ranges"])
                    for v in self.releases.get(about["package"], [])):
                yield d, a


def random_body(rng, count):
    return fleet([deployment(f"d{n}", rng.choice(["t1", "t2"]), rng.randint(1, 5),
                             rng.sample(range(7), rng.choice([1, 2, 2, 3, 7])))
                  for n in range(count)])


def random_ranges(rng, versions):
    """One to three ranges whose ends are near the package's versions, some never fixed."""
    out = []
    for _ in range(rng.choice([1, 1, 2, 3])):
        low, high = sorted(rng.sample(versions + ["0.0.1", "50.0.0"], 2), key=number)
        out.append((rng.choice([low, low, None]), rng.choice([high, high, high, None])))
    return out


def random_version(rng):
    return f"{rng.randint(0, 2)}.{rng.choice([0, 1, 2, 9, 10, 11])}.{rng.randint(0, 12)}"


def play(svc, seed, days=40, count=12, names=6, slots=(0, 1, 2, 3, 5, 1000), judge=None):
    """Random days sent to the service and to the model; yields (model, day) after each day's
    feed and scans, then asks for that day's plan, checks it and carries most of it out.
    `judge(model, plan)` may check more of a plan."""
    rng = random.Random(seed)
    body = random_body(rng, count)
    assert svc.reset(body).status_code == 204
    model = Model(body)
    pool = [f"p{n}" for n in range(names)]
    serial = 0
    for day in range(days):
        for p in pool if day == 0 else rng.sample(pool, 2):
            for _ in range(4 if day == 0 else 1):
                version = random_version(rng)
                status = svc.release(p, version, day).status_code
                fresh = version not in model.releases.get(p, [])
                assert status == (201 if fresh else 409)
                if fresh:
                    model.release(p, version, day)
        for d in model.deployments:
            if day == 0 or rng.random() < 0.06:
                running = {p: rng.choice(model.releases[p])
                           for p in rng.sample(pool, rng.randint(0 if day else 2, names))}
                assert svc.scan(d, running, day).status_code == 200
                model.scan(d, running, day)
        for _ in range(rng.choice([0, 1, 1, 2])):
            serial += 1
            p = rng.choice(pool)
            sent = advisory(f"A{serial}", p, random_ranges(rng, sorted(set(model.releases[p]))),
                            rng.choice([0, 20, 39, 40, 69, 70, 89, 90, 100]),
                            rng.randint(0, 1000), day)
            assert svc.post("/advisories", "tok-feed", sent).status_code == 201
            model.publish(sent)
        quiet = [a for a, about in model.advisories.items() if about["exploited_day"] is None]
        if quiet and rng.random() < 0.3:
            a = rng.choice(quiet)
            assert svc.flag(a, day).status_code == 200
            model.flag(a, day)
        if rng.random() < 0.2:
            d = rng.choice(list(model.deployments))
            new = rng.choice([{"criticality": rng.randint(1, 5)},
                              {"windows": rng.sample(range(7), rng.randint(1, 4))}])
            assert svc.change(d, day, **new).status_code == 200
            model.change(d, day, **new)
        yield model, day
        n = rng.choice(slots)
        answer = svc.plan(day, n)
        assert answer.status_code == 201, answer.text
        model.day = day
        plan = answer.json()["plan"]
        model.check_plan(plan, day, n)
        if judge:
            judge(model, plan)
        moved = {}
        for up in plan["upgrades"]:
            if rng.random() < 0.85:
                running = moved.setdefault(up["deployment_id"], dict(
                    model.deployments[up["deployment_id"]]["running"]))
                running[up["package"]] = up["version"]
        for d, running in moved.items():
            assert svc.scan(d, running, day).status_code == 200
            model.scan(d, running, day)
