"""§4 and §5: health, error envelope, callers, reset, and the order of checks."""
import itertools
import json

import pytest

from support import (FEED, OPS, SCANNER, advisory, deployment, fleet, like, ok, refused,
                     segment, team_token)

T1, T2 = team_token("t1"), team_token("t2")


def test_health_needs_no_token(svc):
    assert svc.get("/health").status_code == 200


def test_unknown_route_and_method(svc):      # D7
    refused(svc.get("/nothing-here", OPS), 404, "not_found")
    refused(svc.send("PUT", "/releases", token=FEED, body={}), 405, "method_not_allowed")


# --- §5: who may call what ---------------------------------------------------------------

GETS = {"/deployments/d1": {T1, OPS}, "/exposures": {T1, T2, OPS}, "/advisories/A1": {OPS},
        "/summary": {OPS}}
POSTS = {
    "/releases": (FEED, {"package": "new", "version": "1.0.0", "day": 30}),
    "/advisories": (FEED, advisory("A7", day=30)),
    "/advisories/A1/exploited": (FEED, {"day": 30}),
    "/deployments/d1/scans": (SCANNER, {"day": 30, "packages": []}),
    "/deployments/d1/changes": (OPS, {"day": 30, "criticality": 2}),
    "/tokens": (OPS, {"role": "feed", "token": "fresh", "day": 30}),
    "/plans": (OPS, {"day": 30, "slots": 1}),
    "/yanks": (FEED, {"package": "libz", "version": "1.0.0", "day": 30}),
    "/freezes": (OPS, {"deployment_id": "d1", "from": 30, "until": 31, "day": 30}),
    "/advisories/A1/amendments": (FEED, {"day": 30, "severity": 1}),
    "/advisories/A1/withdrawal": (FEED, {"day": 30}),
    "/acceptances": (OPS, {"deployment_id": "d1", "advisory_id": "A1", "until": 30, "day": 30}),
}
EVERYONE = {FEED, SCANNER, OPS, T1, T2}


@pytest.fixture
def settled(svc):
    """Highest day 30; libz 1.0.0 released; A1 open on d1; A2 flagged; A3 withdrawn; days 29
    and 30 planned."""
    ok(svc.release("libz", "1.0.0", 0), 201)
    ok(svc.release("gone", "1.0.0", 0), 201)
    ok(svc.yank("gone", "1.0.0", 0))
    ok(svc.advise("A1", day=1), 201)
    ok(svc.advise("A2", day=1), 201)
    ok(svc.advise("A3", day=1), 201)
    ok(svc.flag("A2", 2))
    ok(svc.withdraw("A3", 2))
    ok(svc.scan("d1", {"libz": "1.0.0"}, 3))
    ok(svc.plan(29, 1), 201)
    ok(svc.plan(30, 1), 201)
    return svc


def everything(svc):
    return svc.snapshot(("d1", "d2", "d3"), ("A1", "A2", "A3"))


@pytest.mark.parametrize("path", GETS)
def test_reads_by_caller(settled, path):
    refused(settled.get(path), 401, "unauthenticated")
    refused(settled.get(path, "nobody"), 401, "unauthenticated")
    for token in sorted(EVERYONE):
        answer = settled.get(path, token)
        if token in GETS[path]:
            ok(answer)
        elif path == "/deployments/d1" and token == T2:
            refused(answer, 404, "not_found")     # §5: not 403
        else:
            refused(answer, 403, "forbidden")


@pytest.mark.parametrize("path", POSTS)
def test_writes_by_caller(settled, path):
    allowed, body = POSTS[path]
    before = everything(settled)
    refused(settled.post(path, None, body), 401, "unauthenticated")
    refused(settled.post(path, "nobody", body), 401, "unauthenticated")
    also = {T1, T2} if path in ("/freezes", "/acceptances") else set()      # T2 gets a 404
    for token in sorted(EVERYONE - {allowed} - also):
        refused(settled.post(path, token, body), 403, "forbidden")
    assert everything(settled) == before


@pytest.mark.parametrize("header", ["", "Bearer", OPS, f"Basic {OPS}"])
def test_authorization_that_is_not_a_bearer_token(settled, header):
    refused(settled.send("GET", "/summary", headers={"Authorization": header}), 401,
            "unauthenticated")


