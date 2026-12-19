"""An independent model of the service: §1, §8, §9 and §11 as stage 2 changes them, with
packages in ecosystems, yanks, freezes and plans that count slots."""
from __future__ import annotations

import random

import versions
from support import FEED, OPS, advisory, deployment, fleet, like, ok, recorded, team_token

FIX_DAYS = ((90, 7), (70, 30), (40, 90), (0, 180))
ALWAYS = (0, 1, 2, 3, 4, 5, 6)


def package(row):
    """The package a record or a request names, as (ecosystem, name)."""
    return row.get("ecosystem", "plain"), row["package"]


class Model:
    def __init__(self, body):
        self.deployments = {d["deployment_id"]: {**d, "running": {}, "last_scan_day": None,
                                                 "freezes": []} for d in body["deployments"]}
        self.day = 0
        self.releases = {}      # package -> versions as released
        self.yanked = set()     # (package, version as released)
        self.advisories = {}
        self.open = {}          # (deployment_id, advisory_id) -> opened day

    def released(self, p, version):
        """The release of this version as it was written, or None."""
        return next((r for r in self.releases.get(p, []) if versions.same(p[0], r, version)), None)

    def release(self, p, version, day):
        self.day = day
        self.releases.setdefault(p, []).append(version)

    def yank(self, p, version, day):
        self.day = day
        self.yanked.add((p, self.released(p, version)))

    def freeze(self, deployment_id, first, last, day):
        self.day = day
        self.deployments[deployment_id]["freezes"].append((first, last))

    def publish(self, body):
        self.day = body["day"]
        self.advisories[body["advisory_id"]] = {**body, "package": package(body),
                                                "exploited_day": None}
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
        p = about["package"]
        version = self.deployments[d]["running"].get(p)
        if version is not None and versions.inside(p[0], version, about["ranges"]):
            self.open.setdefault((d, a), self.day)
        else:
            self.open.pop((d, a), None)

    # what the service should answer

    def exposures(self):
        rows = []
        for (d, a), opened in sorted(self.open.items()):
            about = self.advisories[a]
            ecosystem, name = about["package"]
            fix_by = opened + next(n for low, n in FIX_DAYS if about["severity"] >= low)
            rows.append({"deployment_id": d, "advisory_id": a, "ecosystem": ecosystem,
                         "package": name,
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
                "packages": recorded(about["running"])}

    # rules 3 and 4, as stage 2 counts them

    def workable(self, d, day):
        """Whether a plan may touch the deployment on `day`: its windows and its freezes."""
        about = self.deployments[d]
        return day % 7 in about["windows"] and not any(
            first <= day <= last for first, last in about["freezes"])

    def targets(self, d, p):
        """The released versions, not yanked, newer than the deployment runs, oldest first."""
        runs = self.deployments[d]["running"][p]
        return versions.ordered(p[0], [v for v in self.releases.get(p, ())
                                       if (p, v) not in self.yanked
                                       and versions.older(p[0], runs, v)])

    def closers(self, d, a):
        about = self.advisories[a]
        p = about["package"]
        return [v for v in self.targets(d, p) if not versions.inside(p[0], v, about["ranges"])]

    def slots(self, upgrades):
        """The slots that (deployment, package, released version) take: one for each version of
        a package of `wren`, `heron` or `crane`, one for each upgrade of a `plain` one."""
        return len({(d if p[0] == "plain" else None, p, v) for d, p, v in upgrades})

    def check_plan(self, plan, day, slots):
        """Assert that the plan keeps rules 3 and 4."""
        assert (plan["day"], plan["slots"]) == (day, slots)
        taken, upgrades = set(), []
        for up in plan["upgrades"]:
            d, p, v = up["deployment_id"], (up["ecosystem"], up["package"]), up["version"]
            about = self.deployments[d]
            assert day % 7 in about["windows"], f"{up}: day {day} is not in {about['windows']}"
            assert self.workable(d, day), f"{up}: frozen on day {day}: {about['freezes']}"
            assert p in about["running"], f"{up}: the deployment does not run the package"
            release = self.released(p, v)
            assert release is not None, f"{up}: not released"
            assert (p, release) not in self.yanked, f"{up}: yanked"
            assert release in self.targets(d, p), f"{up}: not newer than {about['running'][p]}"
            assert (d, p) not in taken, f"{up}: second upgrade of one deployment and package"
            taken.add((d, p))
            upgrades.append((d, p, release))
        used = self.slots(upgrades)
        assert used <= slots, f"{used} slots used of {slots}"
        if used < slots:
            missed = [(d, a) for d, a in sorted(self.open)
                      if (d, self.advisories[a]["package"]) not in taken
                      and self.workable(d, day) and self.closers(d, a)]
            assert not missed, f"{used} of {slots} slots used; could still close {missed[:5]}"


class Play:
    """Random days sent to a service and to the model. A day is `events()`, then `plan()`."""

    def __init__(self, svc, seed, count=12, pool=None, slots=(0, 1, 2, 3, 5, 1000), judge=None):
        self.svc, self.rng, self.slots, self.judge = svc, random.Random(seed), slots, judge
        # two names, each in every ecosystem
        self.pool = pool or [(e, n) for e in versions.ECOSYSTEMS for n in ("liba", "libb")]
        rng = self.rng
        self.body = fleet([deployment(f"d{n}", rng.choice(["t1", "t2"]), rng.randint(1, 5),
                                      rng.sample(range(7), rng.choice([1, 2, 2, 3, 7])))
                           for n in range(count)])
        ok(svc.reset(self.body), 204)
        self.model = Model(self.body)
        self.day, self.serial = 0, 0
        self.stage = 2          # 1 while a stage 1 service is played: no yanks, freezes, ecosystems

    def release(self, p):
        version = versions.generate(self.rng, p[0])
        fresh = self.model.released(p, version) is None
        ok(self.svc.release(p, version, self.day), 201 if fresh else 409)
        if fresh:
            self.model.release(p, version, self.day)

    def run_something(self, p):
        """A released version of the package, sometimes written another way."""
        version = self.rng.choice(self.model.releases[p])
        return versions.respell(self.rng, p[0], version) if self.rng.random() < 0.3 else version

    def scan(self, d, running):
        ok(self.svc.scan(d, running, self.day))
        self.model.scan(d, running, self.day)

    def advise(self):
        rng, model = self.rng, self.model
        self.serial += 1
        p = rng.choice(self.pool)
        pairs = []
        while len(pairs) < rng.choice([1, 1, 2, 3]):
            ends = [rng.choice(model.releases[p] + [versions.generate(rng, p[0])])
                    for _ in range(2)]
            low, high = versions.ordered(p[0], ends)
            if not versions.same(p[0], low, high):
                pairs.append((rng.choice([low, low, None]), rng.choice([high, high, high, None])))
        sent = advisory(f"A{self.serial}", p, pairs, rng.choice([0, 20, 39, 40, 69, 70, 89, 90,
                                                                 100]),
                        rng.randint(0, 1000), self.day)
        ok(self.svc.post("/advisories", FEED, sent), 201)
        model.publish(sent)

    def yank(self):
        left = [(p, v) for p in self.pool for v in self.model.releases[p]
                if (p, v) not in self.model.yanked]
        p, released = self.rng.choice(left)
        answer = ok(self.svc.yank(p, versions.respell(self.rng, p[0], released), self.day))
        like(answer["yank"], {"ecosystem": p[0], "package": p[1], "version": released,
                              "day": self.day})
        self.model.yank(p, released, self.day)

    def freeze(self):
        rng = self.rng
        d = rng.choice(list(self.model.deployments))
        first = self.day + rng.randint(0, 3)
        last = first + rng.randint(0, 5)
        token = rng.choice([OPS, team_token(self.model.deployments[d]["team_id"])])
        ok(self.svc.freeze(d, first, last, self.day, token), 201)
        self.model.freeze(d, first, last, self.day)

    def events(self):
        """The day's feed, scans and changes."""
        rng, model, day = self.rng, self.model, self.day
        for p in self.pool if day == 0 else rng.sample(self.pool, 2):
            for _ in range(4 if day == 0 else 1):
                self.release(p)
        for d in model.deployments:
            if day == 0 or rng.random() < 0.06:
                few = rng.randint(0 if day else 2, min(6, len(self.pool)))
                self.scan(d, {p: self.run_something(p) for p in rng.sample(self.pool, few)})
        for _ in range(rng.choice([0, 1, 1, 2, 3])):
            self.advise()
        quiet = [a for a, about in model.advisories.items() if about["exploited_day"] is None]
        if quiet and rng.random() < 0.3:
            a = rng.choice(quiet)
            ok(self.svc.flag(a, day))
            model.flag(a, day)
        if rng.random() < 0.2:
            d = rng.choice(list(model.deployments))
            new = rng.choice([{"criticality": rng.randint(1, 5)},
                              {"windows": rng.sample(range(7), rng.randint(1, 4))}])
            ok(self.svc.change(d, day, **new))
            model.change(d, day, **new)
        if self.stage > 1 and rng.random() < 0.4:
            self.yank()
        if self.stage > 1 and rng.random() < 0.4:
            self.freeze()

    def compare(self):
        like(self.svc.exposures(), self.model.exposures())
        like(self.svc.summary(), self.model.summary())

    def compare_records(self):
        for d in self.model.deployments:
            like(self.svc.deployment(d), self.model.record(d))

    def plan(self):
        """Ask for the day's plan, check it and carry most of it out; then the day is over."""
        rng, model, day = self.rng, self.model, self.day
        n = rng.choice(self.slots)
        plan = ok(self.svc.plan(day, n), 201)["plan"]
        if self.stage == 1:
            plan["upgrades"] = [{"ecosystem": "plain", **up} for up in plan["upgrades"]]
        model.day = day
        model.check_plan(plan, day, n)
        if self.judge:
            self.judge(model, plan)
        moved = {}
        for up in plan["upgrades"]:
            if rng.random() < 0.85:
                running = moved.setdefault(up["deployment_id"], dict(
                    model.deployments[up["deployment_id"]]["running"]))
                running[(up["ecosystem"], up["package"])] = up["version"]
        for d, running in moved.items():
            self.scan(d, running)
        self.day += 1

    def play(self, days, compare=True):
        for _ in range(days):
            self.events()
            if compare:
                self.compare()
            self.plan()
