"""Stage 3, Reading the past: every earlier day as it stood at its end."""
import json

import pytest

from model import Both, Play
from support import (FEED, OPS, SCANNER, deployment, fleet, kill_and_start, like, ok, recorded,
                     refused, team_token, together)
from versions import ECOSYSTEMS, WREN

T1, T2 = team_token("t1"), team_token("t2")
READS = ("/exposures", "/summary", "/deployments/d1")


def shown(svc, model, **params):
    """Everything the service shows, now or with `as_of`."""
    page = {"limit": 7, **params}
    return {
        "summary": svc.summary(**params), "exposures": svc.exposures(**params),
        "pages of 7": svc.exposures(**page), "t1": svc.exposures(T1, **params),
        "t2": svc.exposures(T2, **params),
        "t1's records": [svc.deployment(d, T1, **params) for d, about in model.deployments.items()
                         if about["team_id"] == "t1"],
        "records": [svc.deployment(d, **params) for d in model.deployments],
        **{e: svc.exposures(ecosystem=e, **params) for e in ECOSYSTEMS},
        **{d: svc.exposures(deployment_id=d, **params) for d in list(model.deployments)[:3]},
        "both": svc.exposures(T1, ecosystem="wren", limit=2, **params)}


@pytest.mark.parametrize("seed", range(500, 503))
def test_every_day_is_shown_as_it_was_shown_then(svc, seed):
    """What the service answered at the end of each day, it answers for that day for ever, as
    long as nothing comes late (stage 4: test_s43_known): in the same words, after the fleet
    went on, a kill, and a move to a fresh service."""
    played = Play(svc, seed, rules=False, late=False)
    then = []
    for _ in range(24):
        played.play(1, compare=False)
        then.append(shown(svc, played.model))
    assert sum(len(day["exposures"]) for day in then) > 200

    def as_before():
        answers = together([lambda day=day: shown(svc, played.model, as_of=day)
                            for day in range(24)], width=8)
        for day, (was, is_now) in enumerate(zip(then, answers)):
            for what, want in was.items():
                assert is_now[what] == want, f"{what} as of day {day}"
    as_before()
    played.compare_past()
    kill_and_start()
    svc.reconnect()
    as_before()
    document = ok(svc.get("/_test/export"))
    ok(svc.reset(fleet()), 204)
    ok(svc.send("POST", "/_test/import", raw=json.dumps(document, sort_keys=True)), 204)
    as_before()
    played.play(3, compare=False)
    kill_and_start()
    svc.reconnect()
    as_before()
    played.compare_past()


@pytest.fixture
def both(svc):
    """d1 (t1) and d2 (t2), wren libz 1.0.0 and 2.0.0, api 1.0.0 that requires libz, and A1 on
    libz below 2 with 7 days to fix."""
    both = Both(svc, [deployment("d1", "t1", 2, [1]), deployment("d2", "t2", 3)])
    for version in ("1.0.0", "2.0.0"):
        both.release((WREN, "libz"), version)
    both.release((WREN, "api"), "1.0.0", ("libz", None, None))
    both.advise("A1", (WREN, "libz"), [(None, "2.0.0")], 90)
    both.old, both.new = {(WREN, "libz"): "1.0.0"}, {(WREN, "libz"): "2.0.0"}
    return both


def past(svc, day, **params):
    return svc.exposures(as_of=day, **params)


def test_days_without_requests(svc, both):
    """Each shows the fleet of the last request before it, with weights on that day."""
    both.scan("d1", both.old, 3)
    both.flag("A1", 20)
    both.scan("d1", both.new, 40)
    row = {"deployment_id": "d1", "advisory_id": "A1", "ecosystem": WREN, "package": "libz",
           "version": "1.0.0", "via": ["libz"], "opened_day": 3, "fix_by": 10}
    for day in range(41):
        open_then = 3 <= day < 40
        late, flagged = day > 10, day >= 20
        like(past(svc, day), [{**row, "overdue": late, "exploited": flagged}] * open_then)
        like(svc.summary(as_of=day), {
            "day": day, "open_exposures": int(open_then), "overdue": int(open_then and late),
            "exploited_open": int(open_then and flagged),
            "risk": open_then * 2 * 90 * (5 if late else 1) * (10 if flagged else 1)})
        like(svc.deployment("d1", as_of=day), {
            "last_scan_day": None if day < 3 else 3 if day < 40 else 40,
            "packages": recorded({} if day < 3 else both.old if day < 40 else both.new)})
    both.model.day = 40
    assert svc.exposures() == []