def test_unknown_ids_in_a_path(settled):
    refused(settled.get("/deployments/nope", OPS), 404, "not_found")
    refused(settled.get("/deployments/nope", T1), 404, "not_found")
    refused(settled.get("/advisories/nope", OPS), 404, "not_found")
    refused(settled.get("/deployments/nope", FEED), 403, "forbidden")
    refused(settled.get("/advisories/nope", T1), 403, "forbidden")


@pytest.mark.parametrize("an_id", [".", "..", "a:b", "-", "_", "x" * 64, "deployments"])
def test_any_id_works_in_a_path(blank, an_id):
    """§3 allows ids that a path treats specially, also when a client escapes them."""
    ok(blank.reset(fleet([deployment(an_id)])), 204)
    ok(blank.advise(an_id), 201)
    for form in (segment(an_id), "".join(f"%{ord(c):02X}" for c in an_id)):
        like(ok(blank.get(f"/deployments/{form}", OPS))["deployment"], {"deployment_id": an_id})
        like(ok(blank.get(f"/advisories/{form}", OPS))["advisory"], {"advisory_id": an_id})
        ok(blank.post(f"/deployments/{form}/scans", SCANNER, {"day": 0, "packages": []}))
    ok(blank.change(an_id, criticality=1))
    ok(blank.flag(an_id))


# --- §4: order of checks -----------------------------------------------------------------

FAULTS = ["token", "caller", "path", "body", "key", "stale", "state"]
ANSWERS = {"token": (401, "unauthenticated"), "caller": (403, "forbidden"),
           "path": (404, "not_found"), "body": (422, "validation_failed"),
           "key": (409, "idempotency_key_reuse"), "stale": (409, "stale_time")}
# endpoint: caller, path, path with an unknown id, good body, what makes it hit the state, answer
ENDPOINTS = {
    "releases": (FEED, "/releases", None, {"package": "new", "version": "1.0.0", "day": 30},
                 {"package": "libz"}, (409, "already_released")),
    "advisories": (FEED, "/advisories", None, advisory("A7", day=30),
                   {"advisory_id": "A1"}, (409, "already_exists")),
    "exploited": (FEED, "/advisories/A1/exploited", "/advisories/nope/exploited", {"day": 30},
                  "/advisories/A2/exploited", (409, "already_exploited")),
    "scans": (SCANNER, "/deployments/d2/scans", "/deployments/nope/scans",
              {"day": 30, "packages": []},
              {"packages": [{"package": "libz", "version": "9.9.9"}]}, (409, "unknown_release")),
    "changes": (OPS, "/deployments/d2/changes", "/deployments/nope/changes",
                {"day": 30, "criticality": 1}, None, None),
    "tokens-team": (OPS, "/tokens", None, {"team_id": "t1", "token": "fresh", "day": 30},
                    {"team_id": "nope"}, (404, "not_found")),
    "tokens-taken": (OPS, "/tokens", None, {"role": "feed", "token": "fresh", "day": 30},
                     {"token": SCANNER}, (409, "token_taken")),
    "plans": (OPS, "/plans", None, {"day": 31, "slots": 1}, {"day": 30},
              (409, "already_planned")),
    "yanks-unknown": (FEED, "/yanks", None, {"package": "libz", "version": "1.0.0", "day": 30},
                      {"version": "1.0.1"}, (409, "unknown_release")),
    "yanks-again": (FEED, "/yanks", None, {"package": "libz", "version": "1.0.0", "day": 30},
                    {"package": "gone"}, (409, "already_yanked")),
    "freezes": (OPS, "/freezes", None,
                {"deployment_id": "d1", "from": 30, "until": 31, "day": 30},
                {"deployment_id": "nope"}, (404, "not_found")),                  # D16
    "freezes-team": (T1, "/freezes", None,
                     {"deployment_id": "d1", "from": 30, "until": 31, "day": 30},
                     {"deployment_id": "d2"}, (404, "not_found")),
    "exploited-withdrawn": (FEED, "/advisories/A1/exploited", "/advisories/nope/exploited",
                            {"day": 30}, "/advisories/A3/exploited", (409, "withdrawn")),
    "exploited-early": (FEED, "/advisories/A1/exploited", "/advisories/nope/exploited",
                        {"day": 30, "since": 4}, {"since": 0}, (409, "before_publication")),
    "amendments": (FEED, "/advisories/A1/amendments", "/advisories/nope/amendments",
                   {"day": 30, "severity": 1}, "/advisories/A3/amendments", (409, "withdrawn")),
    "withdrawal": (FEED, "/advisories/A1/withdrawal", "/advisories/nope/withdrawal",
                   {"day": 30}, "/advisories/A3/withdrawal", (409, "withdrawn")),
    "acceptances": (OPS, "/acceptances", None, {"deployment_id": "d1", "advisory_id": "A1",
                                                "until": 40, "day": 30},
                    {"deployment_id": "nope", "advisory_id": "nope"}, (404, "not_found")),
    "acceptances-team": (T1, "/acceptances", None, {"deployment_id": "d1", "advisory_id": "A1",
                                                    "until": 40, "day": 30},
                         {"deployment_id": "d2"}, (404, "not_found")),                  # D46
    "acceptances-open": (T1, "/acceptances", None, {"deployment_id": "d1", "advisory_id": "A1",
                                                    "until": 40, "day": 30},
                         {"advisory_id": "A2", "deployment_id": "d3"}, (409, "not_exposed")),
}


