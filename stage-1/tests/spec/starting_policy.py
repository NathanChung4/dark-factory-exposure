"""The starting policy of §14, written from its text alone."""
from model import FIX_DAYS, inside, number


def plan(day, slots, deployments, releases, advisories, exposures):
    """The upgrades the policy makes, in the order it adds them.

    `deployments`: id -> {"windows", "criticality", "running": {package: version}};
    `releases`: package -> versions; `advisories`: id -> {"package", "ranges", "severity",
    "exploited_day"}; `exposures`: (deployment_id, advisory_id) -> opened day."""
    listed = []
    for (d, a), opened in exposures.items():
        where, about = deployments[d], advisories[a]
        runs = where["running"][about["package"]]
        closers = [v for v in releases.get(about["package"], ())
                   if number(v) > number(runs) and not inside(v, about["ranges"])]
        if day % 7 not in where["windows"] or not closers:
            continue
        fix_by = opened + next(n for low, n in FIX_DAYS if about["severity"] >= low)
        weight = where["criticality"] * about["severity"]
        if about["exploited_day"] is not None and about["exploited_day"] <= day:
            weight *= 10
        if day > fix_by:
            weight *= 5
        listed.append((-weight, d, a, about["package"], min(closers, key=number)))
    upgrades = {}
    for _, d, _, package, version in sorted(listed):
        if len(upgrades) == slots:
            break
        upgrades.setdefault((d, package), version)
    return [(d, p, v) for (d, p), v in upgrades.items()]


def named(plan_body):
    """A plan's upgrades as (deployment, package, version)."""
    return [(u["deployment_id"], u["package"], u["version"]) for u in plan_body["upgrades"]]
