"""The four ecosystems' versions, written from the stage 2 text alone: what is a version,
which of two is older, and other ways to write the same one."""
from __future__ import annotations

import functools
import itertools
import re

PLAIN, WREN, HERON, CRANE = ECOSYSTEMS = ("plain", "wren", "heron", "crane")
NUMBER = r"(0|[1-9][0-9]{0,8})"
WORDS = r"[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*"
SUFFIXES = (".dev", "a", "b", "rc", "", ".post")            # oldest first


@functools.lru_cache(maxsize=None)
def parse(ecosystem, text):
    """The parts of a version that order it, or None for text that is not one."""
    if len(text) > 64:
        return None
    if ecosystem == PLAIN:
        m = re.fullmatch(rf"{NUMBER}\.{NUMBER}\.{NUMBER}", text)
        return m and tuple(map(int, m.groups()))
    if ecosystem == WREN:
        m = re.fullmatch(rf"{NUMBER}\.{NUMBER}\.{NUMBER}(?:-({WORDS}))?(?:\+{WORDS})?", text)
        if not m:
            return None
        before = m[4].split(".") if m[4] else None
        if before and any(re.fullmatch("[0-9]+", w) and not re.fullmatch(NUMBER, w)
                          for w in before):
            return None
        return tuple(map(int, m.groups()[:3])), before
    if ecosystem == HERON:
        m = re.fullmatch(rf"(?:{NUMBER}!)?({NUMBER}(?:\.{NUMBER}){{0,4}})"
                         rf"(?:(a|b|rc|\.post|\.dev){NUMBER})?", text)
        if not m:
            return None
        release = [int(n) for n in m[2].split(".")]
        return (int(m[1] or 0), release + [0] * (5 - len(release)),
                SUFFIXES.index(m[5] or ""), int(m[6] or 0))
    m = re.fullmatch(rf"(?:{NUMBER}:)?([0-9][0-9A-Za-z.+~]*)(?:-([0-9A-Za-z.+~]+))?", text)
    if not m or re.search("[0-9]{10}", (m[2] + "-" + (m[3] or ""))):
        return None
    return int(m[1] or 0), m[2], m[3] or "0"


def _sign(a, b):
    return (a > b) - (a < b)


def _wren_identifier(a, b):
    digits = a.isdigit(), b.isdigit()
    if digits == (True, True):
        return _sign(int(a), int(b))
    return _sign(*digits) or _sign(a, b)        # numeric is newer than alphanumeric


def _crane_character(a, b):
    """`~`, the end of the run (""), letters, `.`, `+`, oldest first."""
    ranks = [("~", "", "letter", ".", "+").index("letter" if c.isalpha() else c) for c in (a, b)]
    return _sign(*ranks) or _sign(a, b)


def _crane_part(a, b):
    runs = [re.findall(r"([^0-9]*)([0-9]*)", part) for part in (a, b)]
    for (text_a, digits_a), (text_b, digits_b) in itertools.zip_longest(*runs, fillvalue=("", "")):
        for c, d in itertools.zip_longest(text_a, text_b, fillvalue=""):
            if _crane_character(c, d):
                return _crane_character(c, d)
        if _sign(int(digits_a or 0), int(digits_b or 0)):
            return _sign(int(digits_a or 0), int(digits_b or 0))
    return 0


@functools.lru_cache(maxsize=None)
def compare(ecosystem, a, b):
    """-1 when `a` is older than `b`, 0 when they are the same version, else 1."""
    x, y = parse(ecosystem, a), parse(ecosystem, b)
    assert x is not None and y is not None, (ecosystem, a, b)
    if ecosystem in (PLAIN, HERON):
        return _sign(x, y)
    if ecosystem == CRANE:
        return _sign(x[0], y[0]) or _crane_part(x[1], y[1]) or _crane_part(x[2], y[2])
    if x[0] != y[0]:
        return _sign(x[0], y[0])
    if x[1] is None or y[1] is None:
        return _sign(x[1] is None, y[1] is None)
    return next(filter(None, map(_wren_identifier, x[1], y[1])), _sign(len(x[1]), len(y[1])))


def older(ecosystem, a, b):
    return compare(ecosystem, a, b) < 0


def same(ecosystem, a, b):
    return compare(ecosystem, a, b) == 0


def ordered(ecosystem, texts):
    return sorted(texts, key=functools.cmp_to_key(functools.partial(compare, ecosystem)))


def inside(ecosystem, version, ranges):
    return any((r["introduced"] is None or not older(ecosystem, version, r["introduced"]))
               and (r["fixed"] is None or older(ecosystem, version, r["fixed"])) for r in ranges)


# --- generated versions ------------------------------------------------------------------

def generate(rng, ecosystem):
    """A version whose parts come from a small set, so that two of them are often close."""
    n = lambda: rng.choice(["0", "1", "2", "9", "10", "11"])            # noqa: E731
    if ecosystem == PLAIN:
        return f"{n()}.{n()}.{n()}"
    if ecosystem == WREN:
        text = f"{rng.choice('12')}.{rng.choice(['0', '10'])}.0"
        if rng.random() < 0.7:
            words = ["0", "1", "2", "10", "alpha", "beta", "rc", "Rc", "a", "a-1", "-", "1a", "01a"]
            text += "-" + ".".join(rng.choices(words, k=rng.choice([1, 1, 2, 2, 3])))
        return text + rng.choice(["", "", "", "+b1", "+007.x-y"])
    if ecosystem == HERON:
        text = rng.choice(["", "", "", "0!", "1!"])
        text += ".".join(rng.choice("0129") for _ in range(rng.choice([1, 2, 2, 3, 5])))
        kind = rng.choice(SUFFIXES)
        return text + (kind + n() if kind else "")
    text = rng.choice(["", "", "", "0:", "1:"]) + rng.choice(["1", "1", "01", "10"])
    for _ in range(rng.choice([0, 1, 1, 2, 3])):
        text += rng.choice([".", ".", "~", "+", "a", "B", "~rc", ".~", "~~", ".+"])
        text += rng.choice(["", "0", "00", "1", "2", "10"])
    return text + rng.choice(["", "", "-0", "-1", "-01", "-1~a", "-~", "-a", "-1.2"])


def respell(rng, ecosystem, text):
    """The same version written another way, or as it was when there is no room or no way."""
    other = text
    if ecosystem == WREN:
        other = text.split("+")[0] + rng.choice(["", "+b7", "+exp.0-1", "+001"])
    elif ecosystem == HERON:
        m = re.fullmatch(r"(?:(\d+)!)?([\d.]*\d)((?:a|b|rc|\.post|\.dev)\d+)?", text)
        release = m[2]
        if release.count(".") < 4 and rng.random() < 0.7:
            release += ".0"
        elif release.endswith(".0"):
            release = release[:-2]
        head = f"{m[1]}!" if m[1] not in (None, "0") else rng.choice(["", "0!"])
        other = head + release + (m[3] or "")
    elif ecosystem == CRANE:
        epoch, _, rest = text.rpartition(":")
        head = f"{epoch}:" if epoch not in ("", "0") else rng.choice(["", "0:"])
        upstream, dash, revision = rest.partition("-")
        if rng.random() < 0.5:
            upstream = "0" + upstream
        if not dash:
            dash, revision = rng.choice([("", ""), ("-", "0"), ("-", "00")])
        other = head + upstream + dash + revision
    ok = len(other) <= 64 and parse(ecosystem, other) is not None
    return other if ok and same(ecosystem, other, text) else text
