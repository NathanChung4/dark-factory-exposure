"""§3, §4, §6 to §8, §10: every field of every body, versions, names and days."""
import json

import pytest

from support import (FEED, OPS, SCANNER, advisory, like, ok, packages, ranges_of, recorded,
                     refused)

BODIES = {
    "releases": ("/releases", FEED, {"package": "new", "version": "1.0.0", "day": 5}, 201),
    "advisories": ("/advisories", FEED, advisory("A7", day=5), 201),
    "exploited": ("/advisories/A1/exploited", FEED, {"day": 5}, 200),
    "scans": ("/deployments/d1/scans", SCANNER,
              {"day": 5, "packages": [{"package": "libz", "version": "1.0.0"}]}, 200),
    "changes": ("/deployments/d1/changes", OPS, {"day": 5, "criticality": 5, "windows": [1]}, 200),
    "plans": ("/plans", OPS, {"day": 5, "slots": 3}, 201),
    "yanks": ("/yanks", FEED, {"package": "libz", "version": "1.0.0", "day": 5}, 200),
    "freezes": ("/freezes", OPS, {"deployment_id": "d1", "from": 50, "until": 60, "day": 5}, 201),
    "acceptances": ("/acceptances", OPS, {"deployment_id": "d3", "advisory_id": "A1", "until": 60,
                                          "day": 5}, 201),
    "amendments": ("/advisories/A1/amendments", FEED, {
        "day": 5, "ranges": ranges_of([("1.0.0", "2.0.0")]), "severity": 60}, 200),
    "withdrawal": ("/advisories/A1/withdrawal", FEED, {"day": 5}, 200),
}
NOT_STRING = [None, 1, True, [], {}]
NOT_VERSION = NOT_STRING + ["", "1", "1.0", "1.0.0.0", "01.0.0", "1.00.0", "1.0.00", "v1.0.0",
                            "1.0.0-rc1", "1.0.0+b", " 1.0.0", "1.0.0 ", "1.0.0\n", "1..0", "1.0.",
                            "-1.0.0", "+1.0.0", "1.0.x", "1,0,0", "1000000000.0.0",
                            "0.1000000000.0", "0.0.1000000000", "0.0.0000000001",
                            "\u0661.0.0", "\uff11.0.0", "1e1.0.0"]
NOT_NAME = NOT_STRING + ["", "-a", "A", "a_b", "a.b", "a b", "a\n", "a" * 65, "é"]
NOT_ECOSYSTEM = NOT_STRING + ["", "pip", "Plain", "WREN", "heron ", " crane", "plain\n"]   # D14
NOT_ID = NOT_STRING + ["", "a b", "a/b", "a" * 65, "é", "a\n"]


def not_integer(low, high=None):
    out = [None, True, False, "3", 3.0, 3.5, [], {}, low - 1]
    return out + ([high + 1] if high is not None else [])


