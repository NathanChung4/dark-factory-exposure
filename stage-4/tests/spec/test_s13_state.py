"""§2 and §13: state that survives a kill, and export and import."""
import copy
import json
import threading

import pytest

from model import Play
from support import (FEED, OPS, SCANNER, Service, advisory, deployment, fleet, kill_and_start,
                     like, ok, refused, team_token, together)

IDS = [f"d{n}" for n in range(12)]


@pytest.fixture
def history(svc):
    """A played fleet with a new feed token and stored answers. Returns what must stay true."""
    played = Play(svc, 99, rules=False)
    played.play(25, compare=False)
    model, day = played.model, played.model.day
    ok(svc.new_token("feed-2", day, role="feed", key="T"))
    ok(svc.new_token("team-2", day, team_id="t1"))
    kept = {
        "release": ("/releases", "feed-2", {"package": "kept", "version": "1.0.0", "day": day}),
        "scan": ("/deployments/d1/scans", SCANNER, {"day": day, "packages": []}),
        "plan": ("/plans", OPS, {"day": day + 1, "slots": 3}),
        "refused": ("/releases", "feed-2", {"package": "kept", "version": "1.0.0", "day": day + 1}),
        "yank": ("/yanks", "feed-2", {"package": "kept", "version": "1.0.0", "day": day + 1}),
        "freeze": ("/freezes", "team-2", {"deployment_id": next(
            d for d, about in model.deployments.items() if about["team_id"] == "t1"),
            "from": day + 40, "until": day + 41, "day": day + 1}),
        "stale": ("/plans", OPS, {"day": 0, "slots": 3}),
        # These two would succeed if sent afresh: their causes are removed below.
        "unknown": ("/deployments/d2/scans", SCANNER,
                    {"day": day + 1, "packages": [{"package": "late", "version": "1.0.0"}]}),
        "path": ("/advisories/LATE/exploited", "feed-2", {"day": day + 1}),
    }
    first = {name: svc.post(path, token, body, key=f"key-{name}")
             for name, (path, token, body) in kept.items()}
    refused(first["unknown"], 409, "unknown_release")
    refused(first["path"], 404, "not_found")
    refused(svc.post("/plans", OPS, {"day": day + 2, "slots": -1}, key="key-body"), 422,
            "validation_failed")
    ok(svc.post("/releases", "feed-2", {"package": "late", "version": "1.0.0", "day": day + 1}),
       201)
    ok(svc.post("/advisories", "feed-2", advisory("LATE", "nowhere", day=day + 1)), 201)
    return {"model": model, "day": day + 1, "kept": kept, "first": first,
            "before": svc.snapshot(IDS, sorted(model.advisories)),
            "team": svc.exposures("team-2")}


def still_true(svc, history):
    model, day = history["model"], history["day"]
    assert svc.snapshot(IDS, sorted(model.advisories)) == history["before"]
    assert svc.exposures("team-2") == history["team"]
    for name, (path, token, body) in history["kept"].items():
        again, first = svc.post(path, token, body, key=f"key-{name}"), history["first"][name]
        assert (again.status_code, again.json()) == (first.status_code, first.json()), name
        refused(svc.post(path, token, {**body, "day": day + 5}, key=f"key-{name}"), 409,
                "idempotency_key_reuse")
    refused(svc.plan(day + 1, 1, key="key-body"), 409, "idempotency_key_reuse")      # D1
    assert svc.snapshot(IDS, sorted(model.advisories)) == history["before"]
    for old in (FEED, team_token("t1")):                    # old tokens stay unknown and taken
        refused(svc.get("/exposures", old), 401, "unauthenticated")
        refused(svc.new_token(old, day, role="feed"), 409, "token_taken")
    refused(svc.plan(day, 1), 409, "already_planned")
    refused(svc.plan(day - 1, 1), 409, "stale_time")
    refused(svc.post("/releases", "feed-2", {"package": "kept", "version": "1.0.0", "day": day}),
            409, "already_released")
    refused(svc.post("/yanks", "feed-2", {"package": "kept", "version": "1.0.0", "day": day}),
            409, "already_yanked")
    known = min(model.advisories)
    refused(svc.post("/advisories", "feed-2", {
        "advisory_id": known, "package": "p0", "ranges": [{"introduced": None, "fixed": None}],
        "severity": 1, "likelihood": 1, "day": day}), 409, "already_exists")


