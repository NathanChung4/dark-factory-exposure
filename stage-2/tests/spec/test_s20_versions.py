"""Stage 2, Versions: what is a version, and the order of each ecosystem, seen through
releases, ranges and exposures. `versions.py` is an implementation of the text of its own."""
import random

import pytest

import versions
from support import (FEED, SCANNER, advisory, deployment, fleet, like, ok, recorded, refused)
from versions import CRANE, ECOSYSTEMS, HERON, PLAIN, WREN

VALID = {
    PLAIN: ["0.0.0", "999999999.0.1", "1.10.0"],
    WREN: ["1.4.0", "1.4.0-rc.2", "1.4.0+exp.7", "1.4.0-rc.2+exp.7", "0.0.0-0", "1.0.0--",
           "1.0.0-1-2", "1.0.0-01a", "1.0.0-0-0", "1.0.0+007", "1.0.0+1234567890", "1.0.0+a-b.-",
           "1.0.0-999999999", "999999999.999999999.999999999-x", "1.0.0-1234567890a",
           "1.0.0-" + "a" * 58, "1.0.0+" + "0" * 58],
    HERON: ["2.0", "1.4.2", "1!0.3", "2.0rc1", "2.0.post3", "3.1.dev0", "7", "1.2.3.4.5", "0!0",
            "999999999!999999999", "1a0", "1b999999999", "1.2.3.4.5.post0"],
    CRANE: ["1.2", "1.2-3", "2:0.9~rc1-1", "1.10+dfsg.1", "007", "1-0", "1a", "1~", "1.", "1+",
            "1-~", "1-a", "1-+.~", "0:1", "999999999:1", "000000001.2", "123456789a123456789",
            "1" + "a" * 63],
}
INVALID = {
    PLAIN: ["1.0", "1.0.0-rc1", "1!1.0.0", "1.0.0+b"],
    WREN: ["1.0", "1", "1.0.0.0", "01.0.0", "1.00.0", "1.0.0-", "1.0.0+", "1.0.0-a..b", "1.0.0-.a",
           "1.0.0-a.", "1.0.0-01", "1.0.0-00", "1.0.0-a.01", "1.0.0-1234567890", "1.0.0+a+b",
           "1.0.0-a_b", "1.0.0+a..b", "1.0.0-+b", "1.0.0-\u00e9", "1.0.0-\u0661", "1234567890.0.0",
           "v1.0.0", "1.0.0 ", "1.0.0\n", "1.0.0-a\n", "1.0.0-" + "a" * 59, "1.0.0+" + "0" * 59],
    HERON: ["", "1.2.3.4.5.6", "01", "1.00", "1.", ".1", "1..2", "1!", "!1", "1!2!3", "01!1", "1:2",
            "1.0a", "1.0rc", "1.0.post", "1.0.dev", "1.0a01", "1.0.a1", "1.0post1", "1.0dev1",
            "1.0c1", "1.0-1", "1.0a1.dev1", "1.0.post1.dev1", "1.0a1b1", "1.0A1", "1.0RC1",
            "1.0.POST1", "1.0+local", "1234567890", "1.0a1234567890", "1234567890!1", "\u0661.0",
            "1.0\n", " 1.0", "v1.0"],
    CRANE: ["", "a", "a1", ".1", "~1", "-1", "1-", "1--1", "1-1-1", ":1", "1:", "1:2:3", "01:1",
            "a:1", "1:a", "1!1", "1_0", "1 0", "1.0\n", "1234567890", "0000000001", "1.1234567890",
            "1-1234567890", "1a0000000000", "1234567890:1", "\u0661", "1\u00e9", "1" + "a" * 64],
}


