"""§9 and §11: what is exposed, fix-by days, weights, the listing and the summary."""
import pytest

from support import (OPS, advisory, deployment, fleet, like, ok, refused, team_token)

T1, T2 = team_token("t1"), team_token("t2")


def release_all(svc, package, *versions, day=0):
    for version in versions:
        ok(svc.release(package, version, day), 201)


def ids(exposures):
    return [(e["deployment_id"], e["advisory_id"]) for e in exposures]


# --- §1 rule 2 and §3: inside a range ----------------------------------------------------

@pytest.mark.parametrize("ranges,inside,outside", [
    ([("1.0.0", "1.2.0")], ["1.0.0", "1.1.999999999", "1.1.0"], ["0.999999999.9", "1.2.0"]),
    ([("1.9.0", "1.10.0")], ["1.9.0", "1.9.10"], ["1.8.9", "1.10.0", "1.11.0", "1.1.0"]),
    ([("2.0.0", "10.0.0")], ["2.0.0", "9.0.0"], ["1.0.0", "10.0.0", "11.0.0"]),
    ([(None, "1.0.0")], ["0.0.0", "0.9.9"], ["1.0.0", "1.0.1"]),
    ([("1.0.0", None)], ["1.0.0", "999999999.999999999.999999999"], ["0.9.9"]),
    ([(None, None)], ["0.0.0", "999999999.0.0"], []),
    ([("3.0.0", "3.1.0"), (None, "1.0.0"), ("2.0.0", "2.1.0")],
     ["0.5.0", "2.0.5", "3.0.0"], ["1.0.0", "1.5.0", "2.1.0", "2.9.0", "3.1.0"]),
    ([("1.0.0", "2.0.0"), ("1.5.0", "3.0.0")], ["1.0.0", "1.7.0", "2.0.0"], ["3.0.0"]),
])
def test_ranges(svc, ranges, inside, outside):
    release_all(svc, "libz", *inside, *outside)
    ok(svc.advise("A1", ranges=ranges), 201)
    for version in inside + outside:
        ok(svc.scan("d1", {"libz": version}))
        want = [("d1", "A1")] if version in inside else []
        assert ids(svc.exposures()) == want, version


def test_only_the_advisorys_package_counts(svc):
    release_all(svc, "libz", "1.0.0")
    release_all(svc, "libq", "1.0.0")
    ok(svc.advise("A1", "libz", [(None, None)]), 201)
    ok(svc.scan("d1", {"libq": "1.0.0"}))
    assert svc.exposures() == []
    assert svc.exposures(deployment_id="d2") == []


# --- fix-by, overdue, opening and closing ------------------------------------------------

@pytest.mark.parametrize("severity,days", [(100, 7), (90, 7), (89, 30), (70, 30), (69, 90),
                                           (40, 90), (39, 180), (1, 180), (0, 180)])
def test_fix_by_and_overdue(svc, severity, days):
    release_all(svc, "libz", "1.0.0")
    ok(svc.advise("A1", severity=severity, day=2), 201)
    ok(svc.scan("d1", {"libz": "1.0.0"}, 4))
    due = 4 + days
    want = {"deployment_id": "d1", "advisory_id": "A1", "ecosystem": "plain",
            "package": "libz", "version": "1.0.0",
            "opened_day": 4, "fix_by": due, "exploited": False, "overdue": False}
    for day, late in ((4, False), (due, False), (due + 1, True)):
        release_all(svc, "tick", f"{day}.0.0", day=day)
        like(svc.exposures(), [{**want, "overdue": late}])
        risk = 3 * severity * (5 if late else 1)
        like(svc.summary(), {"day": day, "open_exposures": 1, "overdue": int(late),
                             "exploited_open": 0, "risk": risk})


def test_opened_by_publication(svc):
    release_all(svc, "libz", "1.0.0")
    ok(svc.scan("d1", {"libz": "1.0.0"}, 1))
    ok(svc.scan("d2", {"libz": "1.0.0"}, 2))
    ok(svc.advise("A1", severity=95, day=6), 201)
    like(svc.exposures(), [{"deployment_id": d, "opened_day": 6, "fix_by": 13}
                           for d in ("d1", "d2")])


