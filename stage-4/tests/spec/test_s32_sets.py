"""Stage 3, Plans: requirements in rule 3, sets of upgrades in rule 4.

`Both.plan` and `Play.plan` hold every plan here to both rules with the model, whose search for
sets is itself checked against trying every combination."""
import random

import pytest

import versions
from model import Both, Play
from support import deployment
from versions import CRANE, ECOSYSTEMS, HERON, PLAIN, WREN

ANY = (None, None)


def spelled(ecosystem, version):
    """`1.1.0` in the ecosystem's grammar."""
    return version if ecosystem in (PLAIN, WREN) else version.removesuffix(".0")


def example(svc, ecosystem, count=1, **about):
    """The example of the text on `count` deployments. Returns (both, v)."""
    both = Both(svc, [deployment(f"d{n}", **about) for n in range(count)])

    def v(text):
        return spelled(ecosystem, text)
    libz, api, worker = ((ecosystem, n) for n in ("libz", "api", "worker"))
    for version in ("1.0.0", "1.1.0", "2.0.0"):
        both.release(libz, v(version))
    for client in (api, worker):
        both.release(client, v("1.0.0"), ("libz", None, v("1.1.0")))
    both.release(api, v("2.0.0"), ("libz", v("1.1.0"), None))
    both.release(worker, v("2.0.0"), ("libz", v("1.1.0"), v("2.0.0")))
    both.advise("A1", libz, [(None, v("1.1.0"))])
    for n in range(count):
        both.scan(f"d{n}", {p: v("1.0.0") for p in (libz, api, worker)})
    return both, v


@pytest.mark.parametrize("ecosystem", ECOSYSTEMS)
def test_the_example_of_the_text(svc, ecosystem):
    both, v = example(svc, ecosystem)
    want = {("d0", "libz"): v("1.1.0"), ("d0", "api"): v("2.0.0"), ("d0", "worker"): v("2.0.0")}
    assert both.plan(3) == want
    for slots in (4, 1000):
        assert both.plan(slots) == want
    for slots in (0, 1, 2):
        assert ("d0", "libz") not in both.plan(slots)


@pytest.mark.parametrize("ecosystem", ECOSYSTEMS)
def test_sets_share_slots_across_deployments(svc, ecosystem):
    """Six deployments need the same three upgrades: 3 slots, or 18 in `plain`."""
    both, _ = example(svc, ecosystem, 6)
    enough = 18 if ecosystem == PLAIN else 3
    assert len(both.plan(enough + 1)) == 18
    got = both.plan(enough)
    assert ecosystem == PLAIN or len(got) >= 3
    for slots in range(enough):
        assert len(both.plan(slots)) <= (slots if ecosystem == PLAIN else 6 * slots)


def test_a_set_joins_slots_already_in_the_plan(svc):                     # D30
    """d0 needs all three upgrades and the others only one each, so with one slot to spare
    everything closes: what one takes is free for the others."""
    both, _ = example(svc, CRANE, 4)
    libz, api, worker = ((CRANE, n) for n in ("libz", "api", "worker"))
    both.scan("d1", {libz: "1.0"})
    both.scan("d2", {libz: "1.1", api: "1.0"})
    both.scan("d3", {libz: "1.0", worker: "1.0", api: "2.0"})
    both.advise("A2", api, [(None, "2.0")])
    got = both.plan(4)
    assert set(got) >= {("d0", "libz"), ("d0", "api"), ("d0", "worker"), ("d1", "libz"),
                        ("d2", "api"), ("d3", "libz"), ("d3", "worker")}


@pytest.mark.parametrize("size", [2, 4, 6])
@pytest.mark.parametrize("ecosystem", [PLAIN, HERON])
def test_long_chains(svc, ecosystem, size):
    """p0 is exposed; release 2 of each package accepts only release 2 of the one before."""
    both = Both(svc, [deployment("d1")])
    one, two = spelled(ecosystem, "1.0.0"), spelled(ecosystem, "2.0.0")
    for n in range(size):
        below = f"p{n - 1}"
        both.release((ecosystem, f"p{n}"), one, *([(below, None, two)] if n else []))
        both.release((ecosystem, f"p{n}"), two, *([(below, two, None)] if n else []))
    both.advise("A1", (ecosystem, "p0"), [(None, two)])
    both.scan("d1", {(ecosystem, f"p{n}"): one for n in range(size)})
    assert both.plan(size) == {("d1", f"p{n}"): two for n in range(size)}
    both.plan(size - 1)