def test_changes_show_from_their_day_on(svc, both):
    """Criticality and windows as they were, in the record and in the risk."""
    both.scan("d1", both.old, 1)
    both.change("d1", 2, criticality=5)
    both.change("d1", 4, windows=[6, 2])
    both.change("d1", 4, criticality=1)
    both.change("d1", 4, criticality=3)                    # the last of a day is the day's
    for day, (criticality, windows) in enumerate([(2, [1]), (2, [1]), (5, [1]), (5, [1]),
                                                  (3, [6, 2])]):
        like(svc.deployment("d1", as_of=day), {"criticality": criticality, "windows": windows,
                                               "team_id": "t1", "deployment_id": "d1"})
        assert svc.summary(as_of=day)["risk"] == (criticality * 90 if day else 0)


def test_the_version_and_via_of_that_day(svc, both):
    api, libz = (WREN, "api"), (WREN, "libz")
    both.release(libz, "1.5.0", day=1)
    for day, running in enumerate([{libz: "1.0.0+x"}, {libz: "1.0.0", api: "1.0.0"},
                                   {libz: "1.5.0", api: "1.0.0"}, {libz: "1.5.0"}], start=1):
        both.scan("d1", running, day)
    assert past(svc, 0) == []
    for day, (version, via) in enumerate([("1.0.0+x", "libz"), ("1.0.0", "api"), ("1.5.0", "api"),
                                          ("1.5.0", "libz")], start=1):
        like(past(svc, day), [{"opened_day": 1, "version": version, "via": [via]}])


def test_closed_and_opened_again_on_one_day(svc, both):                     # D27
    """On day 5: d1 closes and opens again, d2 opens and closes. On day 7 d1 closes, opens and
    closes."""
    both.scan("d1", both.old, 2)
    for running in (both.new, both.old):
        both.scan("d1", running, 5)
    for running in (both.old, both.new):
        both.scan("d2", running, 5)
    for running in (both.new, both.old, both.new):
        both.scan("d1", running, 7)
    both.plan(0, day=9)
    for day, want in {1: [], 2: [2], 4: [2], 5: [5], 6: [5], 7: [], 8: [], 9: []}.items():
        like(past(svc, day), [{"deployment_id": "d1", "opened_day": n, "fix_by": n + 7}
                              for n in want])
        assert svc.summary(as_of=day)["open_exposures"] == len(want)
        assert past(svc, day, deployment_id="d2") == []
    like(svc.deployment("d2", as_of=5), {"packages": recorded(both.new), "last_scan_day": 5})
    both.compare()


def test_what_came_later_does_not_show(svc, both):
    """An advisory published later and a release made later are not seen on earlier days, though
    the package ran all along."""
    both.scan("d1", both.old, 1)
    both.advise("A0", (WREN, "libz"), [(None, None)], 40, day=6)
    both.release((WREN, "libz"), "3.0.0", day=6)
    both.yank((WREN, "libz"), "1.0.0", day=6)
    both.freeze("d1", 6, 9, day=6)
    both.scan("d1", {}, 8)
    for day, want in ((0, []), (1, ["A1"]), (5, ["A1"]), (6, ["A0", "A1"]), (7, ["A0", "A1"]),
                      (8, [])):
        assert [e["advisory_id"] for e in past(svc, day)] == want, day
    assert past(svc, 7)[0]["opened_day"] == 6


