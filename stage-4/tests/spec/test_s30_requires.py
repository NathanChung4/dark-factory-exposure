"""Stage 3, Requirements: what a release may require, and what its record shows."""
import pytest

from support import FEED, kill_and_start, like, needs, ok, refused
from versions import CRANE, ECOSYSTEMS, HERON, PLAIN, WREN

NEW = ("wren", "app")
GOOD = {"package": "libz", "range": {"introduced": "1.2.0", "fixed": "2.0.0"}}


def publish(svc, requires, version="2.1.0", p=NEW, day=3, key=None):
    return svc.post("/releases", FEED, {"ecosystem": p[0], "package": p[1], "version": version,
                                        "day": day, "requires": requires}, key)


def test_the_record_shows_what_was_sent(svc):
    """No package it names has a release, and the order is the publisher's."""
    sent = needs(("zeta", "1.2.0", "2.0.0"), ("alpha", None, "0.1.0-rc.1"), ("mid", "3.0.0", None),
                 ("beta", None, None))
    got = ok(publish(svc, sent, key="K"), 201)["release"]
    like(got, {"ecosystem": "wren", "package": "app", "version": "2.1.0", "day": 3,
               "requires": sent})
    assert ok(publish(svc, sent, key="K"), 201)["release"] == got
    kill_and_start()
    svc.reconnect()
    assert ok(publish(svc, sent, key="K"), 201)["release"] == got
    refused(publish(svc, sent[:2], key="K"), 409, "idempotency_key_reuse")


def test_a_release_without_requires_shows_an_empty_list(svc):
    assert ok(svc.release("app", "1.0.0"), 201)["release"]["requires"] == []
    assert ok(svc.release("app", "1.1.0", requires=()), 201)["release"]["requires"] == []
    assert ok(svc.release((HERON, "app"), "1.0"), 201)["release"]["requires"] == []


@pytest.mark.parametrize("ecosystem,low,high", [
    (PLAIN, "1.9.0", "1.10.0"), (WREN, "1.0.0-rc.1+b", "1.0.0+a"), (HERON, "1", "0!1.0.0.post1"),
    (HERON, "1.0.dev3", "1"), (CRANE, "0:1.0~rc1-01", "1.0-0"), (CRANE, "9", "1:0")])
def test_ranges_are_read_in_the_ecosystems_order(svc, ecosystem, low, high):
    """Accepted one way round and kept as written; refused the other way, or with equal ends."""
    p = (ecosystem, "app")
    version = {PLAIN: "1.0.0", WREN: "1.0.0", HERON: "1.0", CRANE: "1.0"}[ecosystem]
    for ends in ((high, low), (low, low)):
        refused(publish(svc, needs(("libz", *ends)), version, p), 422, "validation_failed")
    sent = needs(("libz", low, high))
    like(ok(publish(svc, sent, version, p), 201)["release"], {"requires": sent})


def test_the_same_version_written_twice_is_an_empty_range(svc):
    for e, a, b, v in ((HERON, "1.0", "1", "1"), (WREN, "1.0.0+a", "1.0.0", "1.0.0"),
                       (CRANE, "1.0-0", "0:1.0", "1")):
        refused(publish(svc, needs(("libz", a, b)), v, (e, "app")), 422, "validation_failed")


def test_a_version_of_another_ecosystem(svc):
    for e, bad, v in ((PLAIN, "1.0", "1.0.0"), (WREN, "1.0", "1.0.0"), (HERON, "1:1.0", "1.0"),
                      (CRANE, "1!1", "1.0")):
        for ends in ((None, bad), (bad, None)):
            refused(publish(svc, needs(("libz", *ends)), v, (e, "app")), 422,
                    "validation_failed")


def test_up_to_ten(svc):
    ten = needs(*((f"lib{n}", None, None) for n in range(10)))
    refused(publish(svc, [*ten, *needs(("one-more", None, None))]), 422, "validation_failed")
    like(ok(publish(svc, ten), 201)["release"], {"requires": ten})


def test_names_at_the_limits(svc):
    sent = needs(("a" * 64, None, None), ("0", None, None), ("a-b--c", None, None))
    like(ok(publish(svc, sent), 201)["release"], {"requires": sent})


@pytest.mark.parametrize("ecosystem", ECOSYSTEMS)
def test_its_own_package_and_a_package_twice(svc, ecosystem):      # D24
    version = "1.0.0" if ecosystem in (PLAIN, WREN) else "1.0"
    p = (ecosystem, "app")
    refused(publish(svc, needs(("app", None, None)), version, p), 422, "validation_failed")
    refused(publish(svc, needs(("liba", None, None), ("app", None, version)), version, p), 422,
            "validation_failed")
    refused(publish(svc, needs(("liba", None, version), ("libb", None, None),
                               ("liba", version, None)), version, p), 422, "validation_failed")
    assert svc.summary()["day"] == 0
    ok(publish(svc, needs(("liba", None, None)), version, p), 201)


def test_a_release_already_there_keeps_what_it_requires(svc):
    """A second release of the version is refused and does not change the first."""
    ok(svc.release((WREN, "libz"), "1.0.0"), 201)
    ok(publish(svc, needs(("libz", None, None)), "1.0.0", day=0), 201)
    refused(publish(svc, [], "1.0.0+again", day=0), 409, "already_released")
    refused(publish(svc, None, "1.0.0", day=0), 422, "validation_failed")
    ok(svc.advise("A1", (WREN, "libz"), [(None, None)]), 201)
    ok(svc.scan("d2", {(WREN, "libz"): "1.0.0", (WREN, "app"): "1.0.0"}))
    like(svc.exposures(), [{"via": ["app"]}])