@pytest.mark.parametrize("ecosystem", ECOSYSTEMS)
def test_the_grammar(svc, ecosystem):
    """Each valid text is taken and echoed as written; each other one is 422 wherever a version
    is expected."""
    wrong = []
    for n, text in enumerate(VALID[ecosystem]):
        assert versions.parse(ecosystem, text) is not None, text
        answer = svc.release((ecosystem, f"p{n}"), text)
        if answer.status_code != 201 or answer.json()["release"]["version"] != text:
            wrong.append((text, answer.text))
    ok(svc.release((ecosystem, "libz"), VALID[ecosystem][0]), 201)
    for text in INVALID[ecosystem] + ["9" * 65, None, 1, 1.5]:
        assert not isinstance(text, str) or versions.parse(ecosystem, text) is None, text
        where = {"ecosystem": ecosystem, "package": "libz"}
        for path, token, body in (
                ("/releases", FEED, {**where, "version": text, "day": 0}),
                ("/yanks", FEED, {**where, "version": text, "day": 0}),
                ("/deployments/d1/scans", SCANNER,
                 {"packages": [{**where, "version": text}], "day": 0}),
                ("/advisories", FEED, advisory("A1", (ecosystem, "libz"), [(text, None)])),
                ("/advisories", FEED, advisory("A1", (ecosystem, "libz"), [(None, text)]))):
            if text is None and path == "/advisories":
                continue
            answer = svc.post(path, token, body)
            if answer.status_code != 422:
                wrong.append((path, text, answer.text))
    assert not wrong


@pytest.mark.parametrize("ecosystem", ECOSYSTEMS)
def test_random_texts(svc, ecosystem):
    """Texts a character or two away from a version: accepted exactly when they are one."""
    rng = random.Random(f"grammar {ecosystem}")
    letters = {PLAIN: "0019.", WREN: "0019.-+aZ", HERON: "0019.!abrc", CRANE: "0019.:-+~aZ"}
    wrong, valid = [], 0
    for n in range(400):
        text = list(versions.generate(rng, ecosystem))
        for _ in range(rng.choice([1, 1, 2, 3])):
            at = rng.randrange(len(text) + 1)
            if rng.random() < 0.6 or not text:
                text.insert(at, rng.choice(letters[ecosystem]))
            else:
                del text[min(at, len(text) - 1)]
        text = "".join(text)
        want = versions.parse(ecosystem, text) is not None
        valid += want
        got = svc.release((ecosystem, f"p{n}"), text).status_code
        if got != (201 if want else 422):
            wrong.append((text, got))
    assert not wrong
    assert 40 < valid < 360, valid


CHAINS = {          # oldest first; the members of a tuple are the same version
    PLAIN: ["0.0.9", "0.0.10", "0.9.0", "0.10.0", "1.0.0", "2.0.0", "10.0.0"],
    WREN: [("1.4.0--", "1.4.0--+b"), "1.4.0-1-2", "1.4.0-A", "1.4.0-a", "1.4.0-a.b", "1.4.0-a.b.c",
           "1.4.0-a.1", "1.4.0-a.2", "1.4.0-a.10", "1.4.0-aa", "1.4.0-rc", "1.4.0-rc.x",
           "1.4.0-rc.2",
           "1.4.0-0", "1.4.0-2", "1.4.0-2.a", "1.4.0-2.1", "1.4.0-11",
           ("1.4.0", "1.4.0+exp.7", "1.4.0+0"), "1.4.1-a", "1.4.1", "1.10.0-a", "1.10.0"],
    HERON: ["0.9", "1.0.dev0", "1.0.dev1", "1.0.dev10", "1.0a0", "1.0a2", "1.0a10", "1.0b0",
            "1.0rc0", "1.0rc1",
            ("1", "1.0", "1.0.0", "1.0.0.0.0", "0!1.0"), "1.0.post0", ("1.post3", "1.0.0.post3"),
            "1.0.0.0.1.dev0", "1.0.0.0.1", "1.2", "1.10", "2", ("1!0", "1!0.0"), "1!0.3", "2!0"],
    CRANE: ["0.9", "1~~", "1~~a", "1~", "1~rc1", "1~rc2", "1~rc10", "1~.", "1-~",
            ("1", "01", "0:1", "1-0", "1-00", "0:01-0"), "1-0a", "1-0.", "1-1~", "1-1", "1-2",
            "1-10", "1-A", "1-a", "1-.", "1-+", "1A", "1Z", "1a", "1a1", "1aa", "1z", "1.~",
            ("1.", "1.0", "1.00"), "1.0a", "1.0.", "1.0+", "1.1", "1.2", "1.10", "1.a", "1..",
            "1.+",
            "1+", "1+dfsg", "1+.", "1++", "2", "10", "1:0~", "1:0", "2:0"],
}


