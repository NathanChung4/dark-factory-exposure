"""The starting policy of §14 as stage 2 extends it, written from its text alone."""
import functools

import versions
from model import FIX_DAYS


def plan(day, slots, deployments, releases, yanked, advisories, exposures):
    """The upgrades the policy makes, in the order it adds them: (deployment, package, version).

    `deployments`: id -> {"windows", "freezes", "criticality", "running": {package: version}};
    `releases`: package -> versions; `yanked`: {(package, version as released)};
    `advisories`: id -> {"package", "ranges", "severity", "exploited_day"}; `exposures`:
    (deployment_id, advisory_id) -> opened day. A package is (ecosystem, name)."""
    @functools.cache
    def closers(p, runs, a):
        """The versions that would close the exposure, oldest first."""
        return versions.ordered(p[0], [
            v for v in releases.get(p, ()) if (p, v) not in yanked
            and versions.older(p[0], runs, v)
            and not versions.inside(p[0], v, advisories[a]["ranges"])])

    listed = []
    for (d, a), opened in exposures.items():
        where, about = deployments[d], advisories[a]
        p = about["package"]
        if day % 7 not in where["windows"] or \
                any(first <= day <= last for first, last in where["freezes"]) or \
                not closers(p, where["running"][p], a):
            continue
        fix_by = opened + next(n for low, n in FIX_DAYS if about["severity"] >= low)
        weight = where["criticality"] * about["severity"]
        if about["exploited_day"] is not None and about["exploited_day"] <= day:
            weight *= 10
        if day > fix_by:
            weight *= 5
        listed.append((-weight, d, a, p))
    upgrades, taken = {}, set()
    for _, d, a, p in sorted(listed):
        if (d, p) in upgrades:
            continue
        for v in closers(p, deployments[d]["running"][p], a):
            slot = (p, v, d if p[0] == "plain" else None)
            if slot in taken or len(taken) < slots:
                taken.add(slot)
                upgrades[d, p] = v
                break
    return [(d, p, v) for (d, p), v in upgrades.items()]


def upgrades_of(plan_body):
    """A plan's upgrades as `plan` writes them."""
    return [(u["deployment_id"], (u["ecosystem"], u["package"]), u["version"])
            for u in plan_body["upgrades"]]