def request(name, faults, used_key):
    caller, path, lost_path, body, clash, _ = ENDPOINTS[name]
    body = dict(body)
    if "state" in faults:
        if isinstance(clash, str):
            path = clash
        else:
            body.update(clash)
    if "path" in faults:
        path = lost_path
    if "stale" in faults:
        body["day"] = 15 if name == "scans" else 29          # a scan may be 14 days late
    if "body" in faults:
        body["surprise"] = 1
    token = caller
    if "caller" in faults:
        token = FEED if name.startswith(("freezes", "acceptances")) else T1
    if "token" in faults:
        token = "nobody"
    return path, token, body, used_key if "key" in faults else None


def cases():
    for name, spec in ENDPOINTS.items():
        has = [f for f in FAULTS if not (f == "path" and spec[2] is None)
               and not (f == "state" and spec[5] is None)]
        for size in (1, 2):
            for faults in itertools.combinations(has, size):
                yield pytest.param(name, faults, id=f"{name}-{'+'.join(faults)}")


@pytest.mark.parametrize("name,faults", cases())
def test_first_failure_is_the_response(settled, name, faults):
    """With two faults the one §4 names first is the response, and nothing changes."""
    caller = ENDPOINTS[name][0]
    spent = {FEED: ("/releases", {"package": "spent", "version": "1.0.0", "day": 30}),
             SCANNER: ("/deployments/d3/scans", {"day": 30, "packages": []}),
             OPS: ("/deployments/d3/changes", {"day": 30, "criticality": 1}),
             T1: ("/freezes", {"deployment_id": "d3", "from": 90, "until": 90, "day": 30})}[caller]
    ok(settled.post(spent[0], caller, spent[1], key="spent"), 201 if caller in (FEED, T1) else 200)
    before = everything(settled)
    path, token, body, key = request(name, faults, "spent")
    want = ENDPOINTS[name][5] if faults[0] == "state" else ANSWERS[faults[0]]
    refused(settled.post(path, token, body, key=key), *want)
    assert everything(settled) == before


def test_unknown_team_comes_before_a_taken_token(settled):      # D4
    refused(settled.new_token(FEED, 30, team_id="nope"), 404, "not_found")


# --- §4: reset ---------------------------------------------------------------------------

def test_reset_answers_204_and_replaces_everything(settled):
    ok(settled.new_token("feed-2", 30, role="feed"))
    ok(settled.post("/releases", "feed-2", {"package": "p", "version": "1.0.0", "day": 32},
                    key="K"), 201)
    other = fleet([deployment("x1", "u1", 2, [5])], teams=("u1",))
    answer = settled.reset(other)
    assert answer.status_code == 204 and not answer.content
    assert settled.summary() == {**settled.summary(), "day": 0, "open_exposures": 0, "overdue": 0,
                                 "exploited_open": 0, "risk": 0}
    assert settled.exposures() == []
    like(settled.deployment("x1"), {"deployment_id": "x1", "team_id": "u1", "criticality": 2,
                                    "windows": [5], "packages": [], "last_scan_day": None})
    refused(settled.get("/deployments/d1", OPS), 404, "not_found")
    refused(settled.get("/advisories/A1", OPS), 404, "not_found")
    for gone in (T1, "feed-2"):
        refused(settled.get("/exposures", gone), 401, "unauthenticated")
    ok(settled.release("libz", "1.0.0", 0, key="K"), 201)        # no release, no key, day 0
    ok(settled.plan(10, 1), 201)
    ok(settled.new_token("feed-2", 10, role="scanner"))          # never held since the reset


