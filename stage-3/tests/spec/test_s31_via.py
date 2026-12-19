"""Stage 3, Top-level packages: which of them bring the vulnerable one in."""
import pytest

from model import Both, Play
from support import deployment, like, ok, team_token
from versions import CRANE, HERON, WREN

ANY = (None, None)


@pytest.fixture
def one(svc):
    """d1 alone: `run(edges)` releases each package at 1.0.0 with what it requires, publishes an
    advisory on every package and scans them all. Returns {package: via}."""
    both = Both(svc, [deployment("d1")])

    def run(edges, ecosystem="wren"):
        version = "1.0.0" if ecosystem in ("plain", "wren") else "1.0"
        for name, required in edges.items():
            both.release((ecosystem, name), version, *((q, *ANY) for q in required))
        for name in edges:
            both.advise(f"{ecosystem}.{name}", (ecosystem, name), [ANY])
        both.scan("d1", {(ecosystem, name): version for name in edges})
        both.compare()
        return {e["package"]: e["via"] for e in svc.exposures()}
    run.both = both
    return run


@pytest.mark.parametrize("edges,want", [
    ({"libz": []}, {"libz": ["libz"]}),
    ({"api": ["libz"], "libz": []}, {"api": ["api"], "libz": ["api"]}),
    ({"api": ["libz"], "libz": [], "worker": ["libz"]}, {"libz": ["api", "worker"]}),
    ({"a": ["b"], "b": ["c"], "c": ["d"], "d": []}, dict.fromkeys("abcd", ["a"])),
    # two ways to one package: named once
    ({"a": ["b", "c"], "b": ["d"], "c": ["d"], "d": []}, dict.fromkeys("abcd", ["a"])),
    # a short and a long way, and a second top in the middle
    ({"a": ["b", "d"], "b": ["c"], "c": ["d"], "d": [], "x": ["c"]},
     {"a": ["a"], "b": ["a"], "c": ["a", "x"], "d": ["a", "x"], "x": ["x"]}),
    # rings: nothing above, one above, one above both ways in, and a ring beside a chain
    ({"a": ["b"], "b": ["a"]}, {"a": [], "b": []}),
    ({"a": ["b"], "b": ["c"], "c": ["a"], "d": []}, {"a": [], "b": [], "c": [], "d": ["d"]}),
    ({"a": ["b"], "b": ["a", "c"], "c": []}, {"a": [], "b": [], "c": []}),
    ({"t": ["a"], "a": ["b"], "b": ["c"], "c": ["a"]}, dict.fromkeys("tabc", ["t"])),
    ({"a": ["b"], "b": ["a", "c"], "c": [], "t": ["c"]},
     {"a": [], "b": [], "c": ["t"], "t": ["t"]}),
    # package order is that of strings
    ({"b": ["z"], "a0": ["z"], "a-b": ["z"], "a": ["z"], "0": ["z"], "z": []},
     {"z": ["0", "a", "a-b", "a0", "b"]}),
    # what is required but not run takes no part
    ({"a": ["ghost", "b"], "b": ["ghost"]}, {"a": ["a"], "b": ["a"]}),
], ids=["itself", "one", "two", "chain", "diamond", "long-and-short", "ring", "ring-of-three",
        "below-a-ring", "ring-with-a-top", "ring-and-a-top", "order", "absent"])
@pytest.mark.parametrize("ecosystem", ["plain", "heron"])
def test_shapes(one, edges, want, ecosystem):
    like(one(edges, ecosystem), want)


def test_thirty_packages_in_a_chain(one):
    names = [f"p{n:02}" for n in range(30)]
    edges = {p: [q] for p, q in zip(names, names[1:])} | {names[-1]: []}
    assert one(edges) == dict.fromkeys(names, ["p00"])


def test_thirty_packages_every_way(one):
    """Every package requires the next ten: far too many ways to walk them one by one."""
    names = [f"p{n:02}" for n in range(30)]
    assert one({p: names[n + 1:n + 11] for n, p in enumerate(names)}) == \
        dict.fromkeys(names, ["p00"])