@pytest.mark.parametrize("ecosystem", ECOSYSTEMS)
def test_the_order_of_chosen_versions(blank, ecosystem):
    chain = [c if isinstance(c, tuple) else (c,) for c in CHAINS[ecosystem]]
    for a, b in zip(chain, chain[1:]):              # the oracle agrees with the chain
        assert versions.older(ecosystem, a[0], b[0]), (a, b)
        assert all(versions.same(ecosystem, a[0], other) for other in a)
    check_order(blank, ecosystem, [text for group in chain for text in group])


@pytest.mark.parametrize("seed", range(3))
@pytest.mark.parametrize("ecosystem", ECOSYSTEMS)
def test_the_order_of_random_versions(blank, ecosystem, seed):
    rng = random.Random(f"order {ecosystem} {seed}")
    check_order(blank, ecosystem, sorted({versions.generate(rng, ecosystem) for _ in range(90)}))


def check_order(svc, ecosystem, texts):
    """One deployment runs each text and one advisory ends at each, so the open exposures
    are the result of comparing every pair, once from above and once from below."""
    p = (ecosystem, "libz")
    ids = [f"d{n:03}" for n in range(len(texts))]
    ok(svc.reset(fleet([deployment(d) for d in ids])), 204)
    known = []
    for text in texts:
        seen = any(versions.same(ecosystem, text, other) for other in known)
        refused(svc.release(p, text), 409, "already_released") if seen else \
            ok(svc.release(p, text), 201)
        known += [] if seen else [text]
    for d, text in zip(ids, texts):
        got = ok(svc.scan(d, {p: text}))["deployment"]
        like(got, {"packages": recorded({p: text})})            # as the scan wrote it
    for n, text in enumerate(texts):
        ok(svc.advise(f"B{n:03}", p, [(None, text)]), 201)      # runs something older
        ok(svc.advise(f"F{n:03}", p, [(text, None)]), 201)      # runs it or something newer
    got = {(e["deployment_id"], e["advisory_id"]) for e in svc.exposures()}
    wrong = []
    for d, runs in zip(ids, texts):
        for n, text in enumerate(texts):
            before = versions.older(ecosystem, runs, text)
            if ((d, f"B{n:03}") in got, (d, f"F{n:03}") in got) != (before, not before):
                wrong.append(f"{runs} {'<' if before else '>='} {text}")
    assert not wrong, f"{len(wrong)} pairs compared wrongly: {wrong[:8]}"


@pytest.mark.parametrize("ecosystem,low,high", [
    (WREN, "1.0.0+a", "1.0.0+b"), (HERON, "1.0", "0!1.0.0"), (CRANE, "1.0-0", "0:1.00"),
    (WREN, "1.0.0", "1.0.0-rc.1"), (HERON, "1!0.1", "9.0"), (CRANE, "1.0", "1.0~rc1")])
def test_a_range_must_begin_before_it_ends(svc, ecosystem, low, high):
    """`introduced` is older than `fixed` in the ecosystem's order: the same version is not."""
    refused(svc.advise("A1", (ecosystem, "libz"), [(low, high)]), 422, "validation_failed")
    ok(svc.advise("A1", (ecosystem, "libz"), [(high, None)]), 201)