R1 = {"introduced": "1.0.0", "fixed": "2.0.0"}
NEED = {"package": "libz", "range": R1}
FIELDS = {
    "releases": {"ecosystem": NOT_ECOSYSTEM, "package": NOT_NAME, "version": NOT_VERSION,
                 "day": not_integer(0),
                 "requires": [None, 1, "x", True, {}, [None], ["libz"], [[]], [{}]]          # D24
                 + [[edit] for edit in (
                     {"package": "libz"}, {"range": R1}, {**NEED, "extra": 1},
                     {**NEED, "ecosystem": "plain"}, {**NEED, "Package": "libz"},
                     {**NEED, "range": None}, {**NEED, "range": []}, {**NEED, "range": [R1]},
                     {**NEED, "range": "1.0.0"}, {**NEED, "range": {}},
                     {**NEED, "range": {"introduced": "1.0.0"}},
                     {**NEED, "range": {"fixed": "1.0.0"}}, {**NEED, "range": {**R1, "extra": 1}},
                     {**NEED, "range": {"introduced": "1.0.0", "fixed": "1.0.0"}},
                     {**NEED, "range": {"introduced": "1.10.0", "fixed": "1.9.0"}})]
                 + [[{**NEED, "package": n}] for n in [*NOT_NAME, "new"]]
                 + [[NEED, NEED], [NEED, {**NEED, "range": {**R1, "fixed": None}}]]
                 + [[{**NEED, "package": f"lib{n}"} for n in range(11)]]
                 + [[{**NEED, "range": {**R1, end: v}}] for end in R1
                    for v in NOT_VERSION if v is not None]},
    "advisories": {
        "advisory_id": NOT_ID, "ecosystem": NOT_ECOSYSTEM, "package": NOT_NAME,
        "severity": not_integer(0, 100),
        "likelihood": not_integer(0, 1000), "day": not_integer(0),
        "ranges": [None, 1, "x", {}, [], [R1] * 11, [None], ["1.0.0"], [[]], [{}],
                   [{"introduced": "1.0.0"}], [{"fixed": "1.0.0"}], [{**R1, "extra": 1}],
                   [{"introduced": "1.0.0", "fixed": "1.0.0"}],
                   [{"introduced": "1.10.0", "fixed": "1.9.0"}], [R1, {**R1, "fixed": "0.1.0"}]]
                  + [[{**R1, "introduced": v}] for v in NOT_VERSION if v is not None]
                  + [[{**R1, "fixed": v}] for v in NOT_VERSION if v is not None]},
    "exploited": {"day": not_integer(0), "since": not_integer(0, 5)},                  # D40
    "scans": {
        "day": not_integer(0),
        "packages": [None, 1, "x", {}, [None], ["libz"], [[]], [{}], [{"package": "libz"}],
                     [{"version": "1.0.0"}],
                     [{"package": "libz", "version": "1.0.0", "extra": 1}],
                     packages({"libz": "1.0.0"}) * 2,
                     [{"package": "libz", "version": "1.0.0"},
                      {"package": "libz", "version": "9.9.9"}]]
                    + [packages({"libz": "1.0.0", ("plain", "libz"): "1.0.0"})]           # D14
                    + [[{"ecosystem": e, "package": "libz", "version": "1.0.0"}]
                       for e in NOT_ECOSYSTEM]
                    + [[{"package": n, "version": "1.0.0"}] for n in NOT_NAME]
                    + [[{"package": "libz", "version": v}] for v in NOT_VERSION]},
    "changes": {"day": not_integer(0), "criticality": not_integer(1, 5),
                "windows": [None, 1, "1", {}, [], [7], [-1], [1, 1], ["1"], [1.0], [True], [None]]},
    "plans": {"day": not_integer(0), "slots": not_integer(0, 1000)},
    "yanks": {"ecosystem": NOT_ECOSYSTEM, "package": NOT_NAME, "version": NOT_VERSION,
              "day": not_integer(0)},
    "freezes": {"deployment_id": NOT_ID, "day": not_integer(0),
                "from": not_integer(5), "until": not_integer(50)},       # D16: below day or from
    "acceptances": {"deployment_id": NOT_ID, "advisory_id": NOT_ID, "day": not_integer(0),
                    "until": not_integer(5)},                                       # D46
    "withdrawal": {"day": not_integer(0)},
}
FIELDS["amendments"] = {f: FIELDS["advisories"][f] for f in ("day", "severity", "ranges")}
OPTIONAL = {("releases", "ecosystem"), ("releases", "requires"), ("advisories", "ecosystem"),
            ("yanks", "ecosystem"), ("changes", "criticality"), ("changes", "windows"),
            ("exploited", "since"), ("amendments", "severity"), ("amendments", "ranges")}


def field_cases():
    for name, fields in FIELDS.items():
        for field, bad in fields.items():
            yield pytest.param(name, field, bad, id=f"{name}-{field}")


@pytest.fixture
def ready(svc):
    """libz 1.0.0 released and A1 published on day 2, open on d3; d1 has no scan."""
    ok(svc.release("libz", "1.0.0", 2), 201)
    ok(svc.advise("A1", day=2), 201)
    ok(svc.scan("d3", {"libz": "1.0.0"}, 2))
    return svc


def everything(svc):
    return svc.snapshot(("d1", "d2", "d3"), ("A1",))


