"""Stage 2, Freezes."""
import pytest

from support import (FEED, OPS, SCANNER, deployment, fleet, like, ok, refused, team_token)

T1, T2 = team_token("t1"), team_token("t2")


@pytest.fixture
def exposed(svc):
    """d1 (t1) and d2 (t2), open every day, each exposed with an upgrade that closes it."""
    ok(svc.reset(fleet([deployment("d1"), deployment("d2", "t2")])), 204)
    for version in ("1.0.0", "2.0.0"):
        ok(svc.release("libz", version), 201)
    ok(svc.advise("A1"), 201)
    for d in ("d1", "d2"):
        ok(svc.scan(d, {"libz": "1.0.0"}))
    return svc


def planned(svc, day):
    return sorted(u["deployment_id"] for u in
                  ok(svc.plan(day, 1000), 201)["plan"]["upgrades"])


def frozen_days(svc, days, d="d1"):
    """The days of `days` on which the plan leaves `d` out; d2 is never left out with it."""
    out = []
    for day in days:
        got = planned(svc, day)
        assert "d2" in got
        out += [] if d in got else [day]
    return out


@pytest.mark.parametrize("token", [OPS, T1])
def test_a_freeze_from_its_first_day_to_its_last(exposed, token):
    answer = ok(exposed.freeze("d1", 12, 15, 10, token), 201)
    like(answer["freeze"], {"deployment_id": "d1", "from": 12, "until": 15, "day": 10})
    assert exposed.summary()["day"] == 10
    assert frozen_days(exposed, range(10, 18)) == [12, 13, 14, 15]


def test_a_freeze_of_one_day_that_starts_today(exposed):
    ok(exposed.freeze("d1", 3, 3, 3), 201)
    assert frozen_days(exposed, range(3, 6)) == [3]


def test_freezes_add_up(exposed):
    """Overlapping, nested, repeated and separate freezes: frozen on every day of each."""
    for first, last in ((5, 9), (2, 3), (6, 7), (8, 11), (14, 14), (14, 14)):
        ok(exposed.freeze("d1", first, last, 1), 201)
    assert frozen_days(exposed, range(1, 17)) == [2, 3, 5, 6, 7, 8, 9, 10, 11, 14]


def test_a_frozen_deployment_is_left_out_whatever_its_windows(exposed):
    ok(exposed.freeze("d1", 5, 8, 0), 201)
    ok(exposed.change("d1", 6, windows=[6, 0, 1]))
    assert frozen_days(exposed, range(6, 10)) == [6, 7, 8, 9]          # day 9 is no window


def test_a_freeze_changes_plans_only(exposed):                           # D18
    before = exposed.snapshot(("d1", "d2"), ("A1",))
    ok(exposed.freeze("d1", 0, 200), 201)
    assert exposed.snapshot(("d1", "d2"), ("A1",)) == before
    ok(exposed.scan("d1", {"libz": "2.0.0"}, 5))                         # its team may still deploy
    ok(exposed.scan("d1", {"libz": "1.0.0"}, 6))
    like(exposed.exposures(deployment_id="d1"), [{"opened_day": 6, "fix_by": 96}])
    ok(exposed.release("tick", "1.0.0", 97), 201)
    like(exposed.summary(), {"overdue": 2, "risk": 2 * 3 * 50 * 5})


def test_a_freeze_over_a_plan_already_made(exposed):
    first = exposed.plan(4, 9, key="P")
    assert len(ok(first, 201)["plan"]["upgrades"]) == 2
    ok(exposed.freeze("d1", 4, 5, 4), 201)
    assert exposed.plan(4, 9, key="P").content == first.content
    assert frozen_days(exposed, range(5, 8)) == [5]


def test_who_may_freeze(exposed):
    for token in (FEED, SCANNER):
        refused(exposed.freeze("d1", 2, 3, 1, token), 403, "forbidden")
    refused(exposed.freeze("d1", 2, 3, 1, "nobody"), 401, "unauthenticated")
    refused(exposed.freeze("d1", 2, 3, 1, T2), 404, "not_found")
    refused(exposed.freeze("d2", 2, 3, 1, T1), 404, "not_found")
    for token in (OPS, T1):
        refused(exposed.freeze("nope", 2, 3, 1, token), 404, "not_found")
    assert exposed.summary()["day"] == 0
    assert frozen_days(exposed, range(1, 5)) == []


def test_bounds(exposed):
    for first, last, day in ((4, 9, 5), (5, 4, 5), (9, 8, 5), (0, 9, 5)):
        refused(exposed.freeze("d1", first, last, day), 422, "validation_failed")    # D16
    refused(exposed.freeze("nope", 4, 9, 5), 422, "validation_failed")
    assert exposed.summary()["day"] == 0
    assert frozen_days(exposed, range(4, 11)) == []


def test_a_repeated_freeze(exposed):
    first = exposed.freeze("d1", 5, 6, 2, T1, key="K")
    ok(first, 201)
    assert exposed.freeze("d1", 5, 6, 2, T1, key="K").content == first.content
    refused(exposed.freeze("d1", 5, 7, 2, T1, key="K"), 409, "idempotency_key_reuse")
    ok(exposed.freeze("d1", 9, 9, 2, OPS, key="K"), 201)          # another caller, its own key
    ok(exposed.freeze("d2", 20, 20, 2, T2, key="K"), 201)
    lost = exposed.freeze("d2", 7, 7, 2, T1, key="L")
    refused(lost, 404, "not_found")
    ok(exposed.new_token("team-2", 2, team_id="t1"))
    assert exposed.freeze("d1", 5, 6, 2, "team-2", key="K").content == first.content
    assert exposed.freeze("d2", 7, 7, 2, "team-2", key="L").content == lost.content
    assert frozen_days(exposed, range(2, 11)) == [5, 6, 9]
