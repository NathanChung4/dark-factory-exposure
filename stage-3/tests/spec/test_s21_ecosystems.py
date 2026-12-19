"""Stage 2, Ecosystems: a package is its ecosystem and its name, in every request and record."""
import pytest

from support import (OPS, deployment, fleet, like, named, ok, ranges_of, recorded, refused,
                     team_token)
from versions import CRANE, ECOSYSTEMS, HERON, PLAIN, WREN

LIBZ = {PLAIN: "1.0.0", WREN: "1.0.0", HERON: "1.0", CRANE: "1.0-1"}
NEXT = {PLAIN: "1.1.0", WREN: "1.1.0", HERON: "1.1", CRANE: "1.1-1"}


def test_one_name_in_four_ecosystems(svc):
    """Releases, advisories, scans, exposures, plans and yanks of one do not touch another."""
    for number, (e, version) in enumerate(LIBZ.items()):
        got = ok(svc.release((e, "libz"), version), 201)["release"]
        like(got, {"ecosystem": e, "package": "libz", "version": version, "day": 0})
        ok(svc.release((e, "libz"), NEXT[e]), 201)
        ranges = [(None, NEXT[e])]
        want = {"advisory_id": f"A{number}", "ecosystem": e, "package": "libz",
                "ranges": ranges_of(ranges), "published_day": 0, "exploited_day": None}
        like(ok(svc.advise(f"A{number}", (e, "libz"), ranges), 201)["advisory"], want)
        like(ok(svc.get(f"/advisories/A{number}", OPS))["advisory"], want)
    running = {(e, "libz"): LIBZ[e] for e in reversed(ECOSYSTEMS)}
    like(ok(svc.scan("d2", running))["deployment"], {"packages": recorded(running)})
    assert [p["ecosystem"] for p in svc.deployment("d2")["packages"]] == \
        ["crane", "heron", "plain", "wren"]
    like(svc.exposures(), [{"advisory_id": f"A{n}", "ecosystem": e, "package": "libz",
                            "version": LIBZ[e]} for n, e in enumerate(ECOSYSTEMS)])
    like(ok(svc.flag("A2", 0))["advisory"], {"ecosystem": HERON, "package": "libz"})
    ok(svc.yank((WREN, "libz"), NEXT[WREN]))
    plan = ok(svc.plan(0, 9), 201)["plan"]
    assert sorted((u["deployment_id"], u["ecosystem"], u["package"], u["version"])
                  for u in plan["upgrades"]) == [
        ("d2", e, "libz", NEXT[e]) for e in (CRANE, HERON, PLAIN)]
    ok(svc.scan("d2", {(WREN, "libz"): "1.0.0"}))
    like(svc.exposures(), [{"ecosystem": WREN}])


def test_the_same_text_is_a_release_of_one_ecosystem_only(svc):
    ok(svc.release((WREN, "libz"), "1.0.0"), 201)
    refused(svc.scan("d1", {"libz": "1.0.0"}), 409, "unknown_release")
    refused(svc.scan("d1", {(PLAIN, "libz"): "1.0.0"}), 409, "unknown_release")
    refused(svc.yank("libz", "1.0.0"), 409, "unknown_release")
    ok(svc.release("libz", "1.0.0"), 201)
    ok(svc.scan("d1", {"libz": "1.0.0", (WREN, "libz"): "1.0.0"}))


def test_without_an_ecosystem_it_is_plain(svc):
    like(ok(svc.release("libz", "1.0.0"), 201)["release"], {"ecosystem": PLAIN})
    refused(svc.release((PLAIN, "libz"), "1.0.0"), 409, "already_released")
    like(ok(svc.advise("A1"), 201)["advisory"], {"ecosystem": PLAIN})
    ok(svc.scan("d1", {(PLAIN, "libz"): "1.0.0"}))
    like(svc.exposures(), [{"ecosystem": PLAIN, "package": "libz"}])
    like(ok(svc.yank("libz", "1.0.0"))["yank"], {"ecosystem": PLAIN})


def test_a_version_is_read_in_its_ecosystem(svc):
    for e, version in ((PLAIN, "1.0"), (WREN, "1.0"), (PLAIN, "1.0.0-rc.1"), (HERON, "1.0.0-rc.1"),
                       (HERON, "1.0-1"), (CRANE, "1!1.0"), (WREN, "1!1.0.0"), (HERON, "1:1.0")):
        refused(svc.release((e, "libz"), version), 422, "validation_failed")
        refused(svc.advise("A1", (e, "libz"), [(None, version)]), 422, "validation_failed")
    ok(svc.release((HERON, "libz"), "1.0"), 201)
    refused(svc.scan("d1", {(HERON, "libz"): "1.0-1"}), 422, "validation_failed")