def goes_on(svc, history):
    """New work behaves as before: a scan opens and closes exposures, the next plan is made."""
    day = history["day"] + 1
    ok(svc.post("/advisories", "feed-2", {
        "advisory_id": "Z", "package": "kept", "ranges": [{"introduced": None, "fixed": "2.0.0"}],
        "severity": 90, "likelihood": 1, "day": day}), 201)
    ok(svc.scan("d1", {"kept": "1.0.0"}, day))
    like([e for e in svc.exposures() if e["advisory_id"] == "Z"],
         [{"deployment_id": "d1", "opened_day": day, "fix_by": day + 7}])
    ok(svc.plan(day, 1000), 201)


def test_a_kill_loses_nothing(svc, history):
    kill_and_start()
    again = Service()
    still_true(again, history)
    goes_on(again, history)
    kill_and_start()
    again.close()
    again = Service()
    assert again.summary()["day"] == history["day"] + 1
    still = again.post("/plans", OPS, history["kept"]["plan"][2], key="key-plan")
    assert still.json() == history["first"]["plan"].json()
    again.close()


def test_a_reset_and_an_import_survive_a_kill(svc, history):
    document = ok(svc.get("/_test/export"))
    ok(svc.reset(fleet()), 204)
    kill_and_start()
    again = Service()
    like(again.summary(), {"day": 0, "open_exposures": 0})
    refused(again.get("/deployments/d11", OPS), 404, "not_found")
    ok(again.send("POST", "/_test/import", body=document), 204)
    kill_and_start()
    again.close()
    again = Service()
    still_true(again, history)
    again.close()


