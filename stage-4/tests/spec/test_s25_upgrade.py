"""Upgrades: the service takes over the state of a service of each stage before it."""
import json

import pytest

import test_quarters  # noqa: F401  (puts the simulators on the path)
import world_1
import world_2
import world_3
from model import Play
from support import (BASE_URL, FEED, OPS, SCANNER, Service, advisory, fleet, kill_and_start, like,
                     needs, ok, recorded, refused, team_token)
from versions import CRANE, HERON, PLAIN, WREN

READS = ("/exposures", "/summary", "/deployments/d1")


@pytest.fixture(params=[1, 2, 3], ids=["stage 1", "stage 2", "stage 3"])
def old(request):
    """An earlier service; its `stage` says which."""
    service = Service(request.getfixturevalue(f"stage_{request.param}"))
    service.stage = request.param
    yield service
    service.close()


def move(svc, **how):
    """Export, reset, import."""
    document = ok(svc.get("/_test/export"))
    ok(svc.reset(fleet()), 204)
    ok(svc.send("POST", "/_test/import", raw=json.dumps(document, **how)), 204)
    return document


def is_bound(svc, day, since=None):
    """`day` is the highest day of the imported document: `known` starts there (D45), and
    `as_of` at `since`, the same day unless the document had a past of its own (D28)."""
    since = day if since is None else since
    for path in READS:
        ok(svc.get(path, OPS, as_of=since))
        ok(svc.get(path, OPS, as_of=day))
        for lower in {0, since - 1} if since else ():
            refused(svc.get(path, OPS, as_of=lower), 422, "validation_failed")
    highest = svc.summary()["day"]
    for path in READS[:2]:
        for as_of in {since, day}:
            for known in {day, highest}:
                ok(svc.get(path, OPS, as_of=as_of, known=known))
            refused(svc.get(path, OPS, as_of=as_of, known=highest + 1), 422, "validation_failed")
            for known in {as_of, day - 1} - {day, -1}:
                refused(svc.get(path, OPS, as_of=as_of, known=known), 422, "validation_failed")


@pytest.fixture
def moved(old, svc):
    """An earlier fleet played for 25 days, then exported. `kept`: requests made before the
    export, with the bytes of their answers."""
    pool = [(PLAIN, f"p{n}") for n in range(6)]
    if old.stage >= 2:
        pool = [*pool[:2], (WREN, "p0"), (WREN, "p1"), (HERON, "p0"), (CRANE, "p0")]
    played = Play(old, 77, pool=pool, slots=(1, 2, 5), rules=False)
    played.stage = old.stage
    if old.stage == 1:
        plain_names(played)
    played.play(25, compare=False)
    day = played.model.day
    ok(old.new_token("feed-2", day, role="feed"))
    ok(old.new_token("team-2", day, team_id="t1"))
    mine = next(d for d, about in played.model.deployments.items() if about["team_id"] == "t1")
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
        # refused there, and good here if it were not a repeat
        "since": ("/advisories/A1/exploited", "feed-2", {"day": day + 1, "since": day}),
    }
    statuses = [201, 201, 200, 200, 200, 200, 201, 409, 404, 409, 409, 422]
    if old.stage < 3:
        requests["requires"] = ("/releases", "feed-2", {"package": "more", "version": "1.0.0",
                                                        "day": day + 1, "requires": []})
        statuses.append(422)
    if old.stage >= 2:
        requests["yank"] = ("/yanks", "feed-2", {"package": "kept", "version": "1.0.0",
                                                 "day": day + 1})
        requests["freeze"] = ("/freezes", "team-2", {"deployment_id": mine, "from": day + 60,
                                                     "until": day + 61, "day": day + 1})
        statuses += [200, 201]
    kept = {}
    for name, (path, token, body) in requests.items():
        kept[name] = (path, {SCANNER: "scanner-2"}.get(token, token), body,
                      old.post(path, token, body, key=f"key-{name}"))
    assert [a.status_code for *_, a in kept.values()] == statuses
    played.model.release((PLAIN, "kept"), "1.0.0", day)
    played.model.publish(advisory("KEPT", "nowhere", day=day))
    played.model.flag("KEPT", day)
    played.model.scan("d0", {(PLAIN, "kept"): "1.0.0"}, day)
    played.model.change("d1", day, criticality=2)
    played.model.day = day + 1
    if old.stage >= 2:
        played.model.yank((PLAIN, "kept"), "1.0.0", day + 1)
        played.model.freeze(mine, day + 60, day + 61, day + 1)
    played.day = day + 2
    document = ok(old.get("/_test/export"))
    ok(svc.send("POST", "/_test/import", raw=json.dumps(document, indent=1)), 204)
    played.svc, played.stage, played.rules = svc, 4, True
    played.floor = day + 1                             # D45: no scan of a day before this one
    played.mine, played.first_stage = mine, old.stage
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


