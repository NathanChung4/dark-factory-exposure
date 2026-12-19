"""The starting policy of §14 as stages 2 to 4 change it, written from their text alone."""
import itertools

from model import FIX_DAYS

SETS = []       # the sets the last plan needed, for the checks to see that there were any


def ranked(model, day):
    """The list the policy walks: [(deployment, advisory, package)], heaviest first."""
    listed = []
    for (d, a), opened in model.open.items():
        where, about = model.deployments[d], model.advisories[a]
        if model.accepted_until(d, a, day) is not None:
            continue
        if not model.workable(d, day) or not model.closers(d, a):
            continue
        fix_by = opened + next(n for low, n in FIX_DAYS if about["severity"] >= low)
        weight = where["criticality"] * about["severity"]
        if about["exploited_day"] is not None and about["exploited_day"] <= day:
            weight *= 10
        if day > fix_by:
            weight *= 5
        listed.append((-weight, d, a, about["package"]))
    return [row[1:] for row in sorted(listed)]


def plan(model, day, slots, actual=None, larger=False):
    """The policy's upgrades, in the order it adds them: [(deployment, package, version)].

    Where it adds "such a set with the fewest upgrades" and several are equally small, the text
    does not choose (D31). With `actual`, the upgrades of a plan, every smallest set inside that
    plan is tried, and the result is the plan's upgrades when the policy could have made them.
    With `larger`, where no smallest set leads there, any set inside the plan is tried too (D34):
    everything else the policy does must still be as the text has it."""
    SETS.clear()
    listed = ranked(model, day)
    closers = {(d, a): model.closers(d, a) for d, a, _ in listed}

    def walk(upgrades):
        """Walk the list until a walk adds nothing."""
        upgrades = list(upgrades)
        mine, used = {}, set()
        for d, p, v in upgrades:
            mine.setdefault(d, {})[p] = v
            used.add(slot(d, p, v))
        added = True
        while added:
            added = False
            for d, a, p in listed:
                before = mine.get(d, {})
                if p in before:
                    continue
                for v in closers[d, a]:
                    if (slot(d, p, v) in used or len(used) < slots) and \
                            not model.broken(d, {**before, p: v}):
                        mine.setdefault(d, {})[p] = v
                        used.add(slot(d, p, v))
                        upgrades.append((d, p, v))
                        added = True
                        break
        return upgrades, mine

    def slot(d, p, v):
        return p, v, d if p[0] == "plain" else None

    def larger_sets(d, a, p, upgrades, before):
        """The sets inside `actual`, of any size, that close the exposure and keep rule 3."""
        rest = [u for u in actual if u[0] == d and u[1] not in before]
        for size in range(1, len(rest) + 1):
            for some in itertools.combinations(rest, size):
                moves = {q: v for _, q, v in some}
                if moves.get(p) in closers[d, a] and not model.broken(d, {**before, **moves}) \
                        and model.slots([*upgrades, *some]) <= slots:
                    yield list(some)

    def finish(upgrades):
        upgrades, mine = walk(upgrades)
        if actual is not None and not set(upgrades) <= set(actual):
            return upgrades
        for d, a, p in listed:
            if p in mine.get(d, {}):
                continue
            choices = model.sets(d, a, upgrades, slots)
            if not choices:
                continue
            choices = [[(d, q, v) for q, v in sorted(moves.items())] for moves in choices]
            choices.sort()
            SETS.append(choices[0])
            if actual is None:
                return finish(upgrades + choices[0])
            result = upgrades + choices[0]
            for choice in choices:
                if set(choice) <= set(actual):
                    result = finish(upgrades + choice)
                    if set(result) == set(actual):
                        return result
            if larger:
                for choice in larger_sets(d, a, p, upgrades, mine.get(d, {})):
                    result = finish(upgrades + choice)
                    if set(result) == set(actual):
                        return result
            return result
        return upgrades

    return finish([])


def upgrades_of(plan_body):
    """A plan's upgrades as `plan` writes them."""
    return [(u["deployment_id"], (u["ecosystem"], u["package"]), u["version"])
            for u in plan_body["upgrades"]]


def check(model, plan_body, larger=False):
    """Assert that the plan is one the policy makes, or with `larger` one it would make if it
    could add sets that are not the smallest. Returns its upgrades."""
    actual = upgrades_of(plan_body)
    want = plan(model, plan_body["day"], plan_body["slots"], actual, larger)
    assert len(set(actual)) == len(actual)
    assert set(actual) == set(want), (
        f"day {plan_body['day']}, {plan_body['slots']} slots: the policy has "
        f"{sorted(set(want) - set(actual))} and not {sorted(set(actual) - set(want))}")
    return actual
