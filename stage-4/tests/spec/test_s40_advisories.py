"""Stage 4, Amendments and withdrawals, and Exploits found late: the three requests, their
records and refusals. What they do to exposures is in test_s41_moments."""
import pytest

from support import FEED, like, ok, ranges_of, refused, together
from versions import CRANE, HERON, PLAIN, WREN

FIRST = {"ranges": ranges_of([(None, "2.0.0")]), "severity": 50, "likelihood": 100,
         "published_day": 2, "exploited_day": None, "amended_day": None, "withdrawn_day": None}


@pytest.fixture
def published(svc):
    """A1 on libz below 2.0.0, severity 50, published on day 2; d1 runs 1.0.0 from day 2."""
    for version in ("1.0.0", "2.0.0"):
        ok(svc.release("libz", version, 2), 201)
    like(ok(svc.advise("A1", day=2), 201)["advisory"], {"advisory_id": "A1", **FIRST})
    ok(svc.scan("d1", {"libz": "1.0.0"}, 2))
    return svc


def shows(svc, answer, **new):
    """The answer and a later read both show the first record with `new` in it."""
    like(ok(answer)["advisory"], {"advisory_id": "A1", "ecosystem": "plain", "package": "libz",
                                  **FIRST, **new})
    like(svc.advisory("A1"), {**FIRST, **new})


def test_every_record_carries_both_days(published):                         # D48
    record = published.advisory("A1")
    assert "amended_day" in record and "withdrawn_day" in record
    got = ok(published.flag("A1", 3))["advisory"]
    assert got["amended_day"] is None and got["withdrawn_day"] is None and len(got) == len(record)


def test_either_field_or_both(published):
    """The other one stays as it was, and `amended_day` is that of the last amendment."""
    svc, other = published, ranges_of([("1.5.0", None), (None, "1.1.0")])
    shows(svc, svc.amend("A1", 4, ranges=other), ranges=other, amended_day=4)
    shows(svc, svc.amend("A1", 4, severity=100), ranges=other, severity=100, amended_day=4)
    shows(svc, svc.amend("A1", 9, ranges=FIRST["ranges"], severity=0), severity=0, amended_day=9)
    assert svc.summary()["day"] == 9


def test_the_values_it_has_already(published):                              # D40
    shows(published, published.amend("A1", 5, severity=50), amended_day=5)
    shows(published, published.amend("A1", 6, ranges=FIRST["ranges"]), amended_day=6)
    like(published.exposures(), [{"opened_day": 2}])


def test_ten_ranges_and_both_ends_of_severity(published):
    ten = ranges_of([(f"{n}.0.0", f"{n}.5.0") for n in range(10, 0, -1)])
    for day, severity in enumerate((0, 100), start=3):
        shows(published, published.amend("A1", day, ranges=ten, severity=severity), ranges=ten,
              severity=severity, amended_day=day)


def test_what_an_amendment_may_hold(published):                             # D40
    svc, before = published, published.snapshot(["d1"], ["A1"])
    for body in ({}, {"ranges": None}, {"severity": None}, {"severity": 60, "ranges": None},
                 {"severity": None, "ranges": FIRST["ranges"]}, {"likelihood": 5},
                 {"severity": 60, "likelihood": 5}, {"severity": 60, "package": "libz"},
                 {"severity": 60, "ecosystem": "plain"}, {"severity": 60, "advisory_id": "A1"},
                 {"ranges": []}, {"ranges": FIRST["ranges"] * 11}, {"severity": 101}):
        refused(svc.post("/advisories/A1/amendments", FEED, {"day": 5, **body}), 422,
                "validation_failed")
    for body in ({"day": 5, "severity": 1}, {"day": 5, "ranges": FIRST["ranges"]},
                 {"day": 5, "since": 3}, {}):
        refused(svc.post("/advisories/A1/withdrawal", FEED, body), 422, "validation_failed")
    assert svc.snapshot(["d1"], ["A1"]) == before


@pytest.mark.parametrize("ecosystem,low,high,same,foreign", [
    (PLAIN, "1.9.0", "1.10.0", ("1.0.0", "1.0.0"), "1.0.0-rc.1"),
    (WREN, "1.0.0-rc.2", "1.0.0-rc.10", ("1.0.0+a", "1.0.0+b"), "1!1.0"),
    (HERON, "1.0rc1", "1.0.post1", ("1.0", "1.0.0"), "1.0.0-rc.1+x.y"),
    (CRANE, "1.0~rc1-1", "1:0.1-1", ("1.0-1", "0:1.0-1"), "1!1.0")])
def test_ranges_in_the_advisorys_ecosystem(svc, ecosystem, low, high, same, foreign):
    """Read in its grammar and order, shown as given (D40)."""
    ok(svc.advise("E", (ecosystem, "libz"), [(None, None)]), 201)
    ok(svc.amend("E", ranges=ranges_of([(low, high)])))
    assert svc.advisory("E")["ranges"] == ranges_of([(low, high)])
    for pairs in ([(high, low)], [same], [(foreign, None)], [(None, foreign)]):
        refused(svc.amend("E", ranges=ranges_of(pairs)), 422, "validation_failed")
    assert svc.advisory("E")["ranges"] == ranges_of([(low, high)])


def test_a_withdrawal(published):
    """It exposes nothing from then on; the record keeps what it had."""
    svc = published
    ok(svc.flag("A1", 3))
    ok(svc.amend("A1", 4, severity=70))
    shows(svc, svc.withdraw("A1", 6), severity=70, exploited_day=3, amended_day=4,
          withdrawn_day=6)
    assert svc.exposures() == [] and svc.summary()["open_exposures"] == 0
    ok(svc.scan("d2", {"libz": "1.0.0"}, 7))
    assert svc.exposures() == []


