"""§2 and Plans: plans in time, and with the rules kept, when releases require each other closely.
What is asked of the hardest fleets is D33 and D35 to D38, and of the starting policy D34.

300 deployments run 30 packages each, 100 packages have 30 releases each, there are 600
advisories, and every release requires others of its block of 30, up to the ten allowed. One
upgrade then moves many packages, or cannot be made at all."""
import itertools
import random
import time
from concurrent.futures import ThreadPoolExecutor

import pytest

import starting_policy
import versions
from model import Model
from support import (FEED, IN_FLIGHT, LIMIT, OPS, REPORT, SCANNER, Service, advisory, deployment,
                     ok, team_token, together)
from versions import CRANE, HERON, PLAIN, WREN

DEPLOYMENTS = [f"d{n}" for n in range(300)]
BLOCK = 30
AIM = 0.6       # seconds for a plan at full volume (D33)
ALONE = 0.75    # seconds for a plan of the slowest kinds of fleet, with no other request (D37)
READ = 0.5      # seconds for a read while a plan is worked out (D36 as amended in stage 4)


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


def dense(svc, seed, deployments=4):
    """Some deployments of the same 8 to 12 packages of 5 to 12 releases, each release requiring
    a few of the others within a narrow range: sets of up to twelve. Returns (model, packages)."""
    rng = random.Random(seed)
    count, releases, most = rng.choice([8, 10, 12]), rng.choice([5, 8, 12]), rng.choice([2, 3, 5])
    body = {"teams": [{"team_id": "t1", "token": team_token("t1")}],
            "deployments": [deployment(f"d{n}", "t1", 1 + n % 5) for n in range(deployments)],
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
    for n in range(deployments):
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


def missed_by(model, plan, ids, first, moves, slots=1000):
    """(deployments that surely could still take the planted set `moves`, others left open).

    The set surely joins the plan where the plan has nothing for the deployment, or only a part
    of the set. Where it has something else, that may rightly be in the way."""
    upgrades = starting_policy.upgrades_of(plan)
    moved = {d: {p: v for e, p, v in upgrades if e == d} for d in ids}
    still_open = [d for d in ids if first not in moved[d]]
    missed = sum(moved[d].items() <= moves.items() and model.slots(
        upgrades + [(d, p, v) for p, v in moves.items() if p not in moved[d]]) <= slots
        for d in still_open)
    return missed, len(still_open) - missed


def planted(svc, rng, others, releases, most, width, runs="oldest", count=1, packages=30,
            ecosystem=PLAIN):
    """`count` deployments of the same packages and one advisory on the first. Requirements are
    random, but a set that moves every package and keeps rule 3 is there by construction, for
    each deployment, so with slots to spare rule 4 wants the exposures closed. The widths leave
    few other sets: the hardest ones to find. Either all releases of a package require the same
    `others`, or each requires "different" ones, which ties nearly every pair.

    Plans once with 1,000 slots, and gives (deployments missed, seconds) once rule 3 is judged."""
    oldest = 1 if runs == "oldest" else 4       # the first release outside the advisory
    ids = [f"d{n}" for n in range(1, count + 1)]
    body = {"teams": [{"team_id": "t1", "token": team_token("t1")}],
            "deployments": [deployment(d, "t1", 3) for d in ids],
            "feed_token": FEED, "scanner_token": SCANNER, "ops_token": OPS}
    ok(svc.reset(body), 204)
    model = Model(body)

    def text(n):
        return f"1.{n}.0" if ecosystem == PLAIN else f"1.{n}"
    names = [(ecosystem, f"p{i}") for i in range(packages)]
    goal = [rng.randrange(oldest, releases) for _ in names]
    calls = []
    for i, name in enumerate(names):
        rest = [j for j in range(packages) if j != i]
        always = rng.sample(rest, most)
        for n in range(releases):
            wants = []
            for j in always if others == "same" else rng.sample(rest, most):
                if n == goal[i]:                # a range that the planted set meets
                    low = rng.randint(max(0, goal[j] - width + 1), goal[j])
                else:
                    low = rng.randint(0, releases - 1)
                wants.append((f"p{j}", text(low), text(low + width)))
            model.release(name, text(n), 0, wants)
            calls.append(lambda name=name, n=n, wants=wants: svc.release(
                name, text(n), 0, requires=wants))
    for answer in together(calls, width=8):
        ok(answer, 201)
    sent = advisory("A1", names[0], [(None, text(oldest))], 90, 0, 0)
    ok(svc.post("/advisories", FEED, sent), 201)
    model.publish(sent)
    moves = {name: text(n) for name, n in zip(names, goal)}
    for n, d in enumerate(ids):
        if n == 0 or runs != "alike":
            running = {name: text(rng.randrange(oldest)) for name in names}
        ok(svc.scan(d, running, 0))
        model.scan(d, running, 0)
        assert not model.broken(d, moves)       # the set is a set
    plan, took = svc.timed_plan(0, 1000)
    model.check_plan(plan, 0, 1000, sets=False)
    missed, unsure = missed_by(model, plan, ids, names[0], moves)
    REPORT.append(f"planted, {count} of {packages} {ecosystem} packages, runs {runs}, {others} "
                  f"others, {releases} releases, {most} requirements, width {width}: "
                  f"{took:.3f} s, {missed} missed, {unsure} open beside other upgrades")
    return missed, took


def judge(must, missed, took, count=1):
    """What D35 asks of a planted set of 30: `must` it be found, or only in time and by rule 3."""
    assert not (must and missed), f"{missed} of {count} missed ({took:.2f} s)"
    assert took <= LIMIT, f"a plan took {took:.2f} s, the limit is {LIMIT} s"
    if missed:
        pytest.xfail(f"D35: {missed} of {count} deployments could still close the exposure")


@pytest.mark.parametrize("seed", range(3))
@pytest.mark.parametrize("others, releases, most, width", [
    ("same", 30, 3, 11), ("same", 30, 5, 16), ("same", 50, 4, 19), ("same", 60, 4, 22),
    ("different", 30, 3, 11), ("different", 30, 5, 16), ("different", 40, 4, 16),
    ("different", 50, 4, 19), ("different", 60, 4, 22), ("different", 100, 4, 32),
    ("different", 100, 8, 53)])
@pytest.mark.parametrize("runs", ["oldest", "mixed"])
def test_a_planted_set_of_thirty(svc, runs, others, releases, most, width, seed):
    rng = random.Random(f"{releases} {most} {width} {seed}")
    judge(others == "same", *planted(svc, rng, others, releases, most, width, runs))


@pytest.mark.parametrize("seed", range(2))
def test_a_planted_set_with_a_hundred_releases(svc, seed):
    """Larger than D35 names even where the others are the same: only time and rule 3 count."""
    rng = random.Random(f"100 4 32 {seed}")
    judge(False, *planted(svc, rng, "same", 100, 4, 32))


@pytest.mark.parametrize("runs, seed", [("mixed", 24), ("oldest", 28), ("oldest", 39),
                                        ("oldest", 82)])
def test_the_hardest_planted_sets(svc, runs, seed):
    """Fleets on which the search was seen to stop before it found the set."""
    rng = random.Random(f"30 3 11 {seed}")
    judge(False, *planted(svc, rng, "different", 30, 3, 11, runs))


@pytest.mark.parametrize("ecosystem, count", [(PLAIN, 5), (PLAIN, 33), (CRANE, 33), (CRANE, 300)])
@pytest.mark.parametrize("others, releases, most, width", [
    ("same", 60, 4, 22), ("different", 30, 3, 11), ("different", 40, 4, 16)])
def test_a_planted_set_for_many_deployments(svc, others, releases, most, width, ecosystem, count):
    """Each deployment runs versions of its own, which all count against one plan's time."""
    rng = random.Random(f"{others} {releases} {count}")
    judge(False, *planted(svc, rng, others, releases, most, width, "mixed", count,
                          ecosystem=ecosystem), count)


@pytest.mark.parametrize("seed", range(2))
@pytest.mark.parametrize("ecosystem, count", [(PLAIN, 33), (CRANE, 300)])
@pytest.mark.parametrize("releases, most, width", [(30, 3, 11), (60, 4, 22)])
def test_a_planted_set_for_deployments_that_run_the_same(svc, releases, most, width, ecosystem,
                                                         count, seed):
    """D35: many deployments with one list between them are as one, and the set must be found."""
    rng = random.Random(f"alike {releases} {count} {seed}")
    judge(True, *planted(svc, rng, "same", releases, most, width, "alike", count,
                         ecosystem=ecosystem), count)


@pytest.mark.parametrize("seed", range(200, 206))
@pytest.mark.parametrize("count", [60, 300])
def test_dense_requirements_on_many_deployments(svc, count, seed):
    """D35: sets of up to 12 packages of up to 12 releases are never missed, however many
    deployments there are."""
    model, _ = dense(svc, seed, count)
    plan, took = svc.timed_plan(0, 1000)
    model.check_plan(plan, 0, 1000)
    assert took <= LIMIT, f"a plan took {took:.2f} s, the limit is {LIMIT} s"


# What fifty readers ask for beside a plan. Each is called with the number of the read.
LAST = 60                   # the day all deployments are scanned again; the pairs lie before it
PAIRS = [(n * 7 % 50, n * 7 % 50 + 1 + n * 11 % (LAST - 1 - n * 7 % 50)) for n in range(50)]
assert len(set(PAIRS)) == 50 and max(known for _, known in PAIRS) < LAST
FRESH = [(a, k) for k in range(LAST) for a in range(k + 1) if (a, k) not in {(0, 0), *PAIRS}]
random.Random("fresh pairs").shuffle(FRESH)


def a_summary(**when):
    return lambda readers, n: readers.summary(**when)


def a_pair(readers, n):
    """The summaries of fifty different pairs of days, over and over."""
    as_of, known = PAIRS[n % 50]
    readers.summary(as_of=as_of, known=known)


def a_fresh_pair(readers, n):
    """Pairs of days nobody asked for yet, so that no kept answer helps; each fifth read is a
    page of exposures."""
    as_of, known = FRESH[n % len(FRESH)]
    if n % 5 == 4:
        ok(readers.get("/exposures", OPS, as_of=as_of, known=known, limit=100))
    else:
        readers.summary(as_of=as_of, known=known)


EARLY = {"now": a_summary(), "day 0": a_summary(as_of=0),
         "day 0 as known then": a_summary(as_of=0, known=0)}
LATER = {"50 different pairs": a_pair, "pairs not asked before": a_fresh_pair}


def reads(url, least, until=None, ask=EARLY["now"], count=None):
    """The slowest of fifty reads kept in flight for `least` seconds and until `until` is done."""
    readers = Service(url)                      # connections of their own, beside the plan's
    end = time.perf_counter() + least
    count = count or itertools.count()

    def reader():
        slowest = 0
        while time.perf_counter() < end or (until and not until.done()):
            n = next(count)
            began = time.perf_counter()
            ask(readers, n)                           # each also held to the 1 s of §2
            slowest = max(slowest, time.perf_counter() - began)
        return slowest
    try:
        return max(together([reader] * IN_FLIGHT))
    finally:
        readers.close()


def plan_among_reads(svc, day, slots, ask=EARLY["now"]):
    """(seconds of a plan with fifty reads in flight, the slowest read then, the slowest alone)"""
    count = itertools.count()
    alone = reads(svc.base_url, 0.5, ask=ask, count=count)
    with ThreadPoolExecutor(1) as pool:
        plan = pool.submit(lambda: time.sleep(0.1) or svc.timed_plan(day, slots))
        during = reads(svc.base_url, 0.5, plan, ask, count)
        return plan.result()[1], during, alone


def judge_times(svc, what, slowest, day, slots):
    """The two limits for a plan, and the one for reads during it, as D36 and D37 set them, with
    reads of each kind beside a plan of its own."""
    took = {}

    def measure(kinds, day):
        for n, (kind, ask) in enumerate(kinds.items()):
            loaded, during, alone = took[kind] = plan_among_reads(svc, day + n, slots, ask)
            REPORT.append(f"{what} slowest plan {slowest:.3f} s; with fifty reads in flight "
                          f"({kind}) {loaded:.3f} s, the slowest read {during:.3f} s, without a "
                          f"plan {alone:.3f} s")
    measure(EARLY, day)
    # fifty pairs need days to choose from; every team stays heard of, and nothing closes
    together([lambda d=d: ok(svc.post(f"/deployments/{d}/scans", SCANNER, {
        "day": LAST, "packages": svc.deployment(d)["packages"]})) for d in DEPLOYMENTS], width=8)
    later = svc.timed_plan(LAST, slots)[1]
    REPORT.append(f"{what} plan on day {LAST}, no reads {later:.3f} s")
    slowest = max(slowest, later)
    measure(LATER, LAST + 1)
    for kind, (loaded, during, alone) in took.items():
        assert loaded < LIMIT, (f"a plan took {loaded:.2f} s among reads of {kind}, the limit is "
                                f"{LIMIT} s")
        # fifty threads of this client add a delay of their own, which `alone` shows
        assert during <= READ + alone, f"a read of {kind} waited {during:.2f} s for a plan"
    assert slowest <= ALONE, f"a plan took {slowest:.2f} s, D37 allows {ALONE} s"


@pytest.mark.parametrize("seed", range(2))
@pytest.mark.parametrize("releases, most, width", [(60, 8, 40), (60, 10, 40), (100, 10, 60)])
def test_every_deployment_runs_its_own_versions(svc, releases, most, width, seed):
    """300 deployments of the same 30 packages, each at old versions of its own, and one exposure
    each. What runs fits with everything old. The newer releases require the same others as the
    rest of their package, at random places, so thousands of upgrades bear on each other. One set
    that closes every exposure is there by construction.

    The rules are judged first, then the time of the plan and of the reads during it."""
    rng = random.Random(f"own {releases} {most} {width} {seed}")
    body = {"teams": [{"team_id": "t1", "token": team_token("t1")}],
            "deployments": [deployment(d, "t1", 1 + n % 5) for n, d in enumerate(DEPLOYMENTS)],
            "feed_token": FEED, "scanner_token": SCANNER, "ops_token": OPS}
    ok(svc.reset(body), 204)
    model = Model(body)
    names = [(WREN, f"p{i}") for i in range(BLOCK)]
    old = releases // 3                         # the first release outside the advisory
    goal = [rng.randrange(releases // 2, releases) for _ in names]
    calls = []
    for i, name in enumerate(names):
        others = rng.sample([j for j in range(BLOCK) if j != i], most)
        for n in range(releases):
            wants = []
            for j in others:
                if n < old:
                    low, high = 0, max(old, width)
                else:
                    low = max(0, (goal[j] if n == goal[i] else rng.randrange(1, releases))
                              - rng.randrange(width))
                    high = low + width
                wants.append((f"p{j}", f"1.{low}.0" if low else None,
                              f"1.{high}.0" if high < releases else None))
            model.release(name, f"1.{n}.0", 0, wants)
            calls.append(lambda name=name, n=n, wants=wants: svc.release(
                name, f"1.{n}.0", 0, requires=wants))
    for answer in together(calls, width=8):
        ok(answer, 201)
    sent = advisory("A1", names[0], [(None, f"1.{old}.0")], 90, 0, 0)
    ok(svc.post("/advisories", FEED, sent), 201)
    model.publish(sent)
    moves = {name: f"1.{n}.0" for name, n in zip(names, goal)}
    for d in DEPLOYMENTS:
        running = {name: f"1.{rng.randrange(old)}.0" for name in names}
        ok(svc.scan(d, running, 0))
        model.scan(d, running, 0)
    assert not model.broken(DEPLOYMENTS[0], moves)      # the set is a set
    slowest, sizes, missed = 0, [], []
    for day, slots in enumerate((1000, 300)):
        plan, took = svc.timed_plan(day, slots)
        slowest = max(slowest, took)
        model.day = day
        model.check_plan(plan, day, slots, sets=False)
        sizes.append(len(plan["upgrades"]))
        missed.append(missed_by(model, plan, DEPLOYMENTS, names[0], moves, slots)[0])
    what = f"own versions, {releases} releases, {most} requirements, width {width}:"
    REPORT.append(f"{what} upgrades {sizes}, missed {missed}")
    judge_times(svc, what, slowest, 2, 1000)
    if any(missed):
        pytest.xfail(f"D35: {missed} of 300 deployments could still close the exposure")


# Kinds of fleet that took a plan up to 5.6 s. Every release requires `most` packages of its own
# choice. `old`: what runs is among the first releases, this share of them. `width`: of a range, as
# a share of the releases. `around`: a range is anywhere, holds the release's own number, or goes
# on from there without end. `runs`: a deployment runs any 30 packages, the first 30, or the first
# 30 at one number. `upto`: how far the advisories reach. `loose`: what runs fits with everything.
SLOW = {
    "a search per list": dict(
        ecosystem=HERON, packages=45, releases=66, most=5, width=.15, around="anywhere", old=.10,
        runs="first", advisories=30, spread=100, upto=1.0, slots=30),
    "a hundred releases": dict(
        ecosystem=CRANE, packages=30, releases=100, most=10, width=.15, around="own", old=.33,
        runs="first", advisories=600, spread=100, upto=.60, slots=1000),
    "ranges without end": dict(
        ecosystem=PLAIN, packages=30, releases=100, most=3, width=.05, around="onward", old=.10,
        runs="any", advisories=100, spread=100, upto=.10, slots=1000),
    "one slot": dict(
        ecosystem=WREN, packages=35, releases=80, most=8, width=.90, around="own", old=.90,
        runs="first", advisories=30, spread=30, upto=.60, slots=1),
    "gains after each purchase": dict(
        ecosystem=WREN, packages=30, releases=30, most=5, width=.50, around="anywhere", old=.60,
        runs="one number", advisories=300, spread=100, upto=.60, slots=30),
    # Once the searches had a limit, these still took 0.7 to 1.2 s: gains, over and over.
    "old ones fit all": dict(
        ecosystem=HERON, packages=35, releases=80, most=8, width=.90, around="onward", old=.33,
        runs="any", advisories=300, spread=10, upto=1.0, slots=1000, loose=True),
    "one package exposed": dict(
        ecosystem=CRANE, packages=60, releases=50, most=8, width=.90, around="onward", old=.33,
        runs="first", advisories=300, spread=1, upto=1.0, slots=1000),
    "few releases": dict(
        ecosystem=HERON, packages=35, releases=10, most=2, width=.90, around="anywhere", old=.10,
        runs="any", advisories=600, spread=30, upto=.33, slots=100),
    "few requirements": dict(
        ecosystem=HERON, packages=35, releases=80, most=3, width=.90, around="own", old=.60,
        runs="first", advisories=600, spread=30, upto=.60, slots=300),
}


def slow_fleet(svc, rng, ecosystem, packages, releases, most, width, around, old, runs, advisories,
               spread, upto, slots, loose=False, count=300):
    """Set up `count` deployments of one kind of SLOW, and give the model of them."""
    ids = DEPLOYMENTS[:count]
    body = {"teams": [{"team_id": "t1", "token": team_token("t1")}],
            "deployments": [deployment(d, "t1", rng.randint(1, 5)) for d in ids],
            "feed_token": FEED, "scanner_token": SCANNER, "ops_token": OPS}
    ok(svc.reset(body), 204)
    model = Model(body)
    old, width = max(1, int(releases * old)), max(1, int(releases * width))

    def text(n):
        return f"1.{n}" if ecosystem == CRANE else f"1.{n}.0"
    names = [(ecosystem, f"p{i}") for i in range(packages)]
    calls = []
    for i, name in enumerate(names):
        # only packages that may run together require each other: the first 30, and the rest
        near_by = [j for j in range(packages) if j != i
                   and (runs == "any" or j // BLOCK == i // BLOCK)]
        for n in range(releases):
            wants = []
            for j in rng.sample(near_by, min(most, len(near_by))):
                middle = rng.randrange(releases) if around == "anywhere" else n
                low = middle - rng.randrange(width)
                high = releases if around == "onward" else low + width
                if n < old and around == "anywhere":    # what runs fits together
                    low, high = 0, old
                if n < old and loose:
                    low, high = 0, releases
                wants.append((f"p{j}", text(low) if low > 0 else None,
                              text(max(high, 1)) if high < releases else None))
            model.release(name, text(n), 0, wants)
            calls.append(lambda name=name, n=n, wants=wants: svc.release(
                name, text(n), 0, requires=wants))
    for n in range(advisories):
        sent = advisory(f"A{n}", names[n % min(packages, spread)],
                        [(None, text(rng.randint(1, max(1, int((releases - 1) * upto)))))],
                        rng.randint(1, 100), rng.randint(0, 1000), 0)
        model.publish(sent)
        calls.append(lambda sent=sent: svc.post("/advisories", FEED, sent))
    for answer in together(calls, width=8):
        ok(answer, 201)
    scans = []
    for d in ids:
        one = rng.randrange(old)
        which = rng.sample(names, BLOCK) if runs == "any" else names[:BLOCK]
        running = {name: text(one if runs == "one number" else rng.randrange(old))
                   for name in which}
        model.scan(d, running, 0)
        scans.append(lambda d=d, running=running: svc.scan(d, running, 0))
    for answer in together(scans, width=8):
        ok(answer)
    return model


@pytest.mark.parametrize("seed", range(2))
@pytest.mark.parametrize("kind", SLOW)
def test_the_slowest_kinds_of_fleet(svc, kind, seed):
    """Each kind asks for thousands of searches or gains in one plan, also where few slots or no
    set at all come of it. The plan keeps rule 3 and its time; D35 allows it to miss sets here."""
    slots = SLOW[kind]["slots"]
    model = slow_fleet(svc, random.Random(f"{kind} {seed}"), **SLOW[kind])
    slowest, sizes = 0, []
    for day in (0, 1):
        plan, took = svc.timed_plan(day, slots)
        slowest = max(slowest, took)
        model.day = day
        model.check_plan(plan, day, slots, sets=False)
        sizes.append(len(plan["upgrades"]))
    what = f"slow kind, {kind}, {slots} slots: upgrades {sizes},"
    judge_times(svc, what, slowest, 2, slots)


def small_misses(model, plan, slots, most=4, deployments=DEPLOYMENTS):
    """What the plan left out though rule 3 and the slots allow it: {size: [(deployment, set)]},
    the sets of up to `most` upgrades that would close an exposure. One smallest set is given for
    each package of one of the `deployments` that still has an exposure."""
    upgrades = starting_policy.upgrades_of(plan)
    before, used, newer, inside = {}, model.slots(upgrades), {}, {}
    for d, p, v in upgrades:
        before.setdefault(d, {})[p] = v
    closers = {}
    for d, a in model.open:
        p = model.advisories[a]["package"]
        if d in deployments and p not in before.get(d, {}):
            closers.setdefault((d, p), set()).update(model.closers(d, a))

    def holds(q, v, wanted):
        key = q, v, *wanted.values()
        if key not in inside:
            inside[key] = v is not None and versions.inside(q[0], v, [wanted])
        return inside[key]

    def grow(d, has, on, moves, more):
        """The moves with up to `more` others that mend all they break, or None."""
        now = {**has, **moves}
        ends = [(p, q) for p, v in moves.items() for q, wanted in model.wants(p, v)
                if not holds(q, now.get(q), wanted)]
        ends += [(r, p) for p, v in moves.items() for r, wanted in on.get(p, ())
                 if r not in moves and not holds(p, v, wanted)]
        if not ends:
            joining = [(d, p, v) for p, v in moves.items()]
            fits = used + len(joining) <= slots or model.slots(upgrades + joining) <= slots
            return moves if fits else None
        could = set(ends[0]) if more > 1 else set.intersection(*map(set, ends)) if more else ()
        for q in could:                         # each set mends the first broken requirement
            if q in moves or q in before.get(d, {}) or q not in has:
                continue
            if (d, q) not in newer:
                newer[d, q] = model.targets(d, q)
            for w in newer[d, q]:
                found = grow(d, has, on, {**moves, q: w}, more - 1)
                if found:
                    return found
        return None
    missed, here = {size: [] for size in range(1, most + 1)}, None
    for (d, p), closing in sorted(closers.items()):
        if d != here:
            here, has = d, {**model.deployments[d]["running"], **before.get(d, {})}
            on = {}                             # package -> who requires it as things stand
            for r, v in has.items():
                for q, wanted in model.wants(r, v):
                    on.setdefault(q, []).append((r, wanted))
        for size in range(1, most + 1):
            found = next(filter(None, (grow(d, has, on, {p: v}, size - 1) for v in
                                       sorted(closing))), None)
            if found:
                assert not model.broken(d, {**before.get(d, {}), **found})
                missed[size].append((d, found))
                break
    return missed


FEW = SLOW["few releases"]


@pytest.mark.parametrize("seed", range(3))
@pytest.mark.parametrize("change", [
    {}, {"ecosystem": CRANE, "releases": 12, "most": 3}, {"ecosystem": WREN, "runs": "first"},
    {"releases": 12, "around": "own", "old": .33}], ids=str)
def test_the_smallest_sets_are_found_first(svc, change, seed):
    """D38: the size of the set counts, not that of the fleet. However much else there is to
    search, no set of up to four upgrades is left out that would close an exposure."""
    model = slow_fleet(svc, random.Random(f"few releases {seed}"), **{**FEW, **change})
    plan, took = svc.timed_plan(0, 1000)
    model.check_plan(plan, 0, 1000, sets=False)
    missed = small_misses(model, plan, 1000)
    counts = [len(sets) for sets in missed.values()]
    used = model.slots(starting_policy.upgrades_of(plan))
    REPORT.append(f"smallest sets, few releases {change} {seed}: {took:.3f} s, "
                  f"{len(plan['upgrades'])} upgrades, {used} slots; "
                  f"sets of 1 to 4 missed: {counts}")
    example = next(filter(None, missed.values()), None)
    assert not example, f"sets of 1 to 4 missed: {counts}, such as {example[0]}"


@pytest.mark.parametrize("seed", range(3))
def test_sets_of_five_are_sampled(svc, seed):
    """D38: sets of five to twelve may be missed where package lists are longer than that. How
    many is reported, on every tenth deployment: an exact count of larger ones takes too long."""
    model = slow_fleet(svc, random.Random(f"few releases {seed}"), **FEW)
    plan, _ = svc.timed_plan(0, 1000)
    model.check_plan(plan, 0, 1000, sets=False)
    missed = small_misses(model, plan, 1000, most=5, deployments=DEPLOYMENTS[::10])
    counts = [len(sets) for sets in missed.values()]
    REPORT.append(f"sets on 30 of 300 deployments, few releases {seed}: sets of 1 to 5 missed: "
                  f"{counts}")
    assert not any(counts[:4]), f"sets of 1 to 4 missed: {counts[:4]}"
    if missed[5]:
        pytest.xfail(f"D38: {counts[4]} sets of five missed, such as {missed[5][0]}")


@pytest.mark.parametrize("kind", ["one slot", "few requirements", "old ones fit all"])
def test_the_smallest_sets_among_many_releases(svc, kind):
    """D38: with 80 releases of each package a missed pair is reported, a missed upgrade fails."""
    model = slow_fleet(svc, random.Random(f"{kind} 0"), **SLOW[kind])
    plan, took = svc.timed_plan(0, 1000)
    model.check_plan(plan, 0, 1000, sets=False)
    missed = small_misses(model, plan, 1000, most=2)
    counts = [len(sets) for sets in missed.values()]
    REPORT.append(f"smallest sets, {kind}, 80 releases: {took:.3f} s, {len(plan['upgrades'])} "
                  f"upgrades; sets of 1 and 2 missed: {counts}")
    assert not missed[1], f"{counts[0]} single upgrades missed, such as {missed[1][0]}"
    if missed[2]:
        pytest.xfail(f"D38: {counts[1]} pairs missed, such as {missed[2][0]}")
