"""§5: new tokens."""
import pytest

from support import FEED, OPS, SCANNER, like, ok, refused, team_token

T1, T2 = team_token("t1"), team_token("t2")


def test_new_token_for_each_role(svc):
    for role, old, call in (
            ("feed", FEED, lambda t: svc.post("/releases", t, {"package": "a" + t[-1],
                                                               "version": "1.0.0", "day": 5})),
            ("scanner", SCANNER, lambda t: svc.post("/deployments/d1/scans", t,
                                                    {"day": 5, "packages": []}))):
        ok(call(old), 201 if role == "feed" else 200)
        answer = svc.new_token(f"{role}-2", 5, role=role)
        token = ok(answer)["token"]
        like(token, {"role": role, "day": 5})
        assert f"{role}-2" not in answer.text          # "does not repeat the token"
        refused(call(old), 401, "unauthenticated")
        ok(call(f"{role}-2"), 201 if role == "feed" else 200)
    assert svc.summary()["day"] == 5


def test_new_token_for_a_team(svc):
    answer = svc.new_token("team-2", 12, team_id="t1")
    like(ok(answer)["token"], {"team_id": "t1", "day": 12})
    assert "team-2" not in answer.text
    refused(svc.get("/deployments/d1", T1), 401, "unauthenticated")
    ok(svc.get("/deployments/d1", "team-2"))
    refused(svc.get("/deployments/d2", "team-2"), 404, "not_found")
    ok(svc.get("/deployments/d2", T2))
    assert svc.summary()["day"] == 12


def test_a_token_held_or_once_held_is_taken(svc):
    ok(svc.new_token("feed-2", 1, role="feed"))
    for token in (FEED, "feed-2", SCANNER, OPS, T1, T2):
        refused(svc.new_token(token, 1, role="feed"), 409, "token_taken")
        refused(svc.new_token(token, 1, team_id="t1"), 409, "token_taken")
    ok(svc.get("/exposures", T1))


GOOD = {"role": "feed", "token": "fresh", "day": 3}


@pytest.mark.parametrize("body", [
    {"token": "fresh", "day": 3},
    {**GOOD, "team_id": "t1"},
    {**GOOD, "role": "ops"},
    {**GOOD, "role": "team"},
    {**GOOD, "role": "Feed"},
    {**GOOD, "role": None},
    {**GOOD, "role": 1},
    {"team_id": None, "token": "fresh", "day": 3},
    {"team_id": 1, "token": "fresh", "day": 3},
    {"team_id": "a b", "token": "fresh", "day": 3},
    {"role": "feed", "day": 3},
    {**GOOD, "token": ""},
    {**GOOD, "token": None},
    {**GOOD, "token": 5},
    {"role": "feed", "token": "fresh"},
    {**GOOD, "day": -1},
    {**GOOD, "day": "3"},
    {**GOOD, "extra": 1},
])
def test_bad_token_bodies(svc, body):
    refused(svc.post("/tokens", OPS, body), 422, "validation_failed")
    refused(svc.get("/summary", "fresh"), 401, "unauthenticated")
    assert svc.summary()["day"] == 0
    ok(svc.release("libz", "1.0.0"), 201)


def test_unknown_team(svc):
    refused(svc.new_token("fresh", 3, team_id="nope"), 404, "not_found")
    assert svc.summary()["day"] == 0
    ok(svc.new_token("fresh", 0, team_id="t1"))         # the refusal did not use the token up