@pytest.mark.parametrize("name,field,bad", field_cases())
def test_bad_fields(ready, name, field, bad):
    """A wrong type or value is 422, changes nothing and does not raise the day."""
    path, token, good, status = BODIES[name]
    before = everything(ready)
    wrong = []
    for value in bad:
        answer = ready.post(path, token, {**good, field: value})
        if answer.status_code != 422 or answer.json()["error"]["code"] != "validation_failed":
            wrong.append((value, answer.status_code, answer.text[:120]))
    if (name, field) not in OPTIONAL:
        answer = ready.post(path, token, {k: v for k, v in good.items() if k != field})
        if answer.status_code != 422:
            wrong.append(("(missing)", answer.status_code, answer.text[:120]))
    assert not wrong, f"{path} accepted or misreported {field}: {wrong}"
    assert everything(ready) == before
    ok(ready.post(path, token, good), status)          # and the good body still goes through


@pytest.mark.parametrize("name", BODIES)
def test_bodies_that_are_not_the_named_object(ready, name):
    path, token, good, status = BODIES[name]
    before = everything(ready)
    text = json.dumps(good)
    for raw in ("", "null", "[]", '"x"', "7", "{", text[:-1], text + "x", text + "{}", f"[{text}]",
                "{}", json.dumps({**good, "extra": None}), json.dumps({**good, "Day": 5}),
                text.replace('"day"', '"DAY"'),                    # D3: names are case-sensitive
                text[:-1] + ', "day": 5}',                         # D3: a repeated member name
                text.replace('"day": 5', '"day": 5e0'),            # D3: integers as written
                text.replace('"day": 5', '"day": 05'),
                text.replace('"day": 5', '"day": NaN')):
        refused(ready.post(path, token, raw=raw), 422, "validation_failed")
    assert everything(ready) == before
    ok(ready.post(path, token, good), status)


def test_a_change_needs_something_to_change(ready):
    refused(ready.change("d1", 5), 422, "validation_failed")
    assert ready.summary()["day"] == 2


# --- what is allowed, at the ends --------------------------------------------------------

def test_versions_and_names_at_the_limits(svc):
    for version in ("0.0.0", "999999999.999999999.999999999", "10.0.0", "1.10.0"):
        got = ok(svc.release("libz", version), 201)["release"]
        like(got, {"ecosystem": "plain", "package": "libz", "version": version, "day": 0})
    for name in ("a", "0", "a" * 64, "0-", "a-b--c"):
        ok(svc.release(name, "1.0.0"), 201)
    ok(svc.scan("d1", {"libz": "999999999.999999999.999999999"}))


def test_already_released(svc):
    ok(svc.release("libz", "1.2.0", 0), 201)
    refused(svc.release("libz", "1.2.0", 4), 409, "already_released")
    assert svc.summary()["day"] == 0
    ok(svc.release("libq", "1.2.0", 0), 201)
    ok(svc.release("libz", "1.1.0", 4), 201)           # an older version may come later


def test_advisory_round_trip(svc):
    """No release needed; ranges in the order given; severity and likelihood at both ends."""
    for number, (severity, likelihood, pairs) in enumerate([
            (0, 0, [(None, None)]), (100, 1000, [("1.0.0", None), (None, "0.5.0")]),
            (75, 120, [(f"{n}.0.0", f"{n}.5.0") for n in range(10, 0, -1)])]):
        sent = advisory(f"A.{number}", "unreleased", pairs, severity, likelihood, 3)
        want = {"advisory_id": f"A.{number}", "ecosystem": "plain", "package": "unreleased",
                "ranges": ranges_of(pairs),
                "severity": severity, "likelihood": likelihood, "published_day": 3,
                "exploited_day": None}
        like(ok(svc.post("/advisories", FEED, sent), 201)["advisory"], want)
        like(ok(svc.get(f"/advisories/A.{number}", OPS))["advisory"], want)
        like(ok(svc.flag(f"A.{number}", 9 if number == 2 else 3))["advisory"],
             {**want, "exploited_day": 9 if number == 2 else 3})
    like(ok(svc.get("/advisories/A.2", OPS))["advisory"], {**want, "exploited_day": 9})


def test_advisory_conflicts(svc):
    ok(svc.advise("A1", day=1), 201)
    refused(svc.advise("A1", "other", severity=1, day=2), 409, "already_exists")
    ok(svc.flag("A1", 4))
    refused(svc.flag("A1", 5), 409, "already_exploited")
    assert svc.summary()["day"] == 4
    like(ok(svc.get("/advisories/A1", OPS))["advisory"],
         {"package": "libz", "severity": 50, "published_day": 1, "exploited_day": 4})
    ok(svc.advise("a1", day=4), 201)                   # ids are case-sensitive