def test_an_upgrade_that_breaks_a_requirement(svc):
    """api accepts libz below 2 and has no newer release: libz stays, or stops at 1.5."""
    both = Both(svc, [deployment("d1"), deployment("d2")])
    libz, api = (WREN, "libz"), (WREN, "api")
    for version in ("1.0.0", "2.0.0"):
        both.release(libz, version)
    both.release(api, "1.0.0", ("libz", None, "2.0.0"))
    both.advise("A1", libz, [(None, "1.5.0")])
    both.scan("d1", {libz: "1.0.0", api: "1.0.0"})
    both.scan("d2", {libz: "1.0.0"})
    assert both.plan(5) == {("d2", "libz"): "2.0.0"}
    both.release(libz, "1.5.0")
    assert both.plan(5)["d1", "libz"] == "1.5.0"


def test_an_upgrade_whose_own_requirement_fails(svc):
    """The fixed api needs a libz that is absent, too old or too new."""
    both = Both(svc, [deployment(d) for d in ("absent", "old", "new", "fits")])
    libz, api = (HERON, "libz"), (HERON, "api")
    for version in ("1.0", "2.0", "3.0"):
        both.release(libz, version)
    both.release(api, "1.0")
    both.release(api, "2.0", ("libz", "2.0", "3.0"))
    both.advise("A1", api, [(None, "2.0")])
    for d, more in (("absent", {}), ("old", {libz: "1.0"}), ("new", {libz: "3.0"}),
                    ("fits", {libz: "2.0.0"})):
        both.scan(d, {api: "1.0", **more})
    assert both.plan(9) == {("fits", "api"): "2.0", ("old", "api"): "2.0", ("old", "libz"): "2.0"}
    both.release(api, "2.1")                                              # needs nothing
    got = both.plan(9)
    assert got["absent", "api"] == got["new", "api"] == "2.1"


def test_requirements_already_broken(svc):                                # D25
    """One that has nothing to do with the upgrade does not block it; one on the upgraded
    package does, unless the upgrade mends it."""
    both = Both(svc, [deployment(d) for d in ("apart", "on-it", "of-it", "mends")])
    libz, api, job, libq = ((WREN, n) for n in ("libz", "api", "job", "libq"))
    for version in ("1.0.0", "2.0.0"):
        both.release(libz, version)
    both.release(libq, "1.0.0")
    both.release(api, "1.0.0", ("libz", None, "0.5.0"))                   # never holds
    both.release(api, "2.0.0", ("libq", None, "0.5.0"))                   # never holds
    both.release(job, "1.0.0", ("libq", "9.0.0", None), ("ghost", *ANY))  # nor these
    both.release(job, "1.1.0", ("libz", "2.0.0", None))
    both.advise("A1", libz, [(None, "2.0.0")])
    both.scan("apart", {libz: "1.0.0", job: "1.0.0", libq: "1.0.0"})
    both.scan("on-it", {libz: "1.0.0", api: "1.0.0", libq: "1.0.0"})
    both.scan("of-it", {libz: "1.0.0", api: "2.0.0", libq: "1.0.0"})
    both.scan("mends", {libz: "1.0.0", job: "1.1.0"})
    got = both.plan(9)
    assert {d for d, p in got if p == "libz"} == {"apart", "of-it", "mends"}


def test_yanks_and_freezes_inside_a_set(svc):
    both, _ = example(svc, HERON, 3)
    worker = (HERON, "worker")
    both.freeze("d1", 2, 3, day=1)
    assert len(both.plan(9, day=1)) == 9
    assert {d for d, _ in both.plan(9, day=2)} == {"d0", "d2"}
    both.yank(worker, "2.0", day=3)
    assert both.plan(9, day=3) == {}
    both.release(worker, "2.0.post1", ("libz", "1.1", "2"), day=4)
    assert both.plan(3, day=4) == {(f"d{n}", p): v for n in range(3) for p, v in (
        ("libz", "1.1"), ("api", "2.0"), ("worker", "2.0.post1"))}
    both.yank((HERON, "libz"), "1.1", day=5)
    assert both.plan(9, day=5) == {}


def test_windows_hold_for_every_upgrade_of_a_set(svc):
    both, _ = example(svc, WREN, 2, windows=[2])
    for day in range(1, 9):
        assert len(both.plan(9, day=day)) == (6 if day == 2 else 0)


def test_a_newer_client_is_tried_when_the_next_one_does_not_fit(svc):
    """api 2 accepts nothing that closes the exposure, api 3 does; libz must not go too far."""
    both = Both(svc, [deployment("d1")])
    libz, api = (CRANE, "libz"), (CRANE, "api")
    for version in ("1", "2", "3", "4"):
        both.release(libz, version)
    for version, low, high in (("1", None, "2"), ("2", "1", "2"), ("3", "3", "4"), ("4", "9", None)):
        both.release(api, version, ("libz", low, high))
    both.advise("A1", libz, [(None, "2"), ("2", "3")])
    both.scan("d1", {libz: "1", api: "1"})
    assert both.plan(2) == {("d1", "libz"): "3", ("d1", "api"): "3"}
    assert both.plan(9) == {("d1", "libz"): "3", ("d1", "api"): "3"}


