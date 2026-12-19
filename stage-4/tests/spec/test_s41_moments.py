"""Stage 4, Exposures over time: what holds at each moment, from which day, and until when it
must be fixed. The chosen histories name their answers; the random ones are held to the model."""
import random

import pytest

from model import Both, Play
from support import deployment, fleet, kill_and_start, like, ok, recorded
from versions import PLAIN, WREN

LIBZ = (WREN, "libz")


@pytest.fixture
def both(svc):
    """libz 1.0.0, 1.5.0 and 2.0.0; A1 on libz below 2.0.0 with 30 days to fix; d1 of t1 and
    d2 of t2, not scanned."""
    both = Both(svc, [deployment("d1", "t1", 2), deployment("d2", "t2", 3)])
    for version in ("1.0.0", "1.5.0", "2.0.0"):
        both.release(LIBZ, version)
    both.advise("A1", LIBZ, [(None, "2.0.0")], 70)
    return both


def runs(version):
    return {LIBZ: version} if version else {}


def move(svc):
    """Export, reset, import."""
    document = ok(svc.get("/_test/export"))
    ok(svc.reset(fleet()), 204)
    ok(svc.send("POST", "/_test/import", body=document), 204)


def opened(both, want, d="d1", a="A1"):
    """`want`: {day: the `opened_day` shown for it, None for no exposure}; then everything,
    on every day as known on every later one, against the model."""
    for day, first in want.items():
        rows = [e for e in both.svc.exposures(as_of=day)
                if (e["deployment_id"], e["advisory_id"]) == (d, a)]
        assert [e["opened_day"] for e in rows] == ([] if first is None else [first]), day
    both.compare(past=True)


def test_an_amendment_opens_and_closes(both):
    both.scan("d1", runs("1.5.0"), 1)
    both.scan("d2", runs("2.0.0"), 1)
    both.amend("A1", 3, [(None, "1.5.0")])               # d1 is out
    both.amend("A1", 6, [("1.5.0", None)])               # both are in
    both.amend("A1", 8, [("2.0.0", None)])               # d1 is out again
    opened(both, {0: None, 1: 1, 2: 1, 3: None, 5: None, 6: 6, 7: 6, 8: None})
    opened(both, {5: None, 6: 6, 8: 6}, "d2")


def test_an_amendment_that_still_covers(both):                              # D42
    """The exposure stays the same one, though every range is another."""
    both.scan("d1", runs("1.5.0"), 1)
    both.amend("A1", 4, [("1.5.0", "1.6.0")])
    both.amend("A1", 5, severity=90)
    both.amend("A1", 6, [(None, None)], severity=40)
    opened(both, {3: 1, 4: 1, 5: 1, 6: 1})


def test_closed_and_opened_again_by_amendments_of_one_day(both):
    both.scan("d1", runs("1.0.0"), 1)
    both.amend("A1", 5, [("2.0.0", None)])
    both.amend("A1", 5, [(None, "2.0.0")])
    opened(both, {4: 1, 5: 5})


def test_a_withdrawal_closes_for_good(both):
    both.scan("d1", runs("1.0.0"), 1)
    both.withdraw("A1", 4)
    both.scan("d2", runs("1.0.0"), 6)
    both.scan("d2", runs("1.0.0"), 2)                    # late, before the withdrawal
    opened(both, {0: None, 1: 1, 3: 1, 4: None, 6: None})
    opened(both, {1: None, 2: 2, 3: 2, 4: None, 6: None}, "d2")


def test_opened_and_withdrawn_on_one_day(both):
    both.advise("A2", LIBZ, [(None, None)], day=3)
    both.scan("d1", runs("1.0.0"), 3)
    both.withdraw("A2", 3)
    both.scan("d2", runs("1.0.0"), 5)
    for d in ("d1", "d2"):
        opened(both, {2: None, 3: None, 5: None}, d, "A2")


# --- late scans --------------------------------------------------------------------------