def test_every_answered_write_survives_a_kill(svc):
    """Kill while 20 callers write: each write that was answered is there afterwards."""
    answered, stop = {}, threading.Event()

    def write(lane):
        n = 0
        while not stop.is_set():
            key = f"{lane}-{n}"
            try:
                answer = svc.release(f"lane{lane}", f"{n}.0.0", 0, key=key)
            except Exception:  # pylint: disable=broad-except
                return                                      # the kill cut this one off
            assert answer.status_code == 201
            answered[key] = (lane, n, answer.json())
            n += 1

    lanes = [threading.Thread(target=write, args=(lane,)) for lane in range(20)]
    for lane in lanes:
        lane.start()
    stop.wait(1.0)
    kill_and_start()
    stop.set()
    for lane in lanes:
        lane.join()
    assert len(answered) > 100
    again = Service()
    sample = sorted(answered)[::max(1, len(answered) // 1500)]
    sample += [max((k for k in answered if k.startswith(f"{lane}-")),
                   key=lambda k: answered[k][1]) for lane in range(20)]

    def check(key):
        lane, n, first = answered[key]
        refused(again.release(f"lane{lane}", f"{n}.0.0", 0), 409, "already_released")
        assert ok(again.release(f"lane{lane}", f"{n}.0.0", 0, key=key), 201) == first

    together([lambda k=k: check(k) for k in sample])
    again.close()


def test_a_fleet_goes_on_after_kills_and_imports(svc):
    """The model checks every day of a fleet whose service is killed and moved on the way:
    yanks, freezes, written forms and fix-by days all live on."""
    played = Play(svc, 41, slots=(1, 3, 1000))
    for day in range(36):
        if day in (8, 24):
            kill_and_start()
            svc.reconnect()
        if day in (16, 24):
            document = ok(svc.get("/_test/export"))
            ok(svc.reset(fleet()), 204)
            ok(svc.send("POST", "/_test/import", raw=json.dumps(document, sort_keys=True)), 204)
        played.play(1)
        if day % 8 == 0:
            played.compare_records()


@pytest.mark.parametrize("move", ["kill", "import", "import and kill"])
def test_yanks_and_freezes_still_hold(svc, move):
    """Their effect on later plans, not only their records, survives."""
    ok(svc.reset(fleet([deployment("d1"), deployment("d2", "t2")])), 204)
    p = ("heron", "libz")
    for version in ("1.0", "2.0", "3.0"):
        ok(svc.release(p, version), 201)
    ok(svc.advise("A1", p, [(None, "2.0")]), 201)
    for d in ("d1", "d2"):
        ok(svc.scan(d, {p: "1.0.0"}))
    ok(svc.yank(p, "2.0.0", 1))
    ok(svc.freeze("d1", 3, 4, 1, team_token("t1")), 201)
    ok(svc.freeze("d1", 6, 6, 1), 201)
    if "import" in move:
        document = ok(svc.get("/_test/export"))
        ok(svc.reset(fleet()), 204)
        ok(svc.send("POST", "/_test/import", body=document), 204)
    if "kill" in move:
        kill_and_start()
        svc.reconnect()
    refused(svc.yank(p, "2.0", 1), 409, "already_yanked")
    for day in range(2, 8):
        ups = ok(svc.plan(day, 1), 201)["plan"]["upgrades"]
        assert sorted((u["deployment_id"], u["version"]) for u in ups) == [
            (d, "3.0") for d in ("d1", "d2") if d == "d2" or day not in (3, 4, 6)], day


# --- export and import -------------------------------------------------------------------

def test_import_restores_everything(svc, history):
    document = ok(svc.get("/_test/export"))                 # no token: D10
    ok(svc.scan("d2", {}, history["day"] + 3))
    ok(svc.change("d3", history["day"] + 3, criticality=1, windows=[2]))
    ok(svc.new_token("feed-3", history["day"] + 3, role="feed"))
    ok(svc.reset(fleet()), 204)
    text = json.dumps(document, sort_keys=True, indent=1)   # D8: re-serialised by the client
    answer = svc.send("POST", "/_test/import", raw=text)
    assert answer.status_code == 204 and not answer.content
    still_true(svc, history)
    goes_on(svc, history)


def test_an_imported_service_plans_as_the_exporter_would(svc, history):
    document = ok(svc.get("/_test/export"))
    plans = []
    for _ in range(2):
        plans.append([ok(svc.plan(history["day"] + n, 4), 201) for n in range(1, 8)])
        ok(svc.send("POST", "/_test/import", body=document), 204)
    assert plans[0] == plans[1]


def test_an_export_of_a_fresh_service(svc):
    document = ok(svc.get("/_test/export"))
    ok(svc.release("libz", "1.0.0", 9), 201)
    ok(svc.send("POST", "/_test/import", body=document), 204)
    assert svc.summary()["day"] == 0
    ok(svc.release("libz", "1.0.0", 0), 201)


def leaves(node, path=()):
    if isinstance(node, dict):
        for name, part in node.items():
            yield from leaves(part, path + (name,))
    elif isinstance(node, list):
        for n, part in enumerate(node):
            yield from leaves(part, path + (n,))
    else:
        yield path, node


def altered(document):
    """Documents the service did not produce: one value changed, removed or added."""
    places = list(leaves(document))
    for path, value in places[::max(1, len(places) // 40)] + places[-1:]:
        other = copy.deepcopy(document)
        node = other
        for step in path[:-1]:
            node = node[step]
        node[path[-1]] = (not value if isinstance(value, bool) else value + 1
                          if isinstance(value, int) else (value or "") + "x")
        yield path, other
    for name in document:
        yield f"no {name}", {k: v for k, v in document.items() if k != name}
    yield "extra", {**document, "extra": 1}


def test_a_document_the_service_did_not_produce(svc, history):
    document = ok(svc.get("/_test/export"))
    assert isinstance(document, dict)
    accepted = [where for where, other in altered(document)
                if svc.send("POST", "/_test/import", body=other).status_code != 422]
    assert not accepted, f"imported after a change at {accepted[:5]}"
    text = json.dumps(document)
    for raw in ("", "null", "[]", "{}", "7", '"x"', "nonsense", text[:-1], text[:len(text) // 2],
                f"[{text}]", json.dumps(fleet())):
        refused(svc.send("POST", "/_test/import", raw=raw), 422, "validation_failed")
    still_true(svc, history)


@pytest.mark.parametrize("seed", (4500, 4501))
def test_the_memory_of_plans_survives(svc, seed):                           # D49
    """A plan may use earlier plans and what the scans said since. The same requests again,
    with kills, exports and imports between them, get the same plans word for word."""
    sent, plain_post = [], svc.post

    def keep(path, token, body=None, key=None, raw=None):
        answer = plain_post(path, token, body, key, raw)
        sent.append((path, token, body, answer))
        return answer
    svc.post = keep
    played = Play(svc, seed, count=20, slots=(2, 4, 6), rules=False)
    played.play(30, compare=False)
    plans = [a for path, _, _, a in sent if path == "/plans"]
    assert sum(len(a.json()["plan"]["upgrades"]) for a in plans) > 60
    ok(svc.reset(played.body), 204)
    made = 0
    for path, token, body, first in sent:
        again = plain_post(path, token, body)
        assert (again.status_code, again.content) == (first.status_code, first.content), (
            f"{path} on day {body['day']}, after {made} plans")
        if path == "/plans":
            made += 1
            if made % 9 == 4:
                kill_and_start()
                svc.reconnect()
            if made % 4 == 2:
                document = ok(svc.get("/_test/export"))
                ok(svc.reset(fleet()), 204)
                ok(svc.send("POST", "/_test/import", raw=json.dumps(document, sort_keys=True)),
                   204)
