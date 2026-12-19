"""§2 and Plans: plans in time, and with the rules kept, when releases require each other closely.
What is asked of the hardest fleets is D33, and of the starting policy D34.

300 deployments run 30 packages each, 100 packages have 30 releases each, there are 600
advisories, and every release requires others of its block of 30, up to the ten allowed. One
upgrade then moves many packages, or cannot be made at all."""
import random

import pytest

import starting_policy
from model import Model
from support import (FEED, LIMIT, OPS, REPORT, SCANNER, Service, advisory, deployment, ok,
                     team_token, together)
from versions import CRANE, PLAIN

DEPLOYMENTS = [f"d{n}" for n in range(300)]
BLOCK = 30
HARD = {"same": 60, "different": 40}    # releases per package up to which no set is missed (D33)
AIM = 0.6       # seconds for a plan at full volume (D33)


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
    """Each plan keeps rule 3 and the slots and is in time, and nothing else waits for it."""
    url = request.getfixturevalue("starting") if policy == "starting" else None
    svc, model = fleet(url, shape, ecosystem)
    slowest, sizes = 0, []
    for day, slots in enumerate((1000, 300, 60, 5)):
        plan, took = svc.timed_plan(day, slots)
        slowest = max(slowest, took)
        model.day = day
        model.check_plan(plan, day, slots, sets=False)
        sizes.append(len(plan["upgrades"]))
    REPORT.append(f"tangled, {policy}, {shape}, {ecosystem}: slowest plan {slowest:.3f} s; "
                  f"upgrades {sizes}")
    if policy == "starting":
        svc.close()
        if slowest > LIMIT:
            pytest.xfail(f"D34: the starting policy took {slowest:.2f} s")
        return
    # `send` holds the others to 1 s while a plan is made.
    others = [svc.summary, lambda: ok(svc.get("/exposures", OPS, limit=500)),
              lambda: ok(svc.get("/deployments/d1", OPS))]
    together([lambda: svc.timed_plan(4, 1000)] + others * 8, width=9)
    svc.close()
    assert slowest <= AIM, f"a plan took {slowest:.2f} s, D33 allows {AIM} s"


def dense(svc, seed):
    """Four deployments of the same 8 to 12 packages of 5 to 12 releases, each release requiring
    a few of the others within a narrow range: sets of up to twelve. Returns (model, packages)."""
    rng = random.Random(seed)
    count, releases, most = rng.choice([8, 10, 12]), rng.choice([5, 8, 12]), rng.choice([2, 3, 5])
    body = {"teams": [{"team_id": "t1", "token": team_token("t1")}],
            "deployments": [deployment(f"d{n}", "t1", 1 + n) for n in range(4)],
            "feed_token": FEED, "scanner_token": SCANNER, "ops_token": OPS}
    ok(svc.reset(body), 204)
    model = Model(body)
    ecosystem = rng.choice([PLAIN, CRANE])

    def text(n):
        return f"1.{n}.0" if ecosystem == PLAIN else f"1.{n}"
    names = [(ecosystem, f"p{i}") for i in range(count)]
    for i, name in enumerate(names):
        for n in range(releases):
            wants = []
            for j in rng.sample([j for j in range(count) if j != i], rng.randint(1, most)):
                low, high = max(0, n - rng.randint(0, 3)), n + rng.randint(1, 4)
                wants.append((f"p{j}", text(low) if low else None,
                              text(high) if high < releases else None))
            ok(svc.release(name, text(n), 0, requires=wants), 201)
            model.release(name, text(n), 0, wants)
    for n in range(8):
        sent = advisory(f"A{n}", rng.choice(names), [(None, text(rng.randint(1, releases - 1)))],
                        rng.randint(1, 100), 0, 0)
        ok(svc.post("/advisories", FEED, sent), 201)
        model.publish(sent)
    for n in range(4):
        running = {name: text(rng.choice([0, 0, 1])) for name in names}
        ok(svc.scan(f"d{n}", running, 0))
        model.scan(f"d{n}", running, 0)
    return model, count


