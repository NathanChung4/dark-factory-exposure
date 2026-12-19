"""An independent model of the service: §1, §8, §9 and §11 as stages 2 to 4 change them, with
packages in ecosystems, yanks, freezes, plans that count slots, releases that require others,
the top-level packages that bring one in, accepted risk, and the fleet at the end of every
earlier day, as it is known now or was known on a later day."""
from __future__ import annotations

import itertools

import random

import versions
from support import (FEED, OPS, advisory, deployment, fleet, like, ok, ranges_of, recorded,
                     team_token)

FIX_DAYS = ((90, 7), (70, 30), (40, 90), (0, 180))
ALWAYS = (0, 1, 2, 3, 4, 5, 6)


def package(row):
    """The package a record or a request names, as (ecosystem, name)."""
    return row.get("ecosystem", "plain"), row["package"]


class Model:
    """Keeps what each accepted request said, and works every answer out of that anew. A moment
    is (day, number of the request in the order of acceptance); a read looks at the moments up
    to the end of a day, among the requests accepted before a cut (`known`)."""

    def __init__(self, body):
        self.deployments = {d["deployment_id"]: {**d, "running": {}, "last_scan_day": None,
                                                 "freezes": []} for d in body["deployments"]}
        self.first = {d: dict(about) for d, about in self.deployments.items()}
        self.scans = {d: [] for d in self.deployments}      # -> [(moment, running)]
        self.changes = {d: [] for d in self.deployments}    # -> [(moment, what is new)]
        self.terms = {}         # advisory -> [(moment, ranges or () once withdrawn, severity)]
        self.flags = {}         # advisory -> (number of the request, exploited day)
        self.acceptances = {}   # (deployment, advisory) -> [(number, from, until)]
        self.accepted = 0       # the number of the next request
        self.rises = []         # [(new highest day, number of the request that raised it)]
        self._day = 0
        self.releases = {}      # package -> versions as released
        self.requires = {}      # (package, version as released) -> [(package, range)]
        self._viable = {}       # caches of `viable` and `alike`
        self._alike = {}
        self._wants = {}        # (package, version) -> what it requires
        self._known = {}        # (package, version) -> the same version as released
        self._open = None, {}   # what `open` gave, and for which state
        self.yanked = set()     # (package, version as released)
        self.advisories = {}

    @property
    def day(self):
        """The highest accepted day. A late scan does not lower it."""
        return self._day

    @day.setter
    def day(self, new):
        if new > self._day:
            self.rises.append((new, self.accepted))
            self._day = new

    def moment(self, day):
        """The moment of a request that the service now accepts."""
        self.day = day
        self.accepted += 1
        return day, self.accepted - 1

    def cut(self, known):
        """The number of the first request of a day after `known`: those before it count."""
        if known is None:
            return self.accepted
        return next((number for day, number in self.rises if day > known), self.accepted)

    @property
    def open(self):
        """The exposures that hold now: {(deployment_id, advisory_id): opened day}."""
        state = self.accepted, self._day
        if self._open[0] != state:
            self._open = state, self.opened(self._day, self.accepted)
        return self._open[1]

    def released(self, p, version):
        """The release of this version as it was written, or None."""
        if (p, version) not in self._known:
            found = next((r for r in self.releases.get(p, []) if versions.same(p[0], r, version)),
                         None)
            if found is None:
                return None
            self._known[p, version] = found
        return self._known[p, version]

    def release(self, p, version, day, requires=()):
        """`requires`: [(name, introduced, fixed)], in the release's own ecosystem."""
        self.moment(day)
        self.releases.setdefault(p, []).append(version)
        self.requires[p, version] = [((p[0], name), {"introduced": low, "fixed": high})
                                     for name, low, high in requires]

    def wants(self, p, version):
        """What the release that `version` is the same version as requires."""
        if (p, version) not in self._wants:
            release = self.released(p, version)
            if release is None:
                return []
            self._wants[p, version] = self.requires.get((p, release), [])
        return self._wants[p, version]

    def yank(self, p, version, day):
        self.moment(day)
        self.yanked.add((p, self.released(p, version)))

    def freeze(self, deployment_id, first, last, day):
        self.moment(day)
        about = self.deployments[deployment_id]
        about["freezes"] = about["freezes"] + [(first, last)]

    def publish(self, body):
        a = body["advisory_id"]
        self.advisories[a] = {
            "advisory_id": a, "ecosystem": body.get("ecosystem", "plain"),
            "package": package(body), "ranges": body["ranges"], "severity": body["severity"],
            "likelihood": body["likelihood"], "published_day": body["day"],
            "exploited_day": None, "amended_day": None, "withdrawn_day": None}
        self.terms[a] = [(self.moment(body["day"]), body["ranges"], body["severity"])]

    def amend(self, a, day, **new):
        """`new`: `ranges`, `severity` or both."""
        about = self.advisories[a]
        about.update(new, amended_day=day)
        self.terms[a].append((self.moment(day), about["ranges"], about["severity"]))

    def withdraw(self, a, day):
        self.advisories[a]["withdrawn_day"] = day
        self.terms[a].append((self.moment(day), (), self.advisories[a]["severity"]))

    def flag(self, a, day, since=None):
        self.advisories[a]["exploited_day"] = day if since is None else since
        self.flags[a] = self.moment(day)[1], self.advisories[a]["exploited_day"]

    def scan(self, deployment_id, running, day):
        """`day` may be up to 14 lower than the highest."""
        scans = self.scans[deployment_id]
        scans.append((self.moment(day), dict(running)))
        (last, _), runs = max(scans, key=lambda scan: scan[0])
        self.deployments[deployment_id].update(running=runs, last_scan_day=last)

    def change(self, deployment_id, day, **new):
        self.changes[deployment_id].append((self.moment(day), new))
        self.deployments[deployment_id].update(new)

    def accept(self, d, a, until, day):
        self.acceptances.setdefault((d, a), []).append((self.moment(day)[1], day, until))

    # what the service should answer

    def told(self, rows, day, cut):
        """The rows, each starting with its moment, up to the end of `day` and before the cut,
        in the order of their moments."""
        return sorted((row for row in rows if row[0][0] <= day and row[0][1] < cut),
                      key=lambda row: row[0])

    def opened(self, day, cut):
        """The exposures that hold at the end of `day`: {(deployment_id, advisory_id): the day
        of the first moment since which rule 2 has held without a break}."""
        found, terms = {}, {}
        for a, about in self.advisories.items():
            then = self.told(self.terms[a], day, cut)
            if then and then[-1][1]:
                terms.setdefault(about["package"], []).append((a, then))
        for d, scans in self.scans.items():
            scans = self.told(scans, day, cut)
            if not scans:
                continue
            scans = scans[:1] + [s for before, s in zip(scans, scans[1:]) if s[1] != before[1]]
            for p in scans[-1][1]:
                for a, then in terms.get(p, ()):
                    since = self.since(p, scans, then)
                    if since is not None:
                        found[d, a] = since
        return found

    @staticmethod
    def since(p, scans, terms):
        """The day since which the scans and the advisory's terms, both in order, have met
        without a break, or None. Walks back from the last moment to one that does not."""
        runs, has, first = len(scans) - 1, len(terms) - 1, None
        while runs >= 0 and has >= 0:
            version, ranges = scans[runs][1].get(p), terms[has][1]
            if version is None or not ranges or not versions.inside(p[0], version, ranges):
                break
            first = max(scans[runs][0], terms[has][0])
            if scans[runs][0] > terms[has][0]:
                runs -= 1
            else:
                has -= 1
        return None if first is None else first[0]

    def via(self, running):
        """package -> the names of the top-level packages that reach it, in order."""
        follows = {p: [q for q, _ in self.wants(p, v) if q in running]
                   for p, v in running.items()}
        required = set(itertools.chain.from_iterable(follows.values()))
        found = {p: [] for p in running}
        for top in sorted(p for p in running if p not in required):
            reached, edge = {top}, [top]
            while edge:
                edge = [q for p in edge for q in follows[p] if q not in reached]
                reached.update(edge)
            for p in reached:
                found[p].append(top[1])
        return found

    def accepted_until(self, d, a, day, cut=None):
        """The highest `until` among the acceptances that cover `day`, or None."""
        return max((until for number, first, until in self.acceptances.get((d, a), ())
                    if first <= day <= until and (cut is None or number < cut)), default=None)

    def exposures(self, as_of=None, known=None):
        """The open exposures, now or as they stood at the end of the day `as_of`, as of what
        was known at the end of the day `known`."""
        day, cut = self.day if as_of is None else as_of, self.cut(known)
        rows, vias, runs = [], {}, {}
        for (d, a), opened in sorted(self.opened(day, cut).items()):
            p = self.advisories[a]["package"]
            if d not in vias:
                runs[d] = self.told(self.scans[d], day, cut)[-1][1]
                vias[d] = self.via(runs[d])
            severity = self.told(self.terms[a], day, cut)[-1][2]
            fix_by = opened + next(n for low, n in FIX_DAYS if severity >= low)
            number, flagged = self.flags.get(a, (cut, None))
            until = self.accepted_until(d, a, day, cut)
            rows.append({"deployment_id": d, "advisory_id": a, "ecosystem": p[0],
                         "package": p[1], "version": runs[d][p], "via": vias[d][p],
                         "opened_day": opened, "fix_by": fix_by,
                         "exploited": number < cut and flagged <= day,
                         "overdue": day > fix_by and until is None, "accepted_until": until})
        return rows

    def summary(self, as_of=None, known=None):
        day, cut = self.day if as_of is None else as_of, self.cut(known)
        rows = self.exposures(as_of, known)
        risk = sum(self.settings(r["deployment_id"], day, cut)["criticality"]
                   * self.told(self.terms[r["advisory_id"]], day, cut)[-1][2]
                   * (10 if r["exploited"] else 1) * (5 if r["overdue"] else 1)
                   for r in rows if r["accepted_until"] is None)
        return {"day": day, "open_exposures": len(rows), "risk": risk,
                "overdue": sum(r["overdue"] for r in rows),
                "exploited_open": sum(r["exploited"] for r in rows)}

    def settings(self, d, day, cut):
        """The team, criticality and windows at the end of `day`."""
        about = dict(self.first[d])
        for _, new in self.told(self.changes[d], day, cut):
            about.update(new)
        return about

    def record(self, d, as_of=None):
        day = self.day if as_of is None else as_of
        about = self.settings(d, day, self.accepted)
        scans = self.told(self.scans[d], day, self.accepted)
        (last, _), running = scans[-1] if scans else ((None, None), {})
        return {"deployment_id": d, "team_id": about["team_id"], "windows": about["windows"],
                "criticality": about["criticality"], "last_scan_day": last,
                "packages": recorded(running)}

    def advisory(self, a):
        """The advisory's record."""
        return {**self.advisories[a], "package": self.advisories[a]["package"][1]}

    # rules 3 and 4, with the slots of stage 2 and the requirements of stage 3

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

    def broken(self, d, moves):
        """The requirements of or on a package in `moves` ({package: version}) that do not hold
        on the deployment once the moves are carried out: [(requiring, required, range)]."""
        running = {**self.deployments[d]["running"], **moves}
        return [(p, q, wanted) for p, v in running.items() for q, wanted in self.wants(p, v)
                if (p in moves or q in moves)
                and not (q in running and versions.inside(q[0], running[q], [wanted]))]

    def stamp(self, d, before):
        """Everything the search for sets on a deployment depends on, but slots."""
        running = self.deployments[d]["running"]
        return (frozenset(running.items()), frozenset(before.items()),
                tuple(len(self.releases[p]) for p in running), len(self.yanked))

    def viable(self, d, before):
        """{package: the newer versions it could move to in any set that joins `before`}. One
        is left out when some requirement of it, or of another package on it, would be broken
        whatever the packages at the other end do."""
        running = self.deployments[d]["running"]
        key = self.stamp(d, before)
        if key in self._viable:
            return self._viable[key]
        newer = {p: self.targets(d, p) for p in running if p not in before}
        shrinking = True
        while shrinking:
            shrinking = False
            may = {p: [before[p]] if p in before else [v, *newer[p]] for p, v in running.items()}
            on = {}             # package -> {package that may require it: [its ranges, or None]}
            for q, values in may.items():
                asked = [dict(self.wants(q, v)) for v in values]
                for p in set().union(*asked):
                    on.setdefault(p, {})[q] = [wanted.get(p) for wanted in asked]
            for p, values in newer.items():
                left = [v for v in values if all(
                    r in running and any(versions.inside(r[0], w, [wanted]) for w in may[r])
                    for r, wanted in self.wants(p, v)) and all(
                        any(wanted is None or versions.inside(p[0], v, [wanted])
                            for wanted in ranges) for ranges in on.get(p, {}).values())]
                shrinking |= len(left) < len(values)
                newer[p] = left
        self._viable[key] = newer
        return newer

    def alike(self, d, before):
        """`viable`, with the versions of a package grouped where no requirement can tell them
        apart: {package: [[version, ...], ...]}."""
        key = self.stamp(d, before)
        if key not in self._alike:
            newer = self.viable(d, before)
            running = {**self.deployments[d]["running"], **before}
            on = {p: [] for p in running}
            for q, v in running.items():
                for w in (v, *newer.get(q, ())):
                    for p, wanted in self.wants(q, w):
                        if p in on and wanted not in on[p]:
                            on[p].append(wanted)
            self._alike[key] = found = {}
            for p, values in newer.items():
                groups = {}
                for v in values:
                    same = (str(self.wants(p, v)),
                            *(versions.inside(p[0], v, [wanted]) for wanted in on[p]))
                    groups.setdefault(same, []).append(v)
                found[p] = list(groups.values())
        return self._alike[key]

    def sets(self, d, a, upgrades, slots):
        """The smallest sets of upgrades of the deployment that rule 3 lets join `upgrades`
        and that close the exposure, as [{package: version}]; [] when there is none.

        A set is grown one upgrade at a time, always to mend a requirement it leaves broken:
        in a smallest set every other upgrade is there for that. Either the required package
        moves into the range, or the one that requires it moves to any newer version. Versions
        that no requirement tells apart are tried as one and told apart at the end."""
        before = {p: v for e, p, v in upgrades if e == d}
        target = self.advisories[a]["package"]
        if target in before:
            return []
        running, closing = self.deployments[d]["running"], set(self.closers(d, a))
        groups = self.alike(d, before)
        used = {(p, v) for _, p, v in upgrades if p[0] != "plain"}
        room = slots - self.slots(upgrades)
        members = {(p, group[0]): group for p, some in groups.items() if p != target
                   for group in some}
        for group in groups[target]:
            closers = [v for v in group if v in closing]
            if closers:
                members[target, closers[0]] = closers

        def cost(moves):
            return sum(not any((p, v) in used for v in members[p, first])
                       for p, first in moves.items())

        def fits(q, v, settled):
            """Whether `v` goes with the versions already settled: no later upgrade can mend
            a requirement between two of them."""
            return all(r not in settled or versions.inside(r[0], settled[r], [wanted])
                       for r, wanted in self.wants(q, v)) and all(
                versions.inside(q[0], v, [wanted]) for r, w in settled.items()
                for needed, wanted in self.wants(r, w) if needed == q)

        def ways(settled, holder, needed, wanted):
            """The upgrades that mend one broken requirement."""
            return [(q, v) for q, v in members if q in (holder, needed) and q not in settled
                    and (q == holder or versions.inside(q[0], v, [wanted]))
                    and fits(q, v, settled)]

        level, seen = [{p: v} for p, v in members if p == target and fits(p, v, before)], set()
        while level:
            found, larger = [], []
            for moves in level:
                key = frozenset(moves.items())
                if key in seen or cost(moves) > room:
                    continue
                seen.add(key)
                problems = self.broken(d, {**before, **moves})
                if problems:
                    fewest = min((ways({**before, **moves}, *problem) for problem in problems),
                                 key=len)
                    larger += [{**moves, q: v} for q, v in fewest]
                else:
                    found.append(moves)
            if found:
                every = [dict(zip(moves, choice)) for moves in found for choice in
                         itertools.product(*(members[move] for move in moves.items()))]
                return [moves for moves in every if self.slots(
                    [*upgrades, *((d, q, v) for q, v in moves.items())]) <= slots]
            level = larger
        return []

    def every_set(self, d, a, upgrades, slots):
        """What `sets` gives, found by trying every combination: to check `sets` itself."""
        before = {p: v for e, p, v in upgrades if e == d}
        free = [p for p in self.deployments[d]["running"] if p not in before]
        closing = self.closers(d, a)
        p = self.advisories[a]["package"]
        found = []
        for choice in itertools.product(*([None, *self.targets(d, q)] for q in free)):
            moves = {q: v for q, v in zip(free, choice) if v is not None}
            if moves.get(p) in closing and not self.broken(d, {**before, **moves}) and \
                    self.slots([*upgrades, *((d, q, v) for q, v in moves.items())]) <= slots:
                found.append(moves)
        fewest = min(map(len, found), default=0)
        return [moves for moves in found if len(moves) == fewest]

    def check_plan(self, plan, day, slots, sets=True):
        """Assert that the plan keeps rules 3 and 4, or rule 3 alone without `sets`."""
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
        for d in sorted({d for d, _, _ in upgrades}):
            problems = self.broken(d, {p: v for e, p, v in upgrades if e == d})
            assert not problems, f"day {day}: {d} is left with requirements broken: {problems}"
        if sets and used < slots:
            for d, a in sorted(self.open):
                if self.accepted_until(d, a, day) is not None:
                    continue
                if (d, self.advisories[a]["package"]) not in taken and self.workable(d, day):
                    missed = self.sets(d, a, upgrades, slots)
                    assert not missed, (f"day {day}: {used} of {slots} slots used; {missed[0]} "
                                        f"on {d} could still close {a}")