def test_as_of_the_highest_day_is_now(svc, both):
    """The day is not over: a later request of that day changes what it shows."""
    both.scan("d1", both.old, 4)
    assert svc.exposures(as_of=4) == svc.exposures() != []
    assert svc.summary(as_of=4) == svc.summary()
    assert svc.deployment("d1", as_of=4) == svc.deployment("d1")
    both.scan("d1", both.new, 4)
    assert svc.exposures(as_of=4) == svc.exposures() == []
    assert svc.summary(as_of=4) == svc.summary()
    both.scan("d2", both.old, 4)
    assert svc.summary(as_of=4) == svc.summary()
    both.flag("A1", 4)
    both.change("d2", 4, criticality=1)
    for day in (4, 6):
        like(svc.exposures(as_of=4), [{"deployment_id": "d2", "opened_day": 4, "exploited": True}])
        like(svc.summary(as_of=4), {"day": 4, "open_exposures": 1, "exploited_open": 1,
                                    "risk": 900})
        both.plan(0, day=day)


def test_refused_and_repeated_requests_leave_the_past_alone(svc, both):
    both.scan("d1", both.old, 2)
    sent = {"day": 3, "packages": []}
    ok(svc.post("/deployments/d1/scans", SCANNER, sent, key="K"))
    both.model.scan("d1", {}, 3)
    both.scan("d1", both.old, 5)
    before = [svc.snapshot(), past(svc, 2), past(svc, 3), past(svc, 4)]
    ok(svc.post("/deployments/d1/scans", SCANNER, sent, key="K"))
    refused(svc.flag("A1", 3), 409, "stale_time")
    refused(svc.scan("d1", {(WREN, "libz"): "9.0.0"}, 8), 409, "unknown_release")
    refused(svc.change("d1", 4, criticality=1), 409, "stale_time")
    assert [svc.snapshot(), past(svc, 2), past(svc, 3), past(svc, 4)] == before
    refused(svc.get("/summary", OPS, as_of=6), 422, "validation_failed")
    both.compare()