def test_a_requirement_that_does_not_hold_still_brings_it_in(svc):
    both = Both(svc, [deployment("d1")])
    both.release((WREN, "libz"), "3.0.0")
    both.release((WREN, "api"), "1.0.0", ("libz", None, "2.0.0"))
    both.advise("A1", (WREN, "libz"), [ANY])
    both.scan("d1", {(WREN, "libz"): "3.0.0", (WREN, "api"): "1.0.0"})
    like(svc.exposures(), [{"via": ["api"]}])


def test_one_name_in_two_ecosystems(svc):
    """heron's api requires heron's libz; crane's api requires nothing."""
    both = Both(svc, [deployment("d1")])
    for e in (HERON, CRANE):
        both.release((e, "libz"), "1.0")
        both.release((e, "api"), "1.0", *([("libz", *ANY)] if e == HERON else []))
        both.advise(f"A-{e}", (e, "libz"), [ANY])
    both.scan("d1", {(e, n): "1.0" for e in (HERON, CRANE) for n in ("api", "libz")})
    like(svc.exposures(), [{"ecosystem": CRANE, "via": ["libz"]},
                           {"ecosystem": HERON, "via": ["api"]}])


def test_via_follows_the_versions_that_run(svc):
    """Other releases of a package, other scans and other deployments change nothing; a scan
    that moves another package changes `via` and not the exposure."""
    both = Both(svc, [deployment("d1"), deployment("d2", "t2")])
    api, libz, job = ((HERON, n) for n in ("api", "libz", "job"))
    both.release(libz, "1.0")
    both.release(api, "1.0", ("libz", *ANY))
    both.release(api, "2.0")
    both.release(job, "1.0", ("api", *ANY), ("libz", "5.0", None))
    both.advise("A1", libz, [ANY])
    steps = [({libz: "1.0", api: "1.0"}, ["api"]), ({libz: "1", api: "1.0.0"}, ["api"]),
             ({libz: "1.0", api: "2"}, ["libz"]), ({libz: "1.0"}, ["libz"]),
             ({libz: "1.0", api: "1.0", job: "1.0"}, ["job"]),
             ({libz: "1.0", api: "2.0", job: "1.0"}, ["job"]),
             ({libz: "1.0", api: "0!1"}, ["api"])]
    both.scan("d2", {libz: "1.0"})
    for day, (running, via) in enumerate(steps):
        both.scan("d1", running, day)
        both.release(api, f"1.{day + 1}", ("job", *ANY))            # not run by anyone
        like(svc.exposures(deployment_id="d1"), [{"opened_day": 0, "via": via}])
        like(svc.exposures(team_token("t2")), [{"deployment_id": "d2", "via": ["libz"]}])
        both.compare()
    for day, (_, via) in enumerate(steps):
        like(svc.exposures(as_of=day, deployment_id="d1"), [{"via": via}])


def test_a_yanked_release_still_requires(svc):
    both = Both(svc, [deployment("d1")])
    both.release((WREN, "libz"), "1.0.0")
    both.release((WREN, "api"), "1.0.0", ("libz", *ANY))
    both.advise("A1", (WREN, "libz"), [ANY])
    both.yank((WREN, "api"), "1.0.0")
    both.scan("d1", {(WREN, "libz"): "1.0.0", (WREN, "api"): "1.0.0+x"})
    like(svc.exposures(), [{"via": ["api"]}])


@pytest.mark.parametrize("seed", range(300, 304))
def test_random_requirements(svc, seed):
    """Dense fleets of one ecosystem: `via` of every exposure on every day."""
    played = Play(svc, seed, pool=[(WREN if seed % 2 else HERON, f"p{n}") for n in range(8)],
                  rules=False)
    several = empty = 0
    for _ in range(30):
        played.play(1)
        for e in played.model.exposures():
            several += len(e["via"]) > 1
            empty += not e["via"]
    assert several > 5 and empty > 5, (several, empty)
    ok(svc.get("/health"))