class Play:
    """Random days sent to a service and to the model. A day is `events()`, then `plan()`."""

    def __init__(self, svc, seed, count=12, pool=None, slots=(0, 1, 2, 3, 5, 1000), judge=None,
                 rules=True, late=True):
        """`rules`: hold every plan to rules 3 and 4; a check of something else need not.
        `late`: send late scans and flags with `since`, which change earlier days."""
        self.svc, self.rng, self.slots, self.judge = svc, random.Random(seed), slots, judge
        self.rules, self.late = rules, late
        self.floor = 0          # the lowest day a scan may have, whatever the highest one
        # a name in every ecosystem, and five more in two of them
        self.pool = pool or [(e, "liba") for e in versions.ECOSYSTEMS] + [
            (e, f"lib{c}") for e in random.Random(seed).sample(versions.ECOSYSTEMS, 2)
            for c in "bcdef"]
        rng = self.rng
        self.body = fleet([deployment(f"d{n}", rng.choice(["t1", "t2"]), rng.randint(1, 5),
                                      rng.sample(range(7), rng.choice([1, 2, 2, 3, 7])))
                           for n in range(count)])
        ok(svc.reset(self.body), 204)
        self.model = Model(self.body)
        self.day, self.serial = 0, 0
        self.stage = 4          # of the service played: 1 has no yanks, freezes or ecosystems,
        #                         2 no requirements, 3 no amendments, late scans or acceptances

    def release(self, p):
        version = versions.generate(self.rng, p[0])
        fresh = self.model.released(p, version) is None
        wanted = self.some_requirements(p) if self.stage > 2 else None
        ok(self.svc.release(p, version, self.day, requires=wanted), 201 if fresh else 409)
        if fresh:
            self.model.release(p, version, self.day, wanted or ())

    def some_requirements(self, p):
        """Up to three packages of the ecosystem, one of them perhaps never released, in
        ranges that mostly end at versions there are. None, or an empty list, for nothing."""
        rng = self.rng
        if rng.random() < 0.4:
            return rng.choice([None, []])
        names = [q for q in self.pool if q[0] == p[0] and q != p] + [(p[0], "ghost")] * (
            rng.random() < 0.05)
        wanted = []
        for q in rng.sample(names, min(len(names), rng.choice([1, 1, 2, 3]))):
            there = versions.ordered(p[0], self.model.releases.get(q, []))
            ends = versions.ordered(p[0], [rng.choice(
                there[-2:] + [rng.choice(there or [versions.generate(rng, p[0])]),
                              versions.generate(rng, p[0])]) for _ in "ab"])
            low, high = rng.choice([(None, ends[1]), (ends[0], None), (ends[0], None),
                                    tuple(ends), (None, None)])
            if None in (low, high) or not versions.same(p[0], low, high):
                wanted.append((q[1], low, high))
        return wanted

    def run_something(self, p):
        """A released version of the package, sometimes written another way."""
        version = self.rng.choice(self.model.releases[p])
        return versions.respell(self.rng, p[0], version) if self.rng.random() < 0.3 else version

    def scan(self, d, running, day=None):
        day = self.day if day is None else day
        answer = ok(self.svc.scan(d, running, day))
        self.model.scan(d, running, day)
        if self.stage > 3:
            like(answer["deployment"], self.model.record(d))

    def scan_something(self, d, day=None, least=0):
        few = self.rng.randint(least, min(11, len(self.pool)))
        self.scan(d, {p: self.run_something(p) for p in self.rng.sample(self.pool, few)}, day)

    def some_ranges(self, p):
        rng, model = self.rng, self.model
        pairs = []
        while len(pairs) < rng.choice([1, 1, 2, 3]):
            ends = [rng.choice(model.releases[p] + [versions.generate(rng, p[0])])
                    for _ in range(2)]
            low, high = versions.ordered(p[0], ends)
            if not versions.same(p[0], low, high):
                pairs.append((rng.choice([low, low, None]), rng.choice([high, high, high, None])))
        return pairs

    def some_severity(self):
        return self.rng.choice([0, 20, 39, 40, 69, 70, 89, 90, 100])

    def advise(self):
        rng, model = self.rng, self.model
        self.serial += 1
        p = rng.choice(self.pool)
        pairs = self.some_ranges(p)
        sent = advisory(f"A{self.serial}", p, pairs, self.some_severity(),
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
                self.scan_something(d, least=0 if day else 4)
        for _ in range(rng.choice([0, 1, 1, 2, 3])):
            self.advise()
        standing = [a for a, about in model.advisories.items() if about["withdrawn_day"] is None]
        quiet = [a for a in standing if model.advisories[a]["exploited_day"] is None]
        if quiet and rng.random() < 0.3:
            a, since = rng.choice(quiet), {}
            if self.stage > 3 and self.late and rng.random() < 0.6:
                since = {"since": rng.randint(max(model.advisories[a]["published_day"], day - 9),
                                              day)}
            ok(self.svc.flag(a, day, **since))
            model.flag(a, day, **since)
        if self.stage > 3:
            self.revise(standing)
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

    def revise(self, standing):
        """What stage 4 adds: amendments, withdrawals, late scans and acceptances."""
        rng, model, day = self.rng, self.model, self.day
        for _ in range(rng.choice([0, 0, 1, 2]) if standing else 0):
            a, new = rng.choice(standing), {}
            if rng.random() < 0.6:
                new["ranges"] = ranges_of(self.some_ranges(model.advisories[a]["package"]))
            if not new or rng.random() < 0.4:
                new["severity"] = self.some_severity()
            ok(self.svc.amend(a, day, **new))
            model.amend(a, day, **new)
        if standing and rng.random() < 0.12:
            a = rng.choice(standing)
            ok(self.svc.withdraw(a, day))
            model.withdraw(a, day)
        for d in model.deployments if self.late else ():
            if rng.random() < 0.08:
                self.scan_something(d, max(self.floor, day - rng.randint(0, 14)))
        here = sorted(model.open)
        for d, a in rng.sample(here, min(len(here), rng.choice([0, 1, 2]))):
            self.accept(d, a, day + rng.choice([0, 1, 2, 5, 15]))

    def accept(self, d, a, until):
        token = self.rng.choice([OPS, team_token(self.model.deployments[d]["team_id"])])
        like(ok(self.svc.accept(d, a, until, self.day, token), 201), {"acceptance": {
            "deployment_id": d, "advisory_id": a, "from": self.day, "until": until}})
        self.model.accept(d, a, until, self.day)

    def compare(self):
        like(self.svc.exposures(), self.shown())
        like(self.svc.summary(), self.model.summary())

    def shown(self, *when):
        """The model's exposures with the members that the stage played has."""
        rows = self.model.exposures(*when)
        return rows if self.stage > 3 else [
            {k: v for k, v in row.items() if k != "accepted_until"} for row in rows]

    def compare_past(self, days=None, tokens=(OPS,), known=None):
        """Every earlier day, or `days`, as the service shows it and as it was; with `known`,
        as it was known then."""
        model, more = self.model, {} if known is None else {"known": known}
        for day in range(model.day + 1) if days is None else days:
            for token in tokens:
                like(self.svc.exposures(token, as_of=day, **more),
                     [e for e in self.shown(day, known) if token == OPS or token == team_token(
                         model.deployments[e["deployment_id"]]["team_id"])])
            like(self.svc.summary(as_of=day, **more), model.summary(day, known))
            for d in model.deployments if known is None else ():
                like(self.svc.deployment(d, as_of=day), model.record(d, day))

    def compare_records(self):
        for d in self.model.deployments:
            like(self.svc.deployment(d), self.model.record(d))
        for a in self.model.advisories:
            want = self.model.advisory(a)
            like(self.svc.advisory(a), want if self.stage > 3 else {
                k: v for k, v in want.items() if k not in ("amended_day", "withdrawn_day")})

    def plan(self):
        """Ask for the day's plan, check it and carry most of it out; then the day is over."""
        rng, model, day = self.rng, self.model, self.day
        n = rng.choice(self.slots)
        plan = ok(self.svc.plan(day, n), 201)["plan"]
        if self.stage == 1:
            plan["upgrades"] = [{"ecosystem": "plain", **up} for up in plan["upgrades"]]
        model.moment(day)
        if self.rules:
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


class Both:
    """Chosen requests sent to a service and to the model. Every plan is checked."""

    def __init__(self, svc, deployments):
        self.svc, body = svc, fleet(deployments)
        ok(svc.reset(body), 204)
        self.model = Model(body)

    def release(self, p, version, *requires, day=None):
        day = self.model.day if day is None else day
        ok(self.svc.release(p, version, day, requires=requires), 201)
        self.model.release(p, version, day, requires)

    def advise(self, advisory_id, p, pairs, severity=50, day=None):
        sent = advisory(advisory_id, p, pairs, severity, 100,
                        self.model.day if day is None else day)
        ok(self.svc.post("/advisories", FEED, sent), 201)
        self.model.publish(sent)

    def scan(self, d, running, day=None):
        day = self.model.day if day is None else day
        ok(self.svc.scan(d, running, day))
        self.model.scan(d, running, day)

    def yank(self, p, version, day=None):
        day = self.model.day if day is None else day
        ok(self.svc.yank(p, version, day))
        self.model.yank(p, version, day)

    def freeze(self, d, first, last, day=None):
        day = self.model.day if day is None else day
        ok(self.svc.freeze(d, first, last, day), 201)
        self.model.freeze(d, first, last, day)

    def change(self, d, day=None, **new):
        day = self.model.day if day is None else day
        ok(self.svc.change(d, day, **new))
        self.model.change(d, day, **new)

    def flag(self, advisory_id, day=None, **since):
        day = self.model.day if day is None else day
        ok(self.svc.flag(advisory_id, day, **since))
        self.model.flag(advisory_id, day, **since)

    def amend(self, advisory_id, day=None, pairs=None, **new):
        day = self.model.day if day is None else day
        if pairs is not None:
            new["ranges"] = ranges_of(pairs)
        ok(self.svc.amend(advisory_id, day, **new))
        self.model.amend(advisory_id, day, **new)

    def withdraw(self, advisory_id, day=None):
        day = self.model.day if day is None else day
        ok(self.svc.withdraw(advisory_id, day))
        self.model.withdraw(advisory_id, day)

    def accept(self, d, advisory_id, until, day=None):
        day = self.model.day if day is None else day
        ok(self.svc.accept(d, advisory_id, until, day), 201)
        self.model.accept(d, advisory_id, until, day)

    def plan(self, slots, day=None):
        """The next day's plan unless `day` is given, as {(deployment, name): version}."""
        day = self.model.day + 1 if day is None else day
        body = ok(self.svc.plan(day, slots), 201)["plan"]
        self.model.moment(day)
        self.model.check_plan(body, day, slots)
        self.last = body
        return {(u["deployment_id"], u["package"]): u["version"] for u in body["upgrades"]}

    def compare(self, past=False):
        """What the service shows now, and with `past` on every day as known on every later
        one."""
        like(self.svc.exposures(), self.model.exposures())
        like(self.svc.summary(), self.model.summary())
        for day in range(self.model.day + 1) if past else ():
            for d in self.model.deployments:
                like(self.svc.deployment(d, as_of=day), self.model.record(d, day))
            for known in (None, *range(day, self.model.day + 1)):
                when = {"as_of": day} if known is None else {"as_of": day, "known": known}
                like(self.svc.exposures(**when), self.model.exposures(day, known))
                like(self.svc.summary(**when), self.model.summary(day, known))
