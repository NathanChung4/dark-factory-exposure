"""Stage 2, Upgrades: the service takes over the state of a stage 1 service."""
import json

import pytest

import test_quarters  # noqa: F401  (puts the simulators on the path)
import world_1
from model import Play
from support import (BASE_URL, FEED, OPS, SCANNER, Service, advisory, fleet, kill_and_start, like,
                     ok, recorded, refused, team_token)
from versions import CRANE, HERON, WREN


@pytest.fixture
def old(stage_1):
    service = Service(stage_1)
    yield service
    service.close()


@pytest.fixture
def moved(old, svc):
    """A stage 1 fleet played for 25 days, then exported. `kept`: requests made before the
    export, with the bytes of their answers."""
    played = Play(old, 77, pool=[("plain", f"p{n}") for n in range(6)], slots=(1, 2, 5))
    played.stage = 1
    plain_names(played)
    played.play(25, compare=False)
    day = played.model.day
    ok(old.new_token("feed-2", day, role="feed"))
    ok(old.new_token("team-2", day, team_id="t1"))
    requests = {
        "release": ("/releases", "feed-2", {"package": "kept", "version": "1.0.0", "day": day}),
        "advisory": ("/advisories", "feed-2", advisory("KEPT", "nowhere", day=day)),
        "flag": ("/advisories/KEPT/exploited", "feed-2", {"day": day}),
        "scan": ("/deployments/d0/scans", SCANNER,
                 {"day": day, "packages": [{"package": "kept", "version": "1.0.0"}]}),
        "change": ("/deployments/d1/changes", OPS, {"day": day, "criticality": 2}),
        "token": ("/tokens", OPS, {"role": "scanner", "token": "scanner-2", "day": day}),
        "plan": ("/plans", OPS, {"day": day + 1, "slots": 3}),
        "unknown": ("/deployments/d2/scans", "scanner-2",
                    {"day": day + 1, "packages": [{"package": "late", "version": "1.0.0"}]}),
        "path": ("/advisories/LATE/exploited", "feed-2", {"day": day + 1}),
        "stale": ("/plans", OPS, {"day": 0, "slots": 3}),
        "planned": ("/plans", OPS, {"day": day + 1, "slots": 4}),
    }
    kept = {}
    for name, (path, token, body) in requests.items():
        kept[name] = (path, {SCANNER: "scanner-2"}.get(token, token), body,
                      old.post(path, token, body, key=f"key-{name}"))
    assert [a.status_code for *_, a in kept.values()] == [201, 201, 200, 200, 200, 200, 201, 409,
                                                          404, 409, 409]
    played.model.release(("plain", "kept"), "1.0.0", day)
    played.model.publish(advisory("KEPT", "nowhere", day=day))
    played.model.flag("KEPT", day)
    played.model.scan("d0", {("plain", "kept"): "1.0.0"}, day)
    played.model.change("d1", day, criticality=2)
    played.model.day = day + 1
    played.day = day + 2
    document = ok(old.get("/_test/export"))
    ok(svc.send("POST", "/_test/import", raw=json.dumps(document, indent=1)), 204)
    played.svc, played.stage = svc, 2
    return played, kept, document


def plain_names(played):
    """Stage 1 refuses a member named `ecosystem`: name the packages of `plain` without it."""
    svc = played.svc
    plain_post = svc.post

    def post(path, token, body=None, key=None, raw=None):
        def strip(node):
            if isinstance(node, dict):
                return {k: strip(v) for k, v in node.items() if k != "ecosystem"}
            return [strip(v) for v in node] if isinstance(node, list) else node
        return plain_post(path, token, strip(body), key, raw)
    svc.post = post


def test_everything_is_there_in_plain(moved):
    played, _, _ = moved
    played.compare()
    played.compare_records()
    for advisory_id, about in played.model.advisories.items():
        like(ok(played.svc.get(f"/advisories/{advisory_id}", OPS))["advisory"],
             {"advisory_id": advisory_id, "ecosystem": "plain", "package": about["package"][1],
              "ranges": about["ranges"], "severity": about["severity"],
              "published_day": about["day"], "exploited_day": about["exploited_day"]})
    assert played.svc.exposures(ecosystem="plain") == played.svc.exposures() != []


