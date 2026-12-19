"""§12: idempotency keys, replays of successes and refusals, reuse, concurrency."""
import json

import pytest

from support import (FEED, IN_FLIGHT, OPS, SCANNER, advisory, like, ok, refused, team_token,
                     together)
from test_s06_bodies import BODIES

ALL = {**BODIES, "tokens": ("/tokens", OPS, {"team_id": "t1", "token": "fresh", "day": 5}, 200)}


@pytest.fixture
def ready(svc):
    ok(svc.release("libz", "1.0.0", 2), 201)
    ok(svc.advise("A1", day=2), 201)
    ok(svc.scan("d3", {"libz": "1.0.0"}, 2))          # something to accept the risk of
    return svc


def everything(svc):
    return svc.snapshot(("d1", "d2", "d3"), ("A1",))


def same(a, b):
    assert (a.status_code, a.json()) == (b.status_code, b.json())


@pytest.mark.parametrize("name", ALL)
def test_key_lengths(ready, name):
    path, token, body, status = ALL[name]
    before = everything(ready)
    refused(ready.send("POST", path, token=token, body=body), 422, "validation_failed")
    for key in ("", "k" * 201):
        refused(ready.post(path, token, body, key=key), 422, "validation_failed")
    assert everything(ready) == before
    first = ready.post(path, token, body, key="k" * 200)
    ok(first, status)
    same(ready.post(path, token, body, key="k" * 200), first)


def test_key_of_one_character(ready):
    first = ready.release("libq", "1.0.0", 5, key="k")
    ok(first, 201)
    same(ready.release("libq", "1.0.0", 5, key="k"), first)


@pytest.mark.parametrize("name", ALL)
def test_a_repeat_returns_the_first_response(ready, name):
    """Also when the day has moved on, so the request itself would now be stale."""
    path, token, body, status = ALL[name]
    first = ready.post(path, token, body, key="K")
    ok(first, status)
    ok(ready.release("later", "1.0.0", 30), 201)
    before = everything(ready)
    same(ready.post(path, token, body, key="K"), first)
    shuffled = json.dumps(dict(reversed(body.items())), indent=3)           # D2
    same(ready.post(path, token, raw=shuffled, key="K"), first)
    assert everything(ready) == before


def test_a_repeated_scan_does_not_undo_a_later_one(ready):
    first = ready.scan("d1", {"libz": "1.0.0"}, 5, key="K")
    ok(first)
    ok(ready.scan("d1", {}, 6))
    same(ready.scan("d1", {"libz": "1.0.0"}, 5, key="K"), first)
    like(ready.deployment("d1"), {"packages": [], "last_scan_day": 6})
    assert ready.exposures(deployment_id="d1") == []


def test_a_repeated_flag_and_advisory_show_the_first_answer(ready):
    sent = advisory("A9", day=3)
    first = ready.post("/advisories", FEED, sent, key="K")
    ok(ready.flag("A9", 8))
    same(ready.post("/advisories", FEED, sent, key="K"), first)
    assert first.json()["advisory"]["exploited_day"] is None


def test_refusals_are_repeated_after_the_cause_is_gone(ready):
    ok(ready.release("tick", "1.0.0", 10), 201)
    refusals = {}

    def refuse(name, status, code, send):
        refusals[name] = (send, send())
        refused(refusals[name][1], status, code)

    refuse("stale", 409, "stale_time", lambda: ready.release("libq", "1.0.0", 9, key="r1"))
    refuse("released", 409, "already_released",
           lambda: ready.release("libz", "1.0.0", 11, key="r2"))
    refuse("unknown", 409, "unknown_release",
           lambda: ready.scan("d1", {"libq": "1.0.0"}, 10, key="r3"))
    refuse("taken", 409, "token_taken", lambda: ready.new_token(OPS, 10, role="feed", key="r4"))
    ok(ready.plan(10, 1), 201)
    refuse("planned", 409, "already_planned", lambda: ready.plan(10, 1, key="r5"))
    refuse("team", 404, "not_found", lambda: ready.new_token("zz", 10, team_id="nope", key="r6"))
    refuse("path", 404, "not_found", lambda: ready.flag("A5", 10, key="r7"))                  # D1
    refuse("body", 422, "validation_failed",
           lambda: ready.post("/plans", OPS, {"day": 12, "slots": -1}, key="r8"))            # D1
    ok(ready.release("libq", "1.0.0", 10), 201)
    ok(ready.advise("A5", day=10), 201)
    before = everything(ready)
    for send, first in refusals.values():
        same(send(), first)
    assert everything(ready) == before
    refused(ready.plan(12, 1, key="r8"), 409, "idempotency_key_reuse")                        # D1