@pytest.mark.parametrize("seed", [*range(40)])
def test_dense_requirements(svc, seed):
    """Rule 4 holds also where the only sets are large and hard to find."""
    model, count = dense(svc, seed)
    for day, slots in enumerate((1000, 2 * count, count // 2)):
        plan = ok(svc.plan(day, slots), 201)["plan"]
        model.day = day
        model.check_plan(plan, day, slots)


@pytest.mark.parametrize("seed", [0, 1, 2, 3, 4, 5, 20])
def test_the_policy_takes_the_fewest_of_dense_requirements(starting, seed):
    """"adds such a set with the fewest upgrades", also where sets are large. A larger set is a
    known departure (D34), not a failure; a broken rule or any other difference is one."""
    svc = Service(starting)
    model, count = dense(svc, seed)
    departures = []
    for day, slots in enumerate((1000, count, count // 2)):
        plan, took = svc.timed_plan(day, slots)
        model.day = day
        model.check_plan(plan, day, slots)
        try:
            starting_policy.check(model, plan)
        except AssertionError as error:
            starting_policy.check(model, plan, larger=True)     # nothing else may differ
            departures.append(f"not a smallest set: {str(error)[:200]}")
        if took > LIMIT:
            departures.append(f"a plan took {took:.2f} s")
    svc.close()
    if departures:
        pytest.xfail(f"D34: {departures}")


@pytest.mark.parametrize("seed", range(100, 112))
def test_the_same_question_gets_the_same_plan(svc, seed):
    """D33: the state is put back with an import and asked again."""
    dense(svc, seed)
    document = svc.get("/_test/export").text
    plans = []
    for _ in range(8):
        plans.append(ok(svc.plan(0, 1000), 201)["plan"]["upgrades"])
        ok(svc.send("POST", "/_test/import", raw=document), 204)
    assert all(plan == plans[0] for plan in plans)


@pytest.mark.parametrize("seed", range(3))
@pytest.mark.parametrize("others, releases, most, width", [
    ("same", 30, 3, 11), ("same", 30, 5, 16), ("same", 50, 4, 19), ("same", 60, 4, 22),
    ("same", 100, 4, 32), ("different", 30, 3, 11), ("different", 30, 5, 16),
    ("different", 40, 4, 16), ("different", 50, 4, 19), ("different", 60, 4, 22),
    ("different", 100, 4, 32), ("different", 100, 8, 53)])
@pytest.mark.parametrize("runs", ["oldest", "mixed"])
def test_a_planted_set_of_thirty(svc, runs, others, releases, most, width, seed):
    """One deployment of 30 packages and one exposure. Requirements are random, but a set that
    moves all 30 and keeps rule 3 is there by construction, so with slots to spare rule 4 wants
    the exposure closed. The widths leave few other sets: the hardest ones to find. Either all
    releases of a package require the same others, or each requires different ones, which ties
    nearly every pair. Above HARD releases a missed set is a known departure (D33); a slow plan
    or a broken rule 3 never is."""
    rng = random.Random(f"{releases} {most} {width} {seed}")
    oldest = 4 if runs == "mixed" else 1        # the first release outside the advisory
    body = {"teams": [{"team_id": "t1", "token": team_token("t1")}],
            "deployments": [deployment("d1", "t1", 3)],
            "feed_token": FEED, "scanner_token": SCANNER, "ops_token": OPS}
    ok(svc.reset(body), 204)
    model = Model(body)
    names = [(PLAIN, f"p{i}") for i in range(BLOCK)]
    planted = [rng.randrange(oldest, releases) for _ in names]
    calls = []
    for i, name in enumerate(names):
        rest = [j for j in range(BLOCK) if j != i]
        always = rng.sample(rest, most)
        for n in range(releases):
            wants = []
            for j in always if others == "same" else rng.sample(rest, most):
                if n == planted[i]:             # a range that the planted set meets
                    low = rng.randint(max(0, planted[j] - width + 1), planted[j])
                else:
                    low = rng.randint(0, releases - 1)
                wants.append((f"p{j}", f"1.{low}.0", f"1.{low + width}.0"))
            model.release(name, f"1.{n}.0", 0, wants)
            calls.append(lambda name=name, n=n, wants=wants: svc.release(
                name, f"1.{n}.0", 0, requires=wants))
    for answer in together(calls, width=8):
        ok(answer, 201)
    sent = advisory("A1", names[0], [(None, f"1.{oldest}.0")], 90, 0, 0)
    ok(svc.post("/advisories", FEED, sent), 201)
    model.publish(sent)
    running = {name: f"1.{rng.randrange(oldest)}.0" for name in names}
    ok(svc.scan("d1", running, 0))
    model.scan("d1", running, 0)
    moves = {name: f"1.{n}.0" for name, n in zip(names, planted)}
    assert not model.broken("d1", moves)        # the set is a set
    plan, took = svc.timed_plan(0, 1000)
    model.check_plan(plan, 0, 1000, sets=False)
    closed = "p0" in {up["package"] for up in plan["upgrades"]}
    missed = f"{len(plan['upgrades'])} upgrades, and a set of 30 would close the exposure"
    REPORT.append(f"planted, runs {runs}, {others} others, {releases} releases, {most} requirements, "
                  f"width {width}, {seed}: {took:.3f} s, {'closed' if closed else missed}")
    assert closed or releases > HARD[others], f"{missed} ({took:.2f} s)"
    assert took <= LIMIT, f"a plan took {took:.2f} s, the limit is {LIMIT} s"
    if not closed:
        pytest.xfail(f"D33: {missed}")


@pytest.mark.parametrize("runs, seed", [("mixed", 24), ("oldest", 28), ("oldest", 39),
                                        ("oldest", 82)])
def test_the_hardest_planted_sets(svc, runs, seed):
    """Fleets on which a search that stops early was seen to miss the set. One deployment, 30
    releases: a size where D33 allows no miss."""
    test_a_planted_set_of_thirty(svc, runs, "different", 30, 3, 11, seed)