def test_a_late_scan_between_two_others(both):
    """It splits one exposure in two, and what the later scan says still holds after it."""
    both.scan("d1", runs("1.0.0"), 2)
    both.scan("d1", runs("1.5.0"), 12)
    opened(both, {2: 2, 12: 2})
    both.scan("d1", runs("2.0.0"), 7)
    opened(both, {1: None, 2: 2, 6: 2, 7: None, 11: None, 12: 12})


def test_a_late_scan_joins_two(both):
    """d1 ran the old version all along: the exposure is the one opened on day 2."""
    both.scan("d1", runs("1.0.0"), 2)
    both.scan("d1", runs("2.0.0"), 6)
    both.scan("d1", runs("1.0.0"), 12)
    opened(both, {5: 2, 6: None, 11: None, 12: 12})
    both.scan("d1", runs("1.0.0"), 6)                    # comes after the first one of day 6
    opened(both, {5: 2, 6: 6, 11: 6, 12: 6})


def test_a_late_scan_before_the_first(both):
    both.scan("d1", runs("1.0.0"), 10)
    both.scan("d1", runs("1.5.0"), 4)
    opened(both, {3: None, 4: 4, 9: 4, 10: 4})


def test_a_late_scan_before_the_publication(both):
    """The advisory covers nothing before it: the exposure opens on its day."""
    both.advise("A2", LIBZ, [(None, "2.0.0")], day=9)
    both.scan("d1", runs("1.0.0"), 3)
    opened(both, {3: None, 8: None, 9: 9}, a="A2")
    opened(both, {2: None, 3: 3, 9: 3})


def test_a_late_scan_under_the_ranges_of_its_day(both):
    both.amend("A1", 5, [("2.0.0", None)])
    both.amend("A1", 8, [(None, "2.0.0")])
    both.scan("d1", runs("1.0.0"), 2)
    opened(both, {1: None, 2: 2, 4: 2, 5: None, 7: None, 8: 8})
    both.scan("d2", runs("2.0.0"), 2)
    opened(both, {2: None, 5: 5, 7: 5, 8: None}, "d2")


def test_a_late_scan_comes_after_every_request_of_its_day(both):            # D42
    """The amendment of day 5 closes what d1 ran, and the late scan of day 5 opens it again.
    Put before the amendment, that scan would have left the exposure of day 3 open."""
    both.scan("d1", runs("1.0.0"), 3)
    both.scan("d2", runs("1.0.0"), 3)
    both.amend("A1", 5, [("1.5.0", "2.0.0")])
    both.scan("d2", runs("1.5.0"), 5)
    both.plan(0, day=9)
    both.scan("d1", runs("1.5.0"), 5)
    for d in ("d1", "d2"):
        opened(both, {4: 3, 5: 5, 9: 5}, d)
    both.scan("d1", runs("1.5.0"), 4)                    # now the amendment finds it covered
    opened(both, {3: 3, 4: 3, 5: 3, 9: 3})


@pytest.mark.parametrize("order,want", [
    ("no", 5), ("on", None), ("non", None), ("ono", 5), ("nono", 5), ("oo", 3), ("o", 3),
    ("oono", 5), ("nno", 5), ("onoo", 5), ("ooon", None)])
def test_every_scan_of_a_day_counts(both, order, want):
    """d1 runs the old version from day 3. Then scans of day 5, old or new, in this order: the
    exposure is the first one unless one of them closed it. Sent on the day, or late."""
    for d in ("d1", "d2"):
        both.scan(d, runs("1.0.0"), 3)
    for letter in order:
        both.scan("d1", runs({"o": "1.0.0", "n": "2.0.0"}[letter]), 5)
    both.release(LIBZ, "3.0.0", day=11)
    for letter in order:
        both.scan("d2", runs({"o": "1.0.0", "n": "2.0.0"}[letter]), 5)
    for d in ("d1", "d2"):
        opened(both, {4: 3, 5: want, 11: want}, d)