def test_a_set_around_a_ring(svc):
    """Two packages that require each other move together."""
    both = Both(svc, [deployment("d1")])
    a, b = (WREN, "a"), (WREN, "b")
    for p, q in ((a, "b"), (b, "a")):
        both.release(p, "1.0.0", (q, None, "2.0.0"))
        both.release(p, "2.0.0", (q, "2.0.0", None))
    both.advise("A1", a, [(None, "2.0.0")])
    both.scan("d1", {a: "1.0.0", b: "1.0.0"})
    both.plan(1)
    assert both.plan(2) == {("d1", "a"): "2.0.0", ("d1", "b"): "2.0.0"}


def test_two_exposures_that_need_different_versions(svc):
    """libz and libq are exposed. Each can close alone; together only with the right api."""
    both = Both(svc, [deployment("d1")])
    libz, libq, api = ((PLAIN, n) for n in ("libz", "libq", "api"))
    for p in (libz, libq):
        for version in ("1.0.0", "2.0.0"):
            both.release(p, version)
    both.release(api, "1.0.0", ("libz", None, "2.0.0"), ("libq", None, "2.0.0"))
    both.release(api, "1.1.0", ("libz", "2.0.0", None), ("libq", None, "2.0.0"))
    both.release(api, "1.2.0", ("libz", None, "2.0.0"), ("libq", "2.0.0", None))
    both.advise("A1", libz, [(None, "2.0.0")], 90)
    both.advise("A2", libq, [(None, "2.0.0")], 10)
    both.scan("d1", {libz: "1.0.0", libq: "1.0.0", api: "1.0.0"})
    for slots in (9, 3, 2, 1, 0):
        both.plan(slots)
    both.release(api, "2.0.0", ("libz", "2.0.0", None), ("libq", "2.0.0", None))
    for slots in (9, 3, 2, 1, 0):
        both.plan(slots)


@pytest.mark.parametrize("seed", range(400, 412))
def test_random_fleets(svc, seed):
    """40 days each. The slots are often one or two short of what the sets on offer take."""
    Play(svc, seed, slots=(1, 2, 3, 4, 5, 6, 8, 1000)).play(40)


@pytest.mark.parametrize("seed", range(420, 424))
def test_every_number_of_slots(svc, seed):
    """A plan does not change the fleet, so one fleet is planned with 0, 1, 2 ... slots."""
    rng = random.Random(seed)
    played = Play(svc, seed, count=8, pool=[(rng.choice((PLAIN, HERON)), f"p{n}")
                                            for n in range(8)])
    played.play(10)
    both = Both.__new__(Both)
    both.svc, both.model = svc, played.model
    for d in played.model.deployments:
        both.change(d, windows=list(range(7)))
    for slots in range(16):
        both.plan(slots)


def test_the_models_search_finds_the_smallest_sets():
    """The oracle itself, against trying every combination, with and without a plan begun."""
    class Nothing:
        """A service that accepts everything and plans nothing."""
        def __getattr__(self, name):
            return lambda *a, **k: Answer(name, a)

    class Answer:
        content = b"x"

        def __init__(self, name, args):
            p, version = args[:2] if name in ("release", "yank") else (None, None)
            fresh = model() is None or p is None or model().released(p, version) is None
            self.status_code = {"reset": 204, "scan": 200, "flag": 200, "change": 200, "yank": 200,
                                "release": 201 if fresh else 409}.get(name, 201)
            self.body = {"plan": {"day": args[0], "slots": args[1], "upgrades": []}
                         } if name == "plan" else {"yank": name == "yank" and {
                             "ecosystem": p[0], "package": p[1], "day": args[2],
                             "version": model().released(p, version)}}

        def json(self):
            return self.body

    def model():
        return played.model if played else None

    sizes, rng = [], random.Random(1)
    for seed in range(16):
        played = None
        played = Play(Nothing(), seed)
        played.stage = 3                 # its answers have no records to compare
        for _ in range(25):
            played.events()
            played.day += 1
            m = played.model
            for d, a in m.open:
                running = m.deployments[d]["running"]
                free = 1
                for p in running:
                    free *= 1 + len(m.targets(d, p))
                if free > 2000 or rng.random() < 0.5:
                    continue
                begun = [(d, p, rng.choice(m.targets(d, p))) for p in running
                         if m.targets(d, p) and rng.random() < 0.1]
                slots = rng.choice([1, 2, 3, 4, 99])
                sets, every = (sorted(sorted(s.items()) for s in how(d, a, begun, slots))
                               for how in (m.sets, m.every_set))
                assert sets == every
                sizes += [len(s) for s in sets[:1]]
    assert min(sizes.count(n) for n in (1, 2, 3)) >= 5, {n: sizes.count(n) for n in set(sizes)}
    assert versions.older(PLAIN, "1.9.0", "1.10.0")