def test_reuse_of_a_key(ready):
    ok(ready.release("libq", "1.0.0", 5, key="K"), 201)
    before = everything(ready)
    for answer in (ready.release("libq", "1.0.1", 5, key="K"),
                   ready.release("libq", "1.0.0", 6, key="K"),
                   ready.advise("A2", day=5, key="K"),
                   ready.flag("A1", 5, key="K"),
                   ready.release("libq", "2.0.0", 1, key="K")):       # before stale_time
        refused(answer, 409, "idempotency_key_reuse")
    assert everything(ready) == before
    same(ready.release("libq", "1.0.0", 5, key="K"), ready.release("libq", "1.0.0", 5, key="K"))
    ok(ready.flag("A1", 5, key="K2"))
    ok(ready.advise("A3", day=5), 201)
    refused(ready.flag("A3", 5, key="K2"), 409, "idempotency_key_reuse")   # same body, other path
    ok(ready.scan("d1", {}, 5, key="S"))
    refused(ready.scan("d2", {}, 5, key="S"), 409, "idempotency_key_reuse")


def test_keys_belong_to_the_caller(ready):
    ok(ready.release("libq", "1.0.0", 5, key="K"), 201)
    ok(ready.scan("d1", {}, 5, key="K"))
    ok(ready.plan(5, 1, key="K"), 201)


def test_keys_survive_a_new_token(ready):
    first = ready.release("libq", "1.0.0", 5, key="K")
    change = ready.new_token("feed-2", 6, role="feed", key="T")
    ok(change)
    body = {"package": "libq", "version": "1.0.0", "day": 5}
    refused(ready.post("/releases", FEED, body, key="K"), 401, "unauthenticated")
    same(ready.post("/releases", "feed-2", body, key="K"), first)
    refused(ready.post("/releases", "feed-2", {**body, "version": "1.0.1"}, key="K"), 409,
            "idempotency_key_reuse")
    same(ready.new_token("feed-2", 6, role="feed", key="T"), change)      # not token_taken


def test_a_401_or_403_uses_no_key(ready):
    body = {"day": 5, "slots": 1}
    refused(ready.post("/plans", "nobody", body, key="K"), 401, "unauthenticated")
    refused(ready.post("/plans", FEED, body, key="K"), 403, "forbidden")
    ok(ready.release("libq", "1.0.0", 5, key="K"), 201)
    ok(ready.plan(5, 1, key="K"), 201)


# --- at the same time --------------------------------------------------------------------

@pytest.mark.parametrize("name", ALL)
def test_fifty_copies_at_once(ready, name):
    path, token, body, status = ALL[name]
    answers = together([lambda: ready.post(path, token, body, key="K")] * IN_FLIGHT)
    ok(answers[0], status)
    for answer in answers:
        same(answer, answers[0])


@pytest.mark.parametrize("name,refusal", [("releases", "already_released"),
                                          ("advisories", "already_exists"),
                                          ("exploited", "already_exploited"),
                                          ("plans", "already_planned"), ("tokens", "token_taken"),
                                          ("yanks", "already_yanked"),
                                          ("withdrawal", "withdrawn")])
def test_fifty_rivals_one_wins(ready, name, refusal):
    """The same request under 50 different keys takes effect once."""
    path, token, body, status = ALL[name]
    answers = together([lambda: ready.post(path, token, body)] * IN_FLIGHT)
    assert sorted(a.status_code for a in answers) == [status] + [409] * (IN_FLIGHT - 1)
    assert {a.json()["error"]["code"] for a in answers if a.status_code == 409} == {refusal}


def test_reads_never_see_half_a_scan(ready):
    """d1 moves between two exposures and none; a read sees both or neither. d3 has one."""
    ok(ready.release("libq", "1.0.0", 5), 201)
    ok(ready.advise("A2", "libq", day=5), 201)
    states = ({"libz": "1.0.0", "libq": "1.0.0"}, {})

    def write(n):
        return lambda: ready.scan("d1", states[n % 2], 5).status_code

    def read():
        got = ready.summary()
        return (got["open_exposures"], got["risk"])

    results = together([write(n) if n % 2 else read for n in range(400)])
    seen = {r for r in results if isinstance(r, tuple)}
    assert seen <= {(1, 50), (3, 50 + 2 * 3 * 50)}, seen
    assert {r for r in results if not isinstance(r, tuple)} == {200}


def test_the_day_never_falls_under_load(ready):
    """Rising days sent at once: each is accepted or stale, and the highest accepted wins."""
    answers = together([lambda d=d: (d, ready.release("p", f"{d}.0.0", d).status_code)
                        for d in range(10, 210)])
    assert {s for _, s in answers} <= {201, 409}
    assert ready.summary()["day"] == max(d for d, s in answers if s == 201) == 209


def test_teams_have_no_writes_to_key(ready):
    refused(ready.post("/plans", team_token("t1"), {"day": 5, "slots": 1}, key="K"), 403,
            "forbidden")
    ok(ready.post("/deployments/d1/scans", SCANNER, {"day": 5, "packages": []}, key="K"))
