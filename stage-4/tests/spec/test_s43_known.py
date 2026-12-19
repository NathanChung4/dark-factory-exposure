"""Stage 4, Reading what was known: a day as the service knew it at the end of a later one."""
import json
import random

import pytest

from model import Both, Play
from support import (FEED, OPS, SCANNER, deployment, fleet, kill_and_start, like, ok, refused,
                     team_token, together)
from test_s33_as_of import BAD, shown
from test_s41_moments import tight
from versions import WREN

T1, T2 = team_token("t1"), team_token("t2")
LIBZ = (WREN, "libz")
OLD, NEW = {LIBZ: "1.0.0"}, {LIBZ: "2.0.0"}


@pytest.fixture
def both(svc):
    """libz 1.0.0 and 2.0.0 and A1 below 2.0.0, all on day 0; d1 (t1) and d2 (t2)."""
    both = Both(svc, [deployment("d1", "t1", 2), deployment("d2", "t2", 3)])
    for version in ("1.0.0", "2.0.0"):
        both.release(LIBZ, version)
    both.advise("A1", LIBZ, [(None, "2.0.0")], 90)
    return both


def reads(svc, model, **when):
    """Everything shown, without the records of deployments, which take no `known`."""
    return {what: rows for what, rows in shown(svc, model, **when).items()
            if "records" not in what}


@pytest.mark.parametrize("seed", range(4300, 4303))
def test_every_day_as_it_was_known_at_the_end_of_every_day(svc, seed):
    """Just before the first request of a later day, every day up to then is read; then, after
    more days, kills and moves, `known` must give the same answers word for word. Days without
    a request are known like the one before them."""
    played = Play(svc, seed, count=8, rules=False)
    kept = {}
    for step in range(13):
        played.play(1, compare=False)
        today = played.day - 1
        for as_of, answer in enumerate(together(
                [lambda day=day: reads(svc, played.model, as_of=day)
                 for day in range(today + 1)], width=8)):
            kept[as_of, today] = answer
        if step % 4 == 3:                                # the next request skips two days
            for known in (today + 1, today + 2):
                kept.update({(as_of, known): kept[as_of, today] for as_of in range(today + 1)})
            played.day += 2

    def as_before(pairs):
        answers = together([lambda p=p: reads(svc, played.model, as_of=p[0], known=p[1])
                            for p in pairs], width=8)
        for (as_of, known), now in zip(pairs, answers):
            for what, was in kept[as_of, known].items():
                if what == "summary":
                    was = {**was, "day": as_of}
                assert now[what] == was, f"{what} of day {as_of} as known on day {known}"
    highest = played.model.day
    every = [pair for pair in sorted(kept) if pair[1] <= highest]
    assert len(every) > 120
    as_before(every)
    changed = [p for p in every if p[1] < highest and kept[p] != kept[p[0], highest]]
    assert len(changed) > 20, "hardly anything was learned late: nothing is tested"
    kill_and_start()
    svc.reconnect()
    as_before(every[::3])
    document = ok(svc.get("/_test/export"))
    ok(svc.reset(fleet()), 204)
    ok(svc.send("POST", "/_test/import", raw=json.dumps(document, sort_keys=True)), 204)
    as_before(every[1::3])
    played.play(2, compare=False)
    kill_and_start()
    svc.reconnect()
    as_before(every[2::3])


@pytest.mark.parametrize("seed", range(4310, 4313))
def test_days_after_the_last_request_known(svc, seed):
    """Against the model, with gaps between the days: `as_of` may lie after the last request
    that counts (D44)."""
    played = Play(svc, seed, count=6, rules=False)
    for _ in range(8):
        played.play(1, compare=False)
        played.day += played.rng.choice([0, 0, 1, 6])
    for known in range(played.model.day + 1):
        played.compare_past(range(known + 1), known=known)