def with_new_tokens(played):
    """`Play` goes on with the tokens that replaced the first ones."""
    tokens = {FEED: "feed-2", SCANNER: "scanner-2", team_token("t1"): "team-2"}
    plain_post = played.svc.post
    played.svc.post = lambda path, token, body=None, key=None, raw=None: plain_post(
        path, tokens.get(token, token), body, key, raw)


def test_everything_is_there(moved):
    """Its packages keep their ecosystem, its advisories were never amended or withdrawn and
    nothing is accepted. Packages of stages 1 and 2 require nothing: each is top-level."""
    played, _, _ = moved
    played.compare()
    played.compare_records()
    for advisory_id, about in played.model.advisories.items():
        like(ok(played.svc.get(f"/advisories/{advisory_id}", OPS))["advisory"],
             {"advisory_id": advisory_id, "ecosystem": about["package"][0],
              "package": about["package"][1],
              "ranges": about["ranges"], "severity": about["severity"],
              "published_day": about["published_day"], "exploited_day": about["exploited_day"],
              "amended_day": None, "withdrawn_day": None})
    rows = played.svc.exposures()
    assert rows and all(e["accepted_until"] is None for e in rows)
    assert all(e["via"] == [e["package"]] for e in rows) == (played.first_stage < 3)


def test_answers_from_before_are_repeated_byte_for_byte(moved):        # D19
    played, kept, _ = moved
    svc, day = played.svc, played.day
    ok(svc.post("/releases", "feed-2", {"package": "late", "version": "1.0.0", "day": day}), 201)
    ok(svc.post("/advisories", "feed-2", advisory("LATE", "nowhere", day=day)), 201)
    for then in (lambda: None, lambda: kill_and_start() or svc.reconnect(),
                 lambda: move(svc, sort_keys=True)):
        then()
        for name, (path, token, body, first) in kept.items():
            again = svc.post(path, token, body, key=f"key-{name}")
            assert (again.status_code, again.content) == (first.status_code, first.content), name
            refused(svc.post(path, token, {**body, "day": day + 1}, key=f"key-{name}"), 409,
                    "idempotency_key_reuse")
    assert (b"requires" in kept["release"][3].content) == (played.first_stage == 3)
    for name in ("advisory", "flag"):
        assert b"withdrawn_day" not in kept[name][3].content                # D48


def test_the_rules_go_on_from_before(moved):
    played, _, _ = moved
    svc, day = played.svc, played.model.day
    refused(svc.plan(day, 2), 409, "already_planned")
    refused(svc.plan(day - 1, 2), 409, "stale_time")
    release = {"package": "kept", "version": "1.0.0", "day": day}
    for body in (release, {**release, "ecosystem": "plain"},
                 {**release, "requires": needs(("libz", None, None))}):
        refused(svc.post("/releases", "feed-2", body), 409, "already_released")
    refused(svc.post("/advisories/KEPT/exploited", "feed-2", {"day": day}), 409,
            "already_exploited")
    for gone in (FEED, SCANNER, team_token("t1")):
        refused(svc.get("/exposures", gone), 401, "unauthenticated")
        refused(svc.new_token(gone, day, role="feed"), 409, "token_taken")
    ok(svc.get("/exposures", "team-2"))
    client = {"ecosystem": "plain", "package": "client", "version": "1.0.0", "day": day,
              "requires": needs(("kept", None, "2.0.0"))}
    like(ok(svc.post("/releases", "feed-2", client), 201)["release"], client)
    ok(svc.post("/advisories", "feed-2", advisory("NEW", "kept", day=day)), 201)
    running = {"kept": "1.0.0", "client": "1.0.0"}
    got = ok(svc.post("/deployments/d0/scans", "scanner-2", {"day": day, "packages": [
        {"package": p, "version": v} for p, v in running.items()]}))["deployment"]
    like(got, {"packages": recorded(running)})
    like([e for e in svc.exposures() if e["advisory_id"] == "NEW"], [{"via": ["client"]}])