def test_packages_are_in_order_of_ecosystem_then_name(svc):
    """Names compare as strings; joined names would put `heron/b` before `heron/a-b` wrongly."""
    names = ["b", "a", "a-b", "a0", "0a"]
    running = {(e, n): LIBZ[e] for e in ECOSYSTEMS for n in names}
    for (e, n), version in running.items():
        ok(svc.release((e, n), version), 201)
    ok(svc.scan("d1", running))
    got = [(p["ecosystem"], p["package"]) for p in svc.deployment("d1")["packages"]]
    assert got == [(e, n) for e in ("crane", "heron", "plain", "wren")
                   for n in ("0a", "a", "a-b", "a0", "b")]


@pytest.fixture
def mixed(blank):
    """30 deployments, each exposed in every ecosystem: advisories A0 to A3."""
    ids = [f"d{n}" for n in range(30)]
    ok(blank.reset(fleet([deployment(d, "t1" if n % 3 else "t2") for n, d in enumerate(ids)])),
       204)
    for n, e in enumerate(ECOSYSTEMS):
        ok(blank.release((e, "libz"), LIBZ[e]), 201)
        ok(blank.advise(f"A{n}", (e, "libz"), [(None, None)]), 201)
    for d in ids:
        ok(blank.scan(d, {(e, "libz"): LIBZ[e] for e in ECOSYSTEMS}))
    return blank


@pytest.mark.parametrize("ecosystem", ECOSYSTEMS)
def test_the_ecosystem_filter(mixed, ecosystem):
    everything = mixed.exposures()
    assert len(everything) == 120
    want = [e for e in everything if e["ecosystem"] == ecosystem]
    assert len(want) == 30
    for limit in (1, 7, 30, 500):
        assert mixed.exposures(limit=limit, ecosystem=ecosystem) == want
    page = ok(mixed.get("/exposures", OPS, ecosystem=ecosystem, limit=30))
    assert (page["exposures"], page["has_more"]) == (want, False)
    assert mixed.exposures(ecosystem=ecosystem, deployment_id="d7") == \
        [e for e in want if e["deployment_id"] == "d7"]
    assert mixed.exposures(team_token("t2"), ecosystem=ecosystem) == \
        [e for e in want if int(e["deployment_id"][1:]) % 3 == 0]
    page = ok(mixed.get("/exposures", OPS, ecosystem=ecosystem, after="d20/A9", limit=2))
    assert page["exposures"] == [e for e in want if e["deployment_id"] > "d20"][:2]


def test_bad_ecosystem_filters(svc):
    for value in ("", "pip", "Plain", "plain ", "plain,wren"):
        refused(svc.get("/exposures", OPS, ecosystem=value), 422, "validation_failed")
        refused(svc.get("/exposures", OPS, ecosystem=value, deployment_id="nope"), 422,
                "validation_failed")                                    # as D4


# --- one version, written two ways -------------------------------------------------------

PAIRS = [(WREN, "1.0.0+a", "1.0.0", "2.0.0"), (HERON, "2.0", "0!2.0.0", "3.0"),
         (CRANE, "1.0", "0:01.0-0", "2")]


@pytest.mark.parametrize("ecosystem,first,second,newer", PAIRS)
def test_each_record_keeps_its_own_text(svc, ecosystem, first, second, newer):
    p = (ecosystem, "libz")
    like(ok(svc.release(p, first), 201)["release"], {"version": first})
    refused(svc.release(p, second, 3), 409, "already_released")              # D15
    assert svc.summary()["day"] == 0
    ok(svc.release(p, newer), 201)
    sent = [(second, newer)]
    like(ok(svc.advise("A1", p, sent), 201)["advisory"], {"ranges": ranges_of(sent)})
    ok(svc.scan("d2", {p: second}, 1))                                  # a known release
    like(svc.deployment("d2"), {"packages": recorded({p: second})})
    like(svc.exposures(), [{"version": second, "opened_day": 1}])
    ok(svc.scan("d2", {p: first}, 2))                                   # the same exposure
    like(svc.exposures(), [{"version": first, "opened_day": 1}])
    like(svc.deployment("d2"), {"packages": recorded({p: first}), "last_scan_day": 2})
    got = ok(svc.plan(2, 1), 201)["plan"]["upgrades"]
    like(got, [{"deployment_id": "d2", **named(p), "version": newer}])


@pytest.mark.parametrize("ecosystem,first,second,newer", PAIRS)
def test_the_same_version_is_no_upgrade(svc, ecosystem, first, second, newer):
    """The deployment runs the only release, written another way, and nothing is newer."""
    p = (ecosystem, "libz")
    ok(svc.release(p, first), 201)
    ok(svc.advise("A1", p, [(None, newer)]), 201)
    ok(svc.scan("d2", {p: second}))
    assert len(svc.exposures()) == 1
    assert ok(svc.plan(0, 9), 201)["plan"]["upgrades"] == []