def every_summary(both):
    """The summary of now and of every pair of days, all asked for at the same time."""
    svc, model = both.svc, both.model
    asked = [{}] + [{"as_of": day, **more} for day in range(model.day + 1)
                    for more in ({}, *({"known": k} for k in range(day, model.day + 1)))]
    for when, answer in zip(asked, together([lambda w=w: svc.summary(**w) for w in asked])):
        want = model.summary(when.get("as_of"), when.get("known"))
        assert {k: answer[k] for k in want} == want, when


def test_no_summary_outlives_a_change(both):
    """Every summary is read before and after each change, so none may be repeated once a
    change has altered its day: one of that day, a late scan, or a flag of earlier days."""
    for change in (
            lambda: both.scan("d1", OLD, 1), lambda: both.scan("d2", OLD, 1),
            lambda: both.scan("d1", NEW, 6), lambda: both.scan("d1", OLD, 6),
            lambda: both.scan("d2", NEW, 3), lambda: both.scan("d1", NEW, 2),
            lambda: both.scan("d2", OLD, 5), lambda: both.flag("A1", 8, since=4),
            lambda: both.advise("A2", LIBZ, [(None, "2.0.0")], 70),
            lambda: both.amend("A1", 8, severity=40), lambda: both.change("d2", 8, criticality=5),
            lambda: both.accept("d2", "A2", 9, 8), lambda: both.scan("d1", OLD, 7),
            lambda: both.flag("A2", 9), lambda: both.amend("A2", 9, [("2.0.0", None)]),
            lambda: both.plan(5), lambda: both.scan("d1", NEW, 10),
            lambda: both.withdraw("A1", 10), lambda: both.release(LIBZ, "3.0.0", day=12),
            lambda: both.yank(LIBZ, "3.0.0", 12), lambda: both.scan("d2", NEW, 11)):
        every_summary(both)
        change()
        every_summary(both)
    days = both.model.day
    ok(both.svc.reset(fleet()), 204)                 # nor a reset
    for day in (0, None):
        answer = both.svc.summary(**({} if day is None else {"as_of": day}))
        assert (answer["day"], answer["open_exposures"], answer["risk"]) == (0, 0, 0)
    assert days == 12


@pytest.mark.parametrize("seed", range(4320, 4326))
def test_summaries_after_every_random_change(both, seed):
    tight(both, random.Random(seed), 60, (0, 0, 0, 0, 0, 1, 2), lambda: every_summary(both))


def test_a_late_scan_was_not_known(both):
    svc = both.svc
    both.scan("d2", OLD, 2)
    both.plan(0, day=10)
    both.scan("d1", OLD, 4)                              # accepted on day 10
    both.plan(0, day=12)
    both.scan("d1", NEW, 9)                              # accepted on day 12
    for as_of, known, opened in ((4, None, 4), (4, 12, 4), (4, 10, 4), (4, 11, 4), (4, 9, None),
                                 (4, 4, None), (9, None, None), (9, 12, None), (9, 11, 4),
                                 (9, 10, 4), (9, 9, None), (3, 12, None)):
        rows = svc.exposures(as_of=as_of, deployment_id="d1",
                             **({} if known is None else {"known": known}))
        assert [e["opened_day"] for e in rows] == ([] if opened is None else [opened])
    both.compare(past=True)


def test_everything_learned_later(both):
    """A flag with `since`, an amendment, a withdrawal, an acceptance and a change: before the
    cut each counts, after it none does."""
    svc = both.svc
    both.scan("d1", OLD, 1)
    both.flag("A1", 8, since=3)
    both.amend("A1", 10, severity=40)
    both.change("d1", 11, criticality=5)
    both.accept("d1", "A1", 40, 12)
    both.withdraw("A1", 14)
    both.plan(0, day=15)
    for as_of, known, exploited, risk in (
            (5, 7, False, 180), (5, 8, True, 1800), (5, 15, True, 1800), (2, 15, False, 180),
            (9, 9, True, 9000), (10, 10, True, 800), (11, 11, True, 2000), (11, 15, True, 2000),
            (12, 12, True, 0), (13, 15, True, 0), (6, 7, False, 180)):
        like(svc.exposures(as_of=as_of, known=known), [{"exploited": exploited}])
        assert svc.summary(as_of=as_of, known=known)["risk"] == risk, (as_of, known)
    for known in (14, 15):
        assert svc.exposures(as_of=14, known=known) == []
    both.compare(past=True)