def test_scan_replaces_the_list(svc):
    for name in ("a", "a-b", "a0", "b"):
        ok(svc.release(name, "1.0.0"), 201)
    assert svc.deployment("d1")["last_scan_day"] is None
    got = ok(svc.scan("d1", {"b": "1.0.0", "a0": "1.0.0", "a-b": "1.0.0", "a": "1.0.0"}, 4))
    want = {"deployment_id": "d1", "team_id": "t1", "criticality": 3, "windows": [0, 3],
            "packages": recorded({"a": "1.0.0", "a-b": "1.0.0", "a0": "1.0.0", "b": "1.0.0"}),
            "last_scan_day": 4}
    like(got["deployment"], want)                      # "packages is in package order"
    like(svc.deployment("d1"), want)
    like(svc.deployment("d1", "tok-t1"), want)
    like(ok(svc.scan("d1", {"b": "1.0.0"}, 4))["deployment"],
         {**want, "packages": recorded({"b": "1.0.0"})})
    like(ok(svc.scan("d1", {}, 6))["deployment"], {**want, "packages": [], "last_scan_day": 6})


def test_unknown_release(svc):
    ok(svc.release("libz", "1.0.0"), 201)
    ok(svc.release("libq", "2.0.0"), 201)
    ok(svc.scan("d1", {"libz": "1.0.0"}, 1))
    for running in ({"libz": "1.0.1"}, {"nope": "1.0.0"}, {"libq": "2.0.0", "libz": "2.0.0"}):
        refused(svc.scan("d1", running, 3), 409, "unknown_release")
    like(svc.deployment("d1"), {"packages": recorded({"libz": "1.0.0"}), "last_scan_day": 1})
    assert svc.summary()["day"] == 1


def test_changes(svc):
    like(ok(svc.change("d1", 20, criticality=5))["deployment"],
         {"deployment_id": "d1", "criticality": 5, "windows": [0, 3]})
    like(ok(svc.change("d1", 20, windows=[4, 1]))["deployment"],
         {"criticality": 5, "windows": [4, 1]})
    like(ok(svc.change("d1", 21, criticality=1, windows=[6, 5, 4, 3, 2, 1, 0]))["deployment"],
         {"criticality": 1, "windows": [6, 5, 4, 3, 2, 1, 0]})
    like(svc.deployment("d1"), {"criticality": 1, "last_scan_day": None, "packages": []})
    like(svc.deployment("d2"), {"criticality": 5})


# --- §3: days ----------------------------------------------------------------------------

@pytest.mark.parametrize("name", [name for name in BODIES if name != "scans"])
def test_days_never_go_back(ready, name):
    """Scans may be late since stage 4: test_s42_late_scans has their bound."""
    path, token, good, status = BODIES[name]
    ok(ready.release("other", "1.0.0", 5), 201)
    before = everything(ready)
    refused(ready.post(path, token, {**good, "day": 4}), 409, "stale_time")
    refused(ready.post(path, token, {**good, "day": 0}), 409, "stale_time")
    assert everything(ready) == before
    ok(ready.post(path, token, good), status)          # the same day is not stale
    assert ready.summary()["day"] == 5


def test_each_accepted_request_raises_the_day(ready):
    for day, name in enumerate(BODIES, start=6):
        path, token, good, status = BODIES[name]
        ok(ready.post(path, token, {**good, "day": day}), status)
        assert ready.summary()["day"] == day


def test_large_days_are_exact(svc):
    day = 2 ** 53 + 1
    ok(svc.release("libz", "1.0.0"), 201)
    ok(svc.advise("A1", severity=90), 201)
    ok(svc.scan("d1", {"libz": "1.0.0"}, day))
    assert svc.exposures()[0]["opened_day"] == day
    assert svc.exposures()[0]["fix_by"] == day + 7


def test_days_past_the_64_bit_range(svc):      # D11
    for day in (2 ** 63, 2 ** 64, 10 ** 30):
        refused(svc.release("libz", "1.0.0", day), 422, "validation_failed")
    assert svc.summary()["day"] == 0
    ok(svc.release("libz", "1.0.0", 2 ** 62), 201)
    assert svc.summary()["day"] == 2 ** 62