def test_a_change_of_version_keeps_the_exposure(svc):      # D6
    release_all(svc, "libz", "1.0.0", "1.1.0", "3.0.0")
    ok(svc.advise("A1", ranges=[("1.0.0", "1.0.5"), ("1.1.0", "2.0.0")], severity=70), 201)
    ok(svc.scan("d1", {"libz": "1.0.0"}, 3))
    ok(svc.scan("d1", {"libz": "1.1.0"}, 8))
    like(svc.exposures(), [{"version": "1.1.0", "opened_day": 3, "fix_by": 33}])


@pytest.mark.parametrize("between", [{"libz": "3.0.0"}, {}, {"libq": "1.0.0"}])
def test_an_exposure_that_comes_back_is_new(svc, between):
    release_all(svc, "libz", "1.0.0", "3.0.0")
    release_all(svc, "libq", "1.0.0")
    ok(svc.advise("A1", severity=90), 201)
    ok(svc.scan("d1", {"libz": "1.0.0"}, 1))
    ok(svc.scan("d1", between, 9))
    assert svc.exposures() == []
    like(svc.summary(), {"open_exposures": 0, "risk": 0, "overdue": 0})
    ok(svc.scan("d1", {"libz": "1.0.0"}, 12))
    like(svc.exposures(), [{"opened_day": 12, "fix_by": 19, "overdue": False}])


def test_a_repeated_scan_keeps_the_exposure(svc):
    release_all(svc, "libz", "1.0.0")
    ok(svc.advise("A1", severity=90), 201)
    for day in (1, 1, 5, 9):
        ok(svc.scan("d1", {"libz": "1.0.0"}, day))
    like(svc.exposures(), [{"opened_day": 1, "fix_by": 8, "overdue": True}])
    assert svc.deployment("d1")["last_scan_day"] == 9


def test_exploited(svc):
    release_all(svc, "libz", "1.0.0")
    ok(svc.advise("A1", severity=90, day=3), 201)
    ok(svc.flag("A1", 3))                                 # on the publication day
    ok(svc.advise("A2", severity=10, day=3), 201)
    ok(svc.scan("d1", {"libz": "1.0.0"}, 3))
    like(svc.exposures(), [{"advisory_id": "A1", "exploited": True},
                           {"advisory_id": "A2", "exploited": False}])
    like(svc.summary(), {"open_exposures": 2, "exploited_open": 1, "risk": 3 * 90 * 10 + 3 * 10})
    ok(svc.flag("A2", 11))                                # A1 is overdue from day 11 (3 + 7 < 11)
    like(svc.exposures(), [{"advisory_id": "A1", "fix_by": 10, "overdue": True},
                           {"advisory_id": "A2", "exploited": True, "overdue": False}])
    like(svc.summary(), {"exploited_open": 2, "overdue": 1,
                         "risk": 3 * 90 * 10 * 5 + 3 * 10 * 10})


def test_a_change_moves_the_weight_not_the_fix_by(svc):
    release_all(svc, "libz", "1.0.0")
    ok(svc.advise("A1", severity=80), 201)
    ok(svc.scan("d1", {"libz": "1.0.0"}, 2))
    ok(svc.scan("d2", {"libz": "1.0.0"}, 2))
    assert svc.summary()["risk"] == (3 + 5) * 80
    before = svc.exposures()
    ok(svc.change("d1", 10, criticality=1))
    assert svc.summary()["risk"] == (1 + 5) * 80
    assert svc.exposures() == before
    ok(svc.change("d1", 33, criticality=4, windows=[2]))
    assert svc.summary()["risk"] == (4 + 5) * 80 * 5


# --- the listing -------------------------------------------------------------------------

ORDER = ["D1", "a", "a-b", "a.b", "a0", "a:b", "d1", "d1-x", "d1.x", "d10", "d2", "d_2"]


@pytest.fixture
def listed(blank):
    """Deployments and advisories whose ids sort differently as numbers, without case, or
    joined by the slash of `after`."""
    body = fleet([deployment(d, "t2" if d == "d1-x" else "t1") for d in reversed(ORDER)])
    ok(blank.reset(body), 204)
    release_all(blank, "libz", "1.0.0")
    for advisory_id in ("A2", "A10", "A1", "A1-b", "a1"):
        ok(blank.advise(advisory_id, severity=10), 201)
    for d in reversed(ORDER):
        ok(blank.scan(d, {"libz": "1.0.0"}))
    return blank