def test_a_late_scan_keeps_the_order_of_a_later_day(both):
    """Day 5 has an amendment and then a scan, which close the exposure and open it again.
    What a late scan of day 4 says must not turn the two around, nor after an import."""
    for d in ("d1", "d2"):
        both.scan(d, runs("1.0.0"), 3)
    both.amend("A1", 5, [("1.5.0", "2.0.0")])
    for d in ("d1", "d2"):
        both.scan(d, runs("1.5.0"), 5)
    both.plan(0, day=9)
    both.scan("d1", runs("1.0.0"), 4)
    move(both.svc)
    both.scan("d2", runs("1.0.0"), 4)
    for d in ("d1", "d2"):
        opened(both, {3: 3, 4: 3, 5: 5, 9: 5}, d)


def test_a_late_scan_after_those_of_its_day_before_those_of_the_next(both):
    for day, version in ((4, "1.0.0"), (5, "2.0.0"), (6, "1.0.0")):
        both.scan("d1", runs(version), day)
    both.scan("d1", runs("2.0.0"), 4)
    opened(both, {3: None, 4: None, 5: None, 6: 6})
    both.scan("d1", runs("1.0.0"), 5)
    opened(both, {4: None, 5: 5, 6: 5})


# --- fix-by days -------------------------------------------------------------------------

def test_fix_by_follows_the_severity_of_the_day_read(both):
    """d1 is exposed from day 1. The days of §9: 90 gives 7, 70 gives 30, 40 gives 90, 0 gives
    180; `overdue` and the weight go with them, on past days as of those days (D43)."""
    both.scan("d1", runs("1.0.0"), 1)
    both.amend("A1", 10, severity=90)
    both.amend("A1", 12, severity=39)
    both.amend("A1", 13, severity=69)
    both.amend("A1", 13, severity=100)
    for day, severity, fix_by in ((1, 70, 31), (9, 70, 31), (10, 90, 8), (11, 90, 8),
                                  (12, 39, 181), (13, 100, 8)):
        like(both.svc.exposures(as_of=day), [{"opened_day": 1, "fix_by": fix_by,
                                              "overdue": day > fix_by}])
        assert both.svc.summary(as_of=day)["risk"] == 2 * severity * (5 if day > fix_by else 1)
    both.compare(past=True)


def test_fix_by_moves_across_today(both):
    """The same exposure, overdue on one day and not on the next, with no scan between."""
    both.scan("d1", runs("1.0.0"), 1)
    both.plan(0, day=20)
    for day, severity, late in ((20, 70, False), (20, 90, True), (21, 89, False), (32, 89, True),
                                (32, 69, False), (33, 100, True)):
        both.amend("A1", day, severity=severity)
        like(both.svc.exposures(), [{"opened_day": 1, "overdue": late}])
        assert both.svc.summary()["overdue"] == late
    both.compare(past=True)


def test_the_last_day_is_not_overdue(both):
    both.scan("d1", runs("1.0.0"), 3)
    both.amend("A1", 5, severity=90)
    for day, late in ((10, False), (11, True)):
        both.plan(0, day=day)
        like(both.svc.exposures(), [{"fix_by": 10, "overdue": late}])
    both.compare(past=True)


def test_exploited_since_earlier_days(both):
    """The flag of day 30 is seen on every day from 24 on, and by the risk of those days."""
    both.scan("d1", runs("1.0.0"), 20)
    both.flag("A1", 30, since=24)
    for day in (20, 23, 24, 29, 30):
        like(both.svc.exposures(as_of=day), [{"exploited": day >= 24}])
        like(both.svc.summary(as_of=day), {"exploited_open": int(day >= 24),
                                           "risk": 140 * (10 if day >= 24 else 1)})
    both.compare(past=True)


# --- random histories --------------------------------------------------------------------

