"""Stage 2, Plans: what takes a slot."""
import pytest

from support import deployment, fleet, ok
from versions import CRANE, ECOSYSTEMS, HERON, PLAIN, WREN

OLD = {PLAIN: "1.0.0", WREN: "1.0.0", HERON: "1.0", CRANE: "1.0"}
NEW = {PLAIN: "2.0.0", WREN: "2.0.0", HERON: "2.0", CRANE: "2.0"}


def prepare(svc, packages, count=10):
    """`count` deployments, all exposed in each package, each closed by one release."""
    ids = [f"d{n}" for n in range(count)]
    ok(svc.reset(fleet([deployment(d) for d in ids])), 204)
    for n, (e, name) in enumerate(packages):
        ok(svc.release((e, name), OLD[e]), 201)
        ok(svc.release((e, name), NEW[e]), 201)
        ok(svc.advise(f"A{n}", (e, name), [(None, NEW[e])]), 201)
    for d in ids:
        ok(svc.scan(d, {(e, name): OLD[e] for e, name in packages}))


def plan(svc, day, slots):
    ups = ok(svc.plan(day, slots), 201)["plan"]["upgrades"]
    return sorted((u["ecosystem"], u["package"], u["deployment_id"]) for u in ups), \
        len({(u["ecosystem"], u["package"], u["version"],
              u["deployment_id"] if u["ecosystem"] == PLAIN else None) for u in ups})


@pytest.mark.parametrize("ecosystem", ECOSYSTEMS)
def test_a_slot_is_shared_except_in_plain(svc, ecosystem):
    """With one slot too many, rule 4 asks for every upgrade."""
    prepare(svc, [(ecosystem, "libz")])
    everything = [(ecosystem, "libz", f"d{n}") for n in range(10)]
    enough = 10 if ecosystem == PLAIN else 1
    assert plan(svc, 0, 0) == ([], 0)
    assert plan(svc, 1, enough + 1) == (everything, enough)
    ups, used = plan(svc, 2, enough)
    assert used == enough and set(ups) <= set(everything)
    if ecosystem == PLAIN:
        ups, used = plan(svc, 3, 4)
        assert (len(ups), used) == (4, 4)


def test_the_same_name_in_two_ecosystems_takes_two_slots(svc):
    prepare(svc, [(HERON, "libz"), (CRANE, "libz"), (WREN, "libz"), (PLAIN, "libz")], 3)
    ups, used = plan(svc, 0, 7)
    assert (len(ups), used) == (12, 6)
    for day, slots in enumerate((1, 2, 3, 4, 5, 6), start=1):
        assert plan(svc, day, slots)[1] == slots


def test_two_versions_of_a_package_take_two_slots(svc):
    """d0 to d4 run 1.0 and can go to 1.1 or 9.0; d5 to d9 run 5.0 and can only go to 9.0."""
    p = (HERON, "libz")
    ok(svc.reset(fleet([deployment(f"d{n}") for n in range(10)])), 204)
    for version in ("1.0", "1.1", "5.0", "9.0"):
        ok(svc.release(p, version), 201)
    ok(svc.advise("A1", p, [("1.0", "1.1"), ("9.0", None)]), 201)      # only 1.1 and 5.0 close it
    ok(svc.advise("A2", p, [("5.0", "9.0")]), 201)                      # only 9.0 closes it
    for n in range(10):
        ok(svc.scan(f"d{n}", {p: "1.0" if n < 5 else "5.0"}))
    for day, slots in enumerate((3, 2, 1, 0)):
        ups = ok(svc.plan(day, slots), 201)["plan"]["upgrades"]
        assert len({u["version"] for u in ups}) <= slots
        if slots == 3:                    # a slot to spare: rule 4 leaves nobody out
            assert sorted(u["deployment_id"] for u in ups) == [f"d{n}" for n in range(10)]
        assert bool(ups) == bool(slots)


def test_the_upgrade_names_the_release_as_released(svc):
    p = (HERON, "libz")
    ok(svc.release(p, "1"), 201)
    ok(svc.release(p, "0!2.0.0"), 201)
    ok(svc.advise("A1", p, [(None, "2")]), 201)
    ok(svc.scan("d2", {p: "1.0"}))
    (up,) = ok(svc.plan(0, 1), 201)["plan"]["upgrades"]
    assert up == {"deployment_id": "d2", "ecosystem": HERON, "package": "libz",
                  "version": "0!2.0.0"}