def test_ids_sort_as_strings(listed):
    want = [(d, a) for d in ORDER for a in ("A1", "A1-b", "A10", "A2", "a1")]
    assert ids(listed.exposures()) == want
    assert ids(listed.exposures(T1)) == [w for w in want if w[0] != "d1-x"]
    assert ids(listed.exposures(T2)) == [w for w in want if w[0] == "d1-x"]
    for limit in (1, 7, 60, 59):
        assert ids(listed.exposures(limit=limit)) == want


def test_after_need_not_name_an_open_exposure(listed):
    everything = ids(listed.exposures())
    for d, a in [("d1", "A1"), ("d1", "A11"), ("d1", "zzz"), ("d1", "0"), ("0", "0"), ("a", "a1"),
                 ("d1-x", "a1"), ("d11", "A1"), ("zzz", "zzz"), ("nope", "nope"), ("a-", "x")]:
        got = ok(listed.get("/exposures", OPS, after=f"{d}/{a}", limit=500))
        assert ids(got["exposures"]) == [e for e in everything if e > (d, a)], (d, a)
        assert got["has_more"] is False
    got = ok(listed.get("/exposures", OPS, after="d1/A10", deployment_id="d1", limit=1))
    assert (ids(got["exposures"]), got["has_more"]) == ([("d1", "A2")], True)
    got = ok(listed.get("/exposures", OPS, after="d1/A2", deployment_id="d1", limit=1))
    assert (ids(got["exposures"]), got["has_more"]) == ([("d1", "a1")], False)
    assert ok(listed.get("/exposures", OPS, after="d2/A1", deployment_id="d1"))["exposures"] == []
    ok(listed.scan("a-b", {}))                            # the row of `after` closes
    got = ok(listed.get("/exposures", OPS, after="a-b/A10", limit=1))
    assert ids(got["exposures"]) == [("a.b", "A1")]


def test_one_deployments_exposures(listed):
    assert {d for d, _ in ids(listed.exposures(deployment_id="d1"))} == {"d1"}
    assert len(listed.exposures(T2, deployment_id="d1-x")) == 5
    for token, d in ((OPS, "nope"), (T1, "nope"), (T1, "d1-x"), (T2, "d1")):
        refused(listed.get("/exposures", token, deployment_id=d), 404, "not_found")


def test_default_limit(blank):
    ok(blank.reset(fleet([deployment(f"d{n}") for n in range(101)])), 204)
    release_all(blank, "libz", "1.0.0")
    ok(blank.advise("A1"), 201)
    for n in range(100):
        ok(blank.scan(f"d{n}", {"libz": "1.0.0"}))
    page = ok(blank.get("/exposures", OPS))
    assert (len(page["exposures"]), page["has_more"]) == (100, False)
    ok(blank.scan("d100", {"libz": "1.0.0"}))
    page = ok(blank.get("/exposures", OPS))
    assert (len(page["exposures"]), page["has_more"]) == (100, True)


@pytest.mark.parametrize("params", [
    {"limit": "0"}, {"limit": "501"}, {"limit": "-1"}, {"limit": "x"}, {"limit": "1.5"},
    {"limit": ""}, {"limit": "1e2"}, {"limit": "99999999999999999999"},
    {"after": "d1"}, {"after": "d1/"}, {"after": "/A1"}, {"after": "/"}, {"after": ""},
    {"after": "d1/A1/x"}, {"after": "d 1/A1"}, {"after": "d1/A 1"}, {"after": "x" * 65 + "/A1"},
    {"limit": "0", "deployment_id": "nope"}, {"after": "d1", "deployment_id": "nope"},    # D4
])
def test_bad_queries(svc, params):
    for token in (OPS, T1):
        refused(svc.get("/exposures", token, **params), 422, "validation_failed")


def test_limit_ends(svc):
    for limit in ("1", "500"):
        assert ok(svc.get("/exposures", OPS, limit=limit)) == {"exposures": [], "has_more": False}


def test_summary_of_an_empty_fleet(svc):
    like(svc.summary(), {"day": 0, "open_exposures": 0, "overdue": 0, "exploited_open": 0,
                         "risk": 0})