def test_days_far_apart(svc, both):
    """The service may not count its way from one day to the next."""
    far = 2 ** 62
    both.scan("d1", both.old, 1000)
    both.scan("d2", both.old, far)
    for day, count in ((0, 0), (999, 0), (1000, 1), (far // 2, 1), (far - 1, 1), (far, 2)):
        assert len(past(svc, day)) == svc.summary(as_of=day)["open_exposures"] == count
        assert svc.summary(as_of=day)["day"] == day
    like(past(svc, far - 1), [{"opened_day": 1000, "overdue": True}])
    refused(svc.get("/summary", OPS, as_of=far + 1), 422, "validation_failed")


# --- the parameter -----------------------------------------------------------------------

BAD = ["", "-1", "1.0", "1e0", "x", "+1", " 1", "1 ", "0x1", "null", "1,2", "\u0661", "\uff11",
       "99999999999999999999", "9" * 400]


@pytest.mark.parametrize("path", READS)
def test_from_0_to_the_highest_accepted_day(svc, both, path):
    ok(svc.get(path, OPS, as_of=0))
    refused(svc.get(path, OPS, as_of=1), 422, "validation_failed")
    both.scan("d1", both.old, 12)
    for day in (0, 1, 11, 12):
        ok(svc.get(path, OPS, as_of=day))
    for bad in ["13", *BAD]:
        refused(svc.get(path, OPS, as_of=bad), 422, "validation_failed")
    assert svc.summary()["day"] == 12
    ok(svc.reset(fleet()), 204)
    refused(svc.get(path, OPS, as_of=1), 422, "validation_failed")


def test_the_other_checks_come_first(svc, both):                            # D23
    """Token, caller and the id of the path before it; `deployment_id` after it."""
    for path in READS:
        refused(svc.get(path, None, as_of=99), 401, "unauthenticated")
        refused(svc.get(path, "nobody", as_of="x"), 401, "unauthenticated")
        refused(svc.get(path, FEED, as_of="x"), 403, "forbidden")
    refused(svc.get("/summary", T1, as_of="x"), 403, "forbidden")
    refused(svc.get("/deployments/nope", OPS, as_of="x"), 404, "not_found")
    refused(svc.get("/deployments/d2", T1, as_of="x"), 404, "not_found")
    refused(svc.get("/deployments/d1", T1, as_of="x"), 422, "validation_failed")
    for token, d in ((OPS, "nope"), (T1, "d2")):
        refused(svc.get("/exposures", token, as_of=99, deployment_id=d), 422, "validation_failed")
        refused(svc.get("/exposures", token, as_of=0, deployment_id=d), 404, "not_found")
    for more in ({"limit": 0}, {"after": "x"}, {"ecosystem": "pip"}):
        refused(svc.get("/exposures", OPS, as_of=0, **more), 422, "validation_failed")


def test_a_team_reads_its_own_past(svc, both):                              # D29
    both.scan("d1", both.old, 1)
    both.scan("d2", both.old, 1)
    both.scan("d1", {}, 2)
    both.scan("d2", {}, 2)
    like(svc.exposures(T1, as_of=1), [{"deployment_id": "d1"}])
    like(svc.exposures(T2, as_of=1), [{"deployment_id": "d2"}])
    like(svc.deployment("d1", T1, as_of=1), {"packages": recorded(both.old)})
    ok(svc.new_token("t1-new", 3, team_id="t1"))
    refused(svc.get("/exposures", T1, as_of=1), 401, "unauthenticated")     # the caller is today's
    like(svc.exposures("t1-new", as_of=1), [{"deployment_id": "d1"}])


def test_pages_of_the_past_stand_still(svc):
    """Every row once, while the fleet of today changes between and during the pages."""
    played = Play(svc, 520, count=30, rules=False)
    played.play(12, compare=False)
    want = played.model.exposures(8)
    assert len(want) > 60
    found, after = [], {}
    while True:
        page = ok(svc.get("/exposures", OPS, as_of=8, limit=9, **after))
        found += page["exposures"]
        assert page["has_more"] == (len(found) < len(want))
        if not page["has_more"]:
            break
        after = {"after": f"{found[-1]['deployment_id']}/{found[-1]['advisory_id']}"}
        d = found[-1]["deployment_id"]
        played.scan(d, {})
    like(found, want)
    reads = together([lambda: svc.exposures(as_of=8)] * 20 + [
        lambda d=d: svc.scan(d, {}, played.day) and None for d in played.model.deployments])
    assert all(rows == found for rows in reads if rows is not None)


def test_a_kill_and_an_import_keep_every_day(svc):
    """Day by day under the model, killed and moved on the way."""
    played = Play(svc, 530, rules=False)
    for day in range(30):
        if day in (9, 20):
            kill_and_start()
            svc.reconnect()
        if day in (14, 20):
            document = ok(svc.get("/_test/export"))
            ok(svc.reset(fleet()), 204)
            ok(svc.send("POST", "/_test/import", body=document), 204)
        played.play(1)
        if day in (9, 14, 20, 29):
            played.compare_past()


def test_every_export_has_the_whole_past(svc):
    """Exports on every day of a fleet: each gives every day before it, not what an earlier
    export or import had."""
    played = Play(svc, 540, rules=False)
    for day in range(14):
        played.play(1)
        document = ok(svc.get("/_test/export"))
        if day % 3 == 2:
            ok(svc.send("POST", "/_test/import", body=document), 204)
    for step, change in enumerate([
            lambda d, day: played.scan(d, {}), lambda d, day: played.scan(d, dict(
                list(played.model.deployments[d]["running"].items())[:1])),
            lambda d, day: (ok(svc.change(d, day, criticality=1 + day % 5)),
                            played.model.change(d, day, criticality=1 + day % 5))]):
        for n in (2 * step, 2 * step + 1):              # one kind of change between two exports
            change(f"d{n}", played.day)
            played.plan()
            ok(svc.send("POST", "/_test/import", body=ok(svc.get("/_test/export"))), 204)
            played.compare_past()