def test_reset_accepts_empty_lists(blank):      # D5
    ok(blank.reset(fleet([], teams=())), 204)
    assert blank.summary()["day"] == 0


def test_reset_accepts_the_limits(blank):
    body = fleet([deployment("D_.:-" + "x" * 59, "T" * 64, 1, [6, 0]),
                  deployment("d", "T" * 64, 5, [0, 1, 2, 3, 4, 5, 6])], teams=("T" * 64,))
    ok(blank.reset(body), 204)
    like(blank.deployment("D_.:-" + "x" * 59), {"criticality": 1, "windows": [6, 0]})


def _bad_resets():
    def case(name, edit):
        body = json.loads(json.dumps(fleet()))
        result = edit(body)
        return pytest.param(body if result is None else result[0], id=name)

    def put(*path, value):
        def edit(body):
            for step in path[:-1]:
                body = body[step]
            body[path[-1]] = value
        return edit

    def drop(*path):
        def edit(body):
            for step in path[:-1]:
                body = body[step]
            del body[path[-1]]
        return edit

    for field in ("teams", "deployments", "feed_token", "scanner_token", "ops_token"):
        yield case(f"no-{field}", drop(field))
        yield case(f"null-{field}", put(field, value=None))
        yield case(f"number-{field}", put(field, value=7))
    for field in ("feed_token", "scanner_token", "ops_token"):
        yield case(f"empty-{field}", put(field, value=""))
        yield case(f"{field}-is-a-teams", put(field, value=T1))
    yield case("feed-and-scanner-share", put("feed_token", value=SCANNER))
    yield case("extra", put("extra", value=1))
    for field in ("team_id", "token"):
        yield case(f"team-no-{field}", drop("teams", 0, field))
        yield case(f"team-empty-{field}", put("teams", 0, field, value=""))
        yield case(f"team-number-{field}", put("teams", 0, field, value=1))
    yield case("team-extra", put("teams", 0, "extra", value=1))
    yield case("team-not-object", put("teams", 0, value="t1"))
    yield case("team-id-twice", put("teams", 1, "team_id", value="t1"))
    yield case("team-token-twice", put("teams", 1, "token", value=T1))
    for bad in ("a b", "a/b", "x" * 65, "é", "a\n"):
        yield case(f"team-id-{bad[:4]!r}", put("teams", 1, "team_id", value=bad))
        yield case(f"deployment-id-{bad[:4]!r}", put("deployments", 0, "deployment_id", value=bad))
    for field in ("deployment_id", "team_id", "criticality", "windows"):
        yield case(f"deployment-no-{field}", drop("deployments", 0, field))
        yield case(f"deployment-null-{field}", put("deployments", 0, field, value=None))
    yield case("deployment-extra", put("deployments", 0, "extra", value=1))
    yield case("deployment-id-twice", put("deployments", 1, "deployment_id", value="d1"))
    yield case("deployment-unknown-team", put("deployments", 0, "team_id", value="nope"))
    for bad in (0, 6, -1, 3.0, 3.5, "3", True):
        yield case(f"criticality-{bad!r}", put("deployments", 0, "criticality", value=bad))
    for bad in ([], [7], [-1], [1, 1], ["1"], [1.0], [True], 1, "1", {}):
        yield case(f"windows-{bad!r}", put("deployments", 0, "windows", value=bad))
    yield case("a-list", lambda body: ([body],))
    yield case("null", lambda body: (None,))


@pytest.mark.parametrize("body", _bad_resets())
def test_a_bad_reset_changes_nothing(settled, body):
    before = everything(settled)
    refused(settled.send("POST", "/_test/reset", raw=json.dumps(body)), 422, "validation_failed")
    assert everything(settled) == before
    refused(settled.release("libz", "1.0.0", 30), 409, "already_released")


@pytest.mark.parametrize("raw", ["", "{", "nonsense", json.dumps(fleet())[:-1],
                                 json.dumps(fleet())[:-1] + ', "ops_token": "again"}'],
                         ids=["empty", "brace", "word", "cut-short", "member-twice"])
def test_a_reset_that_is_not_json(settled, raw):
    before = everything(settled)
    refused(settled.send("POST", "/_test/reset", raw=raw), 422, "validation_failed")
    assert everything(settled) == before