def tight(both, rng, events, gaps=(0, 0, 0, 0, 1, 1, 2, 4), after=lambda: None):
    """Few versions, packages and deployments and many events, so that they meet at the same
    moments: scans on the day and late, amendments, withdrawals, flags and acceptances. `after`
    is called after each."""
    model = both.model
    pool = [LIBZ, (PLAIN, "libz")]
    texts = {p: ("1.0.0", "2.0.0", "3.0.0") for p in pool}
    for p in pool:
        for version in texts[p][:3]:
            if model.released(p, version) is None:
                both.release(p, version)
    number = 1

    def pairs():
        low, high = rng.choice([(None, "2.0.0"), ("2.0.0", None), ("2.0.0", "3.0.0"),
                                (None, None), ("1.0.0", "2.0.0"), ("3.0.0", None)])
        return [(low, high)]
    for n in range(events):
        if n % 50 == 49:                     # moved, then killed, in the middle of its days
            move(both.svc)
        elif n % 50 == 24:
            kill_and_start()
            both.svc.reconnect()
        day = model.day + rng.choice(gaps)
        kind = rng.choice(["scan"] * 4 + ["late"] * 4 + ["amend"] * 3 + ["advise", "flag",
                                                                         "withdraw", "accept"])
        standing = [a for a, about in model.advisories.items() if about["withdrawn_day"] is None]
        d = rng.choice(list(model.deployments))
        if kind in ("scan", "late"):
            running = {p: rng.choice(texts[p]) for p in pool if rng.random() < 0.8}
            both.scan(d, running, day if kind == "scan" else
                      max(0, model.day - rng.randint(0, 14)))
        elif kind == "advise" or len(standing) < 3:
            number += 1
            both.advise(f"A{number}", rng.choice(pool), pairs(), rng.choice([39, 69, 70, 90]),
                        day=day)
        elif kind == "amend":
            severity = {"severity": rng.choice([39, 69, 70, 90])} if rng.random() < 0.4 else {}
            both.amend(rng.choice(standing), day,
                       pairs() if not severity or rng.random() < 0.5 else None, **severity)
        elif kind == "withdraw" and rng.random() < 0.5:
            both.withdraw(rng.choice(standing), day)
        elif kind == "flag":
            a = rng.choice(standing)
            if model.advisories[a]["exploited_day"] is None:
                first = model.advisories[a]["published_day"]
                both.flag(a, day, **({"since": rng.randint(first, day)} if rng.random() < 0.7
                                     else {}))
        elif kind == "accept" and model.open:
            d, a = rng.choice(sorted(model.open))
            both.accept(d, a, day + rng.choice([0, 1, 3, 9]), day)
        like(both.svc.exposures(), model.exposures())
        after()


@pytest.mark.parametrize("seed", range(4100, 4112))
def test_random_moments(both, seed):
    """Every answer after every event; every day as known on every later one at the end."""
    tight(both, random.Random(seed), 150)
    for d in both.model.deployments:
        like(both.svc.deployment(d), both.model.record(d))
    for a in both.model.advisories:
        like(both.svc.advisory(a), both.model.advisory(a))
    both.compare(past=True)


@pytest.mark.parametrize("seed", range(4200, 4204))
def test_random_fleets(svc, seed):
    """Days of a larger fleet, in four ecosystems and with requirements and plans."""
    played = Play(svc, seed, rules=False)
    played.play(30)
    played.compare_records()
    played.compare_past()


def test_the_package_and_via_after_a_late_scan(both):
    """What ran on those days brings it in: the version, `via` and the record follow."""
    api = (WREN, "api")
    both.release(api, "1.0.0", ("libz", None, None), day=3)
    both.scan("d1", runs("1.0.0"), 1)
    both.scan("d1", {}, 9)
    both.scan("d1", {LIBZ: "1.5.0+x", api: "1.0.0"}, 5)
    for day, (version, via) in {1: ("1.0.0", "libz"), 4: ("1.0.0", "libz"),
                                5: ("1.5.0+x", "api"), 8: ("1.5.0+x", "api")}.items():
        like(both.svc.exposures(as_of=day), [{"opened_day": 1, "version": version, "via": [via]}])
    like(both.svc.deployment("d1", as_of=6), {
        "packages": recorded({LIBZ: "1.5.0+x", api: "1.0.0"}), "last_scan_day": 5})
    both.compare(past=True)