def test_the_quarter_goes_on(moved):
    """20 more days under the model, now with requirements, then a kill and a move of its own
    export; every day since the import can be read back."""
    played, _, _ = moved
    svc, since = played.svc, played.model.day
    with_new_tokens(played)
    for p in ((WREN, "p0"), (HERON, "p0"), (CRANE, "p0"), (WREN, "p2"), (WREN, "p3")):
        if p not in played.pool:
            played.pool.append(p)
        while len(played.model.releases.get(p, [])) < 4:
            played.release(p)
    played.play(10)
    kill_and_start()
    svc.reconnect()
    played.play(5)
    move(svc)
    played.play(5)
    played.compare_records()
    played.compare_past(range(0 if played.first_stage == 3 else since, played.model.day + 1))
    for known in (since, since + 1, since + 9, played.model.day):
        played.compare_past(range(since, known + 1), known=known)
    is_bound(svc, since, 0 if played.first_stage == 3 else None)


def test_as_of_starts_at_the_highest_day_of_the_document(moved):           # D28
    """And stays there after more days, kills, exports and imports, until a reset or another
    document replaces the state."""
    played, _, _ = moved
    svc, day = played.svc, played.model.day
    since = 0 if played.first_stage == 3 else day          # stage 3 kept its own past
    is_bound(svc, day, since)
    refused(svc.get("/summary", OPS, as_of=day + 1), 422, "validation_failed")
    refused(svc.get("/deployments/d0", "team-2" if played.model.deployments["d0"]["team_id"]
                    == "t1" else team_token("t2"), as_of=since - 1), 422, "validation_failed")
    ok(svc.change("d1", day, criticality=5))               # the day of the import goes on
    like(svc.deployment("d1", as_of=day), {"criticality": 5})
    ok(svc.change("d1", day + 3, criticality=1))
    for then in (lambda: None, lambda: kill_and_start() or svc.reconnect(), lambda: move(svc),
                 lambda: move(svc, indent=1), lambda: kill_and_start() or svc.reconnect()):
        then()
        is_bound(svc, day, since)
        for later, criticality in ((day, 5), (day + 2, 5), (day + 3, 1)):
            like(svc.deployment("d1", as_of=later), {"criticality": criticality})
    ok(svc.reset(fleet()), 204)
    fresh = ok(svc.get("/_test/export"))
    ok(svc.change("d1", 4, criticality=1))
    ok(svc.get("/summary", OPS, as_of=0))
    ok(svc.send("POST", "/_test/import", body=moved[2]), 204)
    is_bound(svc, day, since)
    ok(svc.send("POST", "/_test/import", body=fresh), 204)
    ok(svc.change("d1", 4, criticality=1))
    ok(svc.get("/summary", OPS, as_of=0))


def test_no_scan_before_the_highest_day_of_the_document(moved):            # D45
    """`409 stale_time` below it, though 14 days would reach further; the bound survives more
    days, kills, exports and imports, until 14 days later the rule of every scan is stricter."""
    played, _, _ = moved
    svc, day = played.svc, played.model.day

    def scan(then, d="d1"):
        return svc.post(f"/deployments/{d}/scans", "scanner-2", {"day": then, "packages": []})
    before = svc.snapshot(played.model.deployments)
    for then in (day - 1, day - 14, day - 15, 0):
        refused(scan(then), 409, "stale_time")
    assert svc.snapshot(played.model.deployments) == before
    ok(scan(day, "d2"))                                    # the day itself is open
    for step, again in ((0, lambda: None), (5, lambda: kill_and_start() or svc.reconnect()),
                        (6, lambda: move(svc)), (6, lambda: move(svc, indent=1)),
                        (14, lambda: kill_and_start() or svc.reconnect())):
        ok(svc.change("d1", day + step, criticality=3))
        again()
        refused(scan(day - 1), 409, "stale_time")
        ok(scan(day))
        assert svc.summary()["day"] == day + step
    ok(svc.change("d1", day + 15, criticality=3))
    refused(scan(day), 409, "stale_time")
    ok(scan(day + 1))
    assert svc.deployment("d1")["last_scan_day"] == day + 1