@pytest.mark.parametrize("kind", ["release", "yank", "freeze", "token", "change", "plan", "flag",
                                  "scan", "advise", "amend", "withdraw", "accept"])
def test_any_request_of_a_later_day_ends_it(both, kind):
    """The first accepted one with a higher day: the late scan after it was not known."""
    svc = both.svc
    both.scan("d2", OLD, 5)
    both.advise("A2", LIBZ, [("9.0.0", None)], day=5)
    if kind == "token":
        ok(svc.new_token("fresh", 7, role="feed", key="T"))
        both.model.moment(7)
    else:
        {"release": lambda: both.release(LIBZ, "3.0.0", day=7),
         "yank": lambda: both.yank(LIBZ, "2.0.0", 7), "plan": lambda: both.plan(0, day=7),
         "freeze": lambda: both.freeze("d1", 9, 9, 7), "scan": lambda: both.scan("d2", OLD, 7),
         "change": lambda: both.change("d1", 7, criticality=2),
         "flag": lambda: both.flag("A2", 7), "amend": lambda: both.amend("A2", 7, severity=1),
         "advise": lambda: both.advise("A3", LIBZ, [("9.0.0", None)], day=7),
         "withdraw": lambda: both.withdraw("A2", 7),
         "accept": lambda: both.accept("d2", "A1", 7, 7)}[kind]()
    both.scan("d1", OLD, 4)
    for known, want in ((5, ["d2"]), (6, ["d2"]), (7, ["d1", "d2"])):
        assert [e["deployment_id"] for e in svc.exposures(as_of=5, known=known)] == want
    both.compare(past=True)


def test_a_refused_request_ends_nothing(both):
    """Nor does a retry, or a read: only an accepted request of a later day counts."""
    svc = both.svc
    both.scan("d2", OLD, 5)
    sent = {"day": 5, "criticality": 4}
    first = svc.post("/deployments/d2/changes", OPS, sent, key="C")
    both.model.change("d2", 5, criticality=4)
    refused(svc.scan("d1", {LIBZ: "7.0.0"}, 9), 409, "unknown_release")
    refused(svc.accept("d1", "A1", 20, 9), 409, "not_exposed")
    refused(svc.post("/plans", OPS, {"day": 9, "slots": -1}), 422, "validation_failed")
    refused(svc.flag("nope", 9), 404, "not_found")
    both.scan("d1", OLD, 4)                              # still known on day 5
    both.plan(0, day=8)
    assert svc.post("/deployments/d2/changes", OPS, sent, key="C").content == first.content
    both.scan("d1", NEW, 6)
    assert len(svc.exposures(as_of=5, known=5)) == 2
    both.compare(past=True)


# --- the parameter -----------------------------------------------------------------------

@pytest.mark.parametrize("path", ["/exposures", "/summary"])
def test_from_as_of_to_the_highest_day(both, path):
    svc = both.svc
    ok(svc.get(path, OPS, as_of=0, known=0))
    both.scan("d1", OLD, 12)
    for as_of, known in ((0, 0), (0, 12), (5, 5), (5, 6), (11, 12), (12, 12)):
        ok(svc.get(path, OPS, as_of=as_of, known=known))
    for as_of, known in ((5, 4), (5, 0), (12, 11), (0, 13), (12, 13), *((0, b) for b in BAD)):
        refused(svc.get(path, OPS, as_of=as_of, known=known), 422, "validation_failed")
    for known in (0, 5, 12, 13, "", "x"):                # never without `as_of`
        refused(svc.get(path, OPS, known=known), 422, "validation_failed")
    for as_of in (13, "", "x", -1):
        refused(svc.get(path, OPS, as_of=as_of, known=12), 422, "validation_failed")