def test_answers_from_before_are_repeated_byte_for_byte(moved):        # D19
    played, kept, _ = moved
    svc, day = played.svc, played.day
    ok(svc.post("/releases", "feed-2", {"package": "late", "version": "1.0.0", "day": day}), 201)
    ok(svc.post("/advisories", "feed-2", advisory("LATE", "nowhere", day=day)), 201)
    for restarted in (False, True):
        if restarted:
            kill_and_start()
            svc.reconnect()
        for name, (path, token, body, first) in kept.items():
            again = svc.post(path, token, body, key=f"key-{name}")
            assert (again.status_code, again.content) == (first.status_code, first.content), name
            refused(svc.post(path, token, {**body, "day": day + 1}, key=f"key-{name}"), 409,
                    "idempotency_key_reuse")
    assert b"ecosystem" not in kept["scan"][3].content


def test_the_rules_go_on_from_before(moved):
    played, kept, _ = moved
    svc, day = played.svc, played.model.day
    refused(svc.plan(day, 2), 409, "already_planned")
    refused(svc.plan(day - 1, 2), 409, "stale_time")
    release = {"package": "kept", "version": "1.0.0", "day": day}
    for body in (release, {**release, "ecosystem": "plain"}):
        refused(svc.post("/releases", "feed-2", body), 409, "already_released")
    refused(svc.post("/advisories/KEPT/exploited", "feed-2", {"day": day}), 409,
            "already_exploited")
    for gone in (FEED, SCANNER, team_token("t1")):
        refused(svc.get("/exposures", gone), 401, "unauthenticated")
        refused(svc.new_token(gone, day, role="feed"), 409, "token_taken")
    ok(svc.get("/exposures", "team-2"))
    ok(svc.post("/releases", "feed-2", {**release, "ecosystem": "wren"}), 201)
    got = ok(svc.post("/deployments/d0/scans", "scanner-2", {"day": day, "packages": [
        {"package": "kept", "version": "1.0.0"},
        {"ecosystem": "wren", "package": "kept", "version": "1.0.0+x"}]}))["deployment"]
    like(got, {"packages": recorded({"kept": "1.0.0", (WREN, "kept"): "1.0.0+x"})})
    ok(svc.post("/yanks", "feed-2", release))
    ok(svc.post("/freezes", "team-2", {"deployment_id": next(
        d for d, about in played.model.deployments.items() if about["team_id"] == "t1"),
        "from": day, "until": day, "day": day}), 201)


def test_the_quarter_goes_on(moved):
    """20 more days under the model, now with packages of every ecosystem, then a kill and
    a move of its own export."""
    played, _, _ = moved
    svc = played.svc
    tokens = {FEED: "feed-2", SCANNER: "scanner-2", team_token("t1"): "team-2"}
    plain_post = svc.post
    svc.post = lambda path, token, body=None, key=None, raw=None: plain_post(
        path, tokens.get(token, token), body, key, raw)
    for p in ((WREN, "p0"), (HERON, "p0"), (CRANE, "p0")):
        played.pool.append(p)
        while len(played.model.releases.get(p, [])) < 4:
            played.release(p)
    played.play(10)
    kill_and_start()
    svc.reconnect()
    played.play(5)
    document = ok(svc.get("/_test/export"))
    ok(svc.reset(fleet()), 204)
    ok(svc.send("POST", "/_test/import", body=document), 204)
    played.play(5)
    played.compare_records()


def test_an_altered_stage_1_document(moved):
    played, _, document = moved
    from test_s13_state import altered
    svc = played.svc
    before = svc.snapshot(played.model.deployments, ["KEPT"])
    accepted = [where for where, other in altered(document)
                if svc.send("POST", "/_test/import", body=other).status_code != 422]
    assert not accepted, f"imported after a change at {accepted[:5]}"
    refused(svc.send("POST", "/_test/import", raw=json.dumps(document)[:-1]), 422,
            "validation_failed")
    assert svc.snapshot(played.model.deployments, ["KEPT"]) == before


def test_a_fresh_stage_1_service(old, svc):
    ok(old.reset(fleet()), 204)
    ok(svc.release("libz", "1.0.0", 9), 201)
    ok(svc.send("POST", "/_test/import", body=ok(old.get("/_test/export"))), 204)
    assert svc.summary()["day"] == 0
    ok(svc.release("libz", "1.0.0"), 201)


def test_a_stage_1_quarter_ends_here(stage_1):
    """The event's stage 1 simulator plays 30 days there and 30 here, then audits."""
    before, here = world_1.Http(stage_1), world_1.Http(BASE_URL)
    quarter = world_1.make_quarter(605, deployments=60, packages=30, advisories=150, days=60)
    played = world_1.World(quarter, before)
    for _ in range(30):
        played.step()
    document = before.client.get("/_test/export", timeout=10).json()
    assert here.client.post("/_test/import", json=document, timeout=10).status_code == 204
    played.service = here
    played.replay_last()
    played.play()
    world_1.audit(played)
    before.close()
    here.close()