def test_nothing_more_on_a_withdrawn_advisory(published):                   # D39
    """`withdrawn` before the other answers; the id stays taken; the day does not rise."""
    svc = published
    ok(svc.advise("A2", day=2), 201)
    ok(svc.flag("A2", 3))
    for a in ("A1", "A2"):
        ok(svc.withdraw(a, 5))
    before = svc.snapshot(["d1"], ["A1", "A2"])
    for a in ("A1", "A2"):
        refused(svc.amend(a, 9, severity=1), 409, "withdrawn")
        refused(svc.withdraw(a, 9), 409, "withdrawn")
        refused(svc.flag(a, 9), 409, "withdrawn")
        refused(svc.flag(a, 9, since=0), 409, "withdrawn")
        refused(svc.advise(a, day=9), 409, "already_exists")
    for answer in (svc.amend("A1", 4, severity=1), svc.withdraw("A1", 4), svc.flag("A1", 4)):
        refused(answer, 409, "stale_time")
    refused(svc.amend("A1", 9), 422, "validation_failed")
    assert svc.snapshot(["d1"], ["A1", "A2"]) == before


def test_since(published):
    """From the day of publication to the flag's own day; `exploited_day` becomes it."""
    svc = published
    for n, (day, since) in enumerate([(30, 24), (30, 2), (30, 30), (31, 30)]):
        a = f"S{n}" if n else "A1"
        if n:
            ok(svc.advise(a, day=svc.summary()["day"]), 201)
        published_on = svc.advisory(a)["published_day"]
        if since < published_on:
            refused(svc.flag(a, day, since=since), 409, "before_publication")
            assert svc.advisory(a)["exploited_day"] is None
            since = published_on
        got = ok(svc.flag(a, day, since=since))["advisory"]
        like(got, {"advisory_id": a, "exploited_day": since, "published_day": published_on})
        like(svc.advisory(a), got)
        assert svc.summary()["day"] == day


def test_since_day_0(svc):
    ok(svc.advise("A0"), 201)
    ok(svc.advise("A1"), 201)
    like(ok(svc.flag("A0", 0, since=0)), {"advisory": {"exploited_day": 0}})
    like(ok(svc.flag("A1", 7, since=0)), {"advisory": {"exploited_day": 0}})


def test_since_out_of_bounds(published):
    """0 to the flag's `day` or 422; before the publication 409; neither changes anything."""
    svc, before = published, published.snapshot(["d1"], ["A1"])
    for since in (6, -1, None, "3", 3.0, True, [3], 2 ** 70):
        refused(svc.flag("A1", 5, since=since), 422, "validation_failed")
    for since in (0, 1):
        refused(svc.flag("A1", 5, since=since), 409, "before_publication")
        refused(svc.flag("A1", 1, since=since), 409, "stale_time")
    assert svc.snapshot(["d1"], ["A1"]) == before
    ok(svc.flag("A1", 5, since=2))
    refused(svc.flag("A1", 6, since=1), 409, "already_exploited")           # D39
    refused(svc.flag("A1", 6), 409, "already_exploited")
    assert svc.advisory("A1")["exploited_day"] == 2 and svc.summary()["day"] == 5


def test_retries(published):
    """§12 for all three: the first answer again, whatever happened since."""
    svc = published
    steps = [("/advisories/A1/amendments", {"day": 3, "severity": 80}, 200),
             ("/advisories/A1/exploited", {"day": 5, "since": 3}, 200),
             ("/advisories/A1/withdrawal", {"day": 6}, 200),
             ("/advisories/A1/amendments", {"day": 7, "severity": 10}, 409),
             ("/advisories/A1/withdrawal", {"day": 7}, 409),
             ("/advisories/A9/amendments", {"day": 7, "severity": 10}, 404)]
    first = [svc.post(path, FEED, body, key=f"K{n}") for n, (path, body, _) in enumerate(steps)]
    assert [a.status_code for a in first] == [status for *_, status in steps]
    ok(svc.advise("A9", day=8), 201)
    before = svc.snapshot(["d1"], ["A1", "A9"])
    for n, (path, body, _) in enumerate(steps):
        again = svc.post(path, FEED, dict(reversed(body.items())), key=f"K{n}")
        assert (again.status_code, again.content) == (first[n].status_code, first[n].content)
        refused(svc.post(path, FEED, {**body, "day": 8}, key=f"K{n}"), 409,
                "idempotency_key_reuse")
    refused(svc.post("/advisories/A1/withdrawal", FEED, {"day": 8}, key="K0"), 409,
            "idempotency_key_reuse")
    for path in ("/advisories/A9/amendments", "/advisories/A9/withdrawal"):
        body = {"day": 8, "severity": 1} if "amend" in path else {"day": 8}
        for key in ("", "x" * 1000):
            refused(svc.post(path, FEED, body, key=key), 422, "validation_failed")
        refused(svc.send("POST", path, token=FEED, body=body), 422, "validation_failed")
    assert svc.snapshot(["d1"], ["A1", "A9"]) == before


def test_rivals(published):
    svc = published
    same = together([lambda: svc.amend("A1", 3, key="one", severity=90)] * 50)
    assert len({(a.status_code, a.content) for a in same}) == 1
    many = together([lambda n=n: svc.amend("A1", 3, severity=n) for n in range(50)])
    for n, answer in enumerate(many):
        like(ok(answer)["advisory"], {"severity": n, "amended_day": 3})
    codes = [a.status_code for a in together([lambda: svc.withdraw("A1", 3)] * 50)]
    assert sorted(codes) == [200] + [409] * 49