def test_the_other_checks_come_first(both):                                 # D23
    svc = both.svc
    both.scan("d1", OLD, 3)
    for path in ("/exposures", "/summary"):
        refused(svc.get(path, None, as_of=0, known=99), 401, "unauthenticated")
        refused(svc.get(path, SCANNER, known="x"), 403, "forbidden")
    refused(svc.get("/summary", T1, as_of=0, known=99), 403, "forbidden")
    for token, d in ((OPS, "nope"), (T1, "d2")):
        refused(svc.get("/exposures", token, as_of=0, known=9, deployment_id=d), 422,
                "validation_failed")
        refused(svc.get("/exposures", token, as_of=0, known=2, deployment_id=d), 404, "not_found")
    for more in ({"limit": 0}, {"after": "x"}, {"ecosystem": "pip"}):
        refused(svc.get("/exposures", OPS, as_of=0, known=0, **more), 422, "validation_failed")


def test_the_highest_day_known_is_as_of_alone(both):                        # D44
    """Also while that day goes on."""
    svc = both.svc
    for step in (lambda: both.scan("d1", OLD, 6), lambda: both.scan("d2", OLD, 2),
                 lambda: both.flag("A1", 9, since=4), lambda: both.scan("d2", NEW, 1),
                 lambda: both.accept("d1", "A1", 9, 9)):
        step()
        for day in range(both.model.day + 1):
            when = {"as_of": day, "known": both.model.day}
            assert svc.exposures(**when) == svc.exposures(as_of=day)
            assert svc.summary(**when) == svc.summary(as_of=day)
    assert svc.summary(as_of=4, known=9)["day"] == 4


def test_a_deployment_takes_no_known(both):                                 # D44
    """It is like any other parameter that is not named there."""
    svc = both.svc
    both.scan("d1", OLD, 3)
    want = svc.get("/deployments/d1", OPS, as_of=2).content
    for known in (2, 99, "x"):
        answer = svc.get("/deployments/d1", OPS, as_of=2, known=known)
        ok(answer)
        assert answer.content == want


def test_a_team_reads_what_was_known_of_its_own(both):
    svc = both.svc
    for d in ("d1", "d2"):
        both.scan(d, OLD, 1)
    both.plan(0, day=5)
    for d in ("d1", "d2"):
        both.scan(d, NEW, 2)
    for token, d in ((T1, "d1"), (T2, "d2")):
        like(svc.exposures(token, as_of=3, known=4), [{"deployment_id": d, "opened_day": 1}])
        assert svc.exposures(token, as_of=3, known=5) == svc.exposures(token, as_of=3) == []
    ok(svc.new_token("t1-new", 6, team_id="t1"))
    refused(svc.get("/exposures", T1, as_of=3, known=4), 401, "unauthenticated")
    like(svc.exposures("t1-new", as_of=3, known=4), [{"deployment_id": "d1"}])
    refused(svc.get("/exposures", FEED, as_of=3, known=4), 403, "forbidden")


def test_pages_of_what_was_known(svc):
    """Every row once, while late scans change the day itself between the pages."""
    played = Play(svc, 4320, count=30, rules=False)
    played.play(10, compare=False)
    known = played.model.day
    played.day += 1
    ok(svc.plan(played.day, 0), 201)
    played.model.moment(played.day)
    want = played.model.exposures(6, known)
    assert len(want) > 60
    found, after = [], {}
    while True:
        page = ok(svc.get("/exposures", OPS, as_of=6, known=known, limit=9, **after))
        found += page["exposures"]
        assert page["has_more"] == (len(found) < len(want))
        if not page["has_more"]:
            break
        after = {"after": f"{found[-1]['deployment_id']}/{found[-1]['advisory_id']}"}
        played.scan(found[-1]["deployment_id"], {}, 5)
    like(found, want)
    assert svc.exposures(as_of=6) != found
    reads_now = together([lambda: svc.exposures(as_of=6, known=known)] * 20 + [
        lambda d=d: svc.scan(d, {}, 6) and None for d in played.model.deployments])
    assert all(rows == found for rows in reads_now if rows is not None)