def test_the_feed_goes_on_from_before(moved):
    """Amendments, a withdrawal, a flag with `since` before the export and acceptances on what
    was imported; the days since then can be read as known."""
    played, _, _ = moved
    svc, model, day = played.svc, played.model, played.model.day
    with_new_tokens(played)
    plain = [a for a, about in sorted(model.advisories.items()) if about["exploited_day"] is None
             and about["published_day"] < day - 5]
    d, a = next((d, a) for d, a in sorted(model.open) if a in plain)
    first = model.advisories[a]["published_day"]
    refused(svc.flag(a, day, since=first - 1), 409 if first else 422,
            "before_publication" if first else "validation_failed")
    like(ok(svc.flag(a, day, since=first))["advisory"], {"exploited_day": first,
                                                         "published_day": first})
    model.flag(a, day, since=first)
    played.day = day
    played.accept(d, a, day + 3)
    played.compare()
    other = next(b for b in plain if b != a)
    ok(svc.amend(a, day + 1, severity=95))
    model.amend(a, day + 1, severity=95)
    ok(svc.withdraw(other, day + 1))
    model.withdraw(other, day + 1)
    played.compare()
    played.compare_records()
    for known in (day, day + 1):
        played.compare_past(range(day, known + 1), known=known)


def test_through_every_stage(stage_1, stage_2, stage_3, svc):
    """A fleet exported by stage 1 on day 5, by stage 2 on day 8 and by stage 3 on day 12:
    `as_of` starts at day 8, where stage 3 took over (D28), and scans and `known` at day 12."""
    services = [Service(url) for url in (stage_1, stage_2, stage_3)]
    ok(services[0].reset(fleet()), 204)
    ok(services[0].post("/releases", FEED, {"package": "libz", "version": "1.0.0", "day": 0}), 201)
    ok(services[0].post("/advisories", FEED, {
        "advisory_id": "A1", "package": "libz", "ranges": [{"introduced": None, "fixed": None}],
        "severity": 90, "likelihood": 1, "day": 0}), 201)
    ok(services[0].post("/deployments/d1/scans", SCANNER, {
        "day": 5, "packages": [{"package": "libz", "version": "1.0.0"}]}))
    for before, after, day in zip(services, (*services[1:], svc), (None, 8, 12)):
        if day:
            ok(before.change("d2", day, criticality=2))
        ok(after.send("POST", "/_test/import", body=ok(before.get("/_test/export"))), 204)
    is_bound(svc, 12, 8)
    ok(svc.change("d2", 13, criticality=1))
    for then in (lambda: None, lambda: move(svc), lambda: kill_and_start() or svc.reconnect()):
        then()
        is_bound(svc, 12, 8)
        refused(svc.scan("d2", {}, 11), 409, "stale_time")
        ok(svc.scan("d2", {}, 12))
        like(svc.exposures(as_of=8, known=12), [{"opened_day": 5, "fix_by": 12}])
    for service in services:
        service.close()


def test_an_altered_document(moved):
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


def test_a_fresh_service(old, svc):
    ok(old.reset(fleet()), 204)
    ok(svc.release("libz", "1.0.0", 9), 201)
    ok(svc.send("POST", "/_test/import", body=ok(old.get("/_test/export"))), 204)
    assert svc.summary()["day"] == 0
    ok(svc.release("libz", "1.0.0"), 201)
    ok(svc.change("d1", 3, criticality=1))
    ok(svc.get("/summary", OPS, as_of=0))                     # 0 is the document's highest day


@pytest.mark.parametrize("stage", [1, 2, 3])
def test_an_earlier_quarter_ends_here(request, stage):
    """The event's simulator of that stage plays 30 days there and 30 here, then audits."""
    sim = {1: world_1, 2: world_2, 3: world_3}[stage]
    before, here = sim.Http(request.getfixturevalue(f"stage_{stage}")), sim.Http(BASE_URL)
    quarter = sim.make_quarter(605, deployments=60, packages=30, advisories=150, days=60)
    played = sim.World(quarter, before)
    for _ in range(30):
        played.step()
    document = before.client.get("/_test/export", timeout=10).json()
    assert here.client.post("/_test/import", json=document, timeout=10).status_code == 204
    played.service = here
    played.replay_last()
    played.play()
    sim.audit(played)
    before.close()
    here.close()
