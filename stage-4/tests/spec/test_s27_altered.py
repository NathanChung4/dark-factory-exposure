"""§13: an import of a document the service did not produce is 422 and changes nothing.

Every edit is generated: for each member, value, object and list of a document, at every depth,
so nothing here depends on how the service lays its document out. The documents are small but
hold day 0, zeros, nulls and empty lists, where a decoder is most likely to miss an edit."""
import json

import pytest

from support import (FEED, OPS, SCANNER, Service, advisory, deployment, fleet, kill_and_start, ok,
                     ranges_of, refused, team_token, together)

NAMES = {"requires", "via", "range", "as_of", "ecosystem", "yanks", "freezes", "yanked_day",
         "from", "until", "unknown", "amended_day", "withdrawn_day", "since", "known",
         "amendments", "withdrawals", "acceptances", "accepted_until"}


class Pairs(list):
    """An object as (name, value) pairs, so that it can hold one name twice."""


def write(node):
    if isinstance(node, (dict, Pairs)):
        pairs = node.items() if isinstance(node, dict) else node
        return "{" + ",".join(f"{json.dumps(k)}:{write(v)}" for k, v in pairs) + "}"
    if isinstance(node, list):
        return "[" + ",".join(map(write, node)) + "]"
    return json.dumps(node)


def places(node, path=()):
    """Every node of the document with its path, the document itself first."""
    yield path, node
    if isinstance(node, (dict, list)):
        for step, part in node.items() if isinstance(node, dict) else enumerate(node):
            yield from places(part, path + (step,))


def put(node, path, new):
    """A copy of the document with `new` at `path`."""
    if not path:
        return new
    step, rest = path[0], path[1:]
    if isinstance(node, dict):
        return {k: put(v, rest, new) if k == step else v for k, v in node.items()}
    return [put(v, rest, new) if n == step else v for n, v in enumerate(node)]


def zero(value):
    """The empty value of the same JSON type."""
    return type(value)()


def wrong(value):
    """Another value of the same JSON type."""
    if value is None:
        return 0
    if isinstance(value, bool):
        return not value
    if isinstance(value, int):
        return value + 1
    return value + "x" if isinstance(value, str) else zero(value) if value else type(value)(
        [("unknown", 1)] if isinstance(value, dict) else [1])


def other_cases(name):
    """The name in other letters, with the two that fold to ASCII ones (U+017F and U+212A)."""
    spelled = {name.upper(), name.title(), name[:1].upper() + name[1:], name[:-1] + name[-1:].upper(),
               name.replace("s", "\u017f"), name.replace("k", "\u212a")}
    return sorted(spelled - {name})


# Each kind of edit gives (what it did, the new node) for one node of the document.

def removed(node, _):
    if isinstance(node, dict):
        for name in node:
            yield f"without {name}", {k: v for k, v in node.items() if k != name}


def set_to_null(node, _):
    if node is not None:
        yield "null", None


def letter_case(node, _):
    if isinstance(node, dict):
        for name in node:
            for other in other_cases(name):
                yield f"{name} as {other}", {other if k == name else k: v for k, v in node.items()}


def given_twice(node, _):
    if isinstance(node, dict):
        for name, value in node.items():
            rest = [(k, v) for k, v in node.items() if k != name]
            for first, last in ((value, value), (wrong(value), value), (value, wrong(value)),
                                (None, value), (value, None)):
                yield f"{name} twice", Pairs([(name, first), *rest, (name, last)])
            for other in other_cases(name):
                yield f"{name} and {other}", Pairs([(other, wrong(value)), *node.items()])
                yield f"{name} then {other}", Pairs([*node.items(), (other, value)])


def added(node, seen):
    if isinstance(node, dict):
        for name, empties in seen.items():
            if name not in node:
                for empty in empties:
                    yield f"with {name}: {json.dumps(empty)}", {**node, name: empty}


def other_value(node, _):
    if isinstance(node, (dict, list)):
        if node:
            yield "emptied", zero(node)
        yield "as text", json.dumps(node)
        yield "of the other kind", [] if isinstance(node, dict) else {}
        return
    if isinstance(node, str):
        body = node.rstrip("=")                    # a text may be data in base64
        news = [node + "x", node + " ", " " + node, node + "\n", "\n" + node, node + "\r\n",
                node + "\0", node + "=", node[:-1], "", node.upper(), node.lower(), node.title(),
                node[:len(node) // 2] + "\n" + node[len(node) // 2:], [node], 0]
        if body:
            news += [body, body[:-1] + chr(ord(body[-1]) + 1) + node[len(body):],
                     body[:-1] + chr(ord(body[-1]) - 1) + node[len(body):]]
    elif node is None:
        news = [0, "", [], {}, False, "null"]
    elif isinstance(node, bool):
        news = [not node, int(node), str(node).lower()]
    else:
        news = [node + 1, node - 1, -node, node + 2 ** 32, node + 2 ** 64, str(node), bool(node),
                node + 0.5, [node]]
    for new in news:
        if type(new) is not type(node) or new != node:
            yield repr(new)[:40], new


def other_list(node, _):
    if isinstance(node, list):
        for n, part in enumerate(node):
            yield f"without its item {n}", node[:n] + node[n + 1:]
            yield f"item {n} twice", node[:n] + [part] + node[n:]
        for n, (a, b) in enumerate(zip(node, node[1:])):
            if a != b:
                yield f"items {n} and {n + 1} changed over", node[:n] + [b, a] + node[n + 2:]
        yield "and null", node + [None]
        yield "null first", [None] + node


KINDS = [removed, set_to_null, letter_case, given_twice, added, other_value, other_list]


# The documents.

def small_fleet(svc, stage):
    """A little of everything a service keeps, most of it on day 0."""
    ok(svc.reset(fleet([deployment("d1", "t1", 1, [0]), deployment("d2", "t2", 5),
                        deployment("d3", "t1", 2, [6, 1])])), 204)
    ok(svc.release("liba", "1.0.0"), 201)
    ok(svc.release("liba", "2.0.0"), 201)
    ok(svc.advise("A0", "liba", [(None, "2.0.0"), ("3.0.0", None)], 0, 0), 201)
    ok(svc.advise("A1", "liba", [(None, None)], 95, 1000), 201)
    ok(svc.flag("A1"))
    ok(svc.scan("d1", {"liba": "1.0.0"}))
    ok(svc.scan("d2", {}))
    ok(svc.plan(0, 0), 201)
    if stage >= 3:
        ok(svc.release("client", "1.0.0", requires=[("liba", None, "2.0.0"),
                                                    ("ghost", "0.0.0", None)]), 201)
        ok(svc.scan("d1", {"liba": "1.0.0", "client": "1.0.0"}))
    if stage >= 2:
        ok(svc.release(("wren", "liba"), "1.0.0+b"), 201)
        ok(svc.yank("liba", "1.0.0"))
        ok(svc.freeze("d1", 0, 0), 201)
        ok(svc.freeze("d2", 3, 4), 201)
        ok(svc.scan("d3", {("wren", "liba"): "1.0.0"}))
    ok(svc.new_token("feed-2", role="feed"))
    ok(svc.new_token("team-2", team_id="t2"))
    refused(svc.post("/plans", OPS, {"day": 0, "slots": 1}), 409, "already_planned")
    ok(svc.post("/releases", "feed-2", {"package": "liba", "version": "3.0.0", "day": 1}), 201)
    if stage >= 3:                          # a past worth keeping: every kind of change on day 1
        ok(svc.change("d1", 1, criticality=3, windows=[5]))
        ok(svc.scan("d1", {"liba": "2.0.0"}, 1))
        ok(svc.scan("d2", {"liba": "1.0.0"}, 1))
        ok(svc.scan("d1", {"liba": "1.0.0"}, 2))
    if stage >= 4:
        for day, a in ((0, "B0"), (1, "B1"), (2, "B2")):
            ok(svc.post("/advisories", "feed-2", advisory(a, "liba", [(None, None)], 50, 1, 2)),
               201)
            ok(svc.post(f"/advisories/{a}/amendments", "feed-2", {"day": 2, "severity": day}))
        ok(svc.post("/advisories/B1/withdrawal", "feed-2", {"day": 2}))
        ok(svc.post("/advisories/B2/amendments", "feed-2", {
            "day": 2, "ranges": ranges_of([("1.0.0", None)])}))
        ok(svc.post("/advisories/B2/exploited", "feed-2", {"day": 3, "since": 2}))
        ok(svc.accept("d1", "B0", 3, 3), 201)
        ok(svc.accept("d1", "B2", 9, 3), 201)
        ok(svc.scan("d2", {}, 0))                          # late


DOCUMENTS = [f"stage {n}{more}" for n in (4, 3, 2, 1) for more in ("", ", fresh")] + [
    "stage 4, from 3", "stage 4, from 2"]


@pytest.fixture(scope="module")
def documents(stage_1, stage_2, stage_3):
    """By name: a small fleet and a fresh service, of this stage and the three before, and the
    fleets of stages 3 and 2 after their import and one more day here."""
    found = {}
    for stage, address in ((4, None), (3, stage_3), (2, stage_2), (1, stage_1)):
        svc = Service(address) if address else Service()
        small_fleet(svc, stage)
        found[f"stage {stage}"] = ok(svc.get("/_test/export"))
        ok(svc.reset(fleet()), 204)
        found[f"stage {stage}, fresh"] = ok(svc.get("/_test/export"))
        svc.close()
    svc = Service()
    for stage in (3, 2):
        ok(svc.send("POST", "/_test/import", body=found[f"stage {stage}"]), 204)
        ok(svc.change("d1", 3, criticality=4))
        ok(svc.scan("d1", {"liba": "1.0.0"}, 2))
        found[f"stage 4, from {stage}"] = ok(svc.get("/_test/export"))
    svc.close()
    return found


@pytest.fixture
def here(svc):
    """The service in a state unlike any of the documents, and a check that it is still there."""
    ok(svc.release("here", "1.0.0", 5), 201)
    ok(svc.release("here", "2.0.0", 5), 201)
    ok(svc.advise("H", "here", day=5), 201)
    scan = {"day": 5, "packages": [{"package": "here", "version": "1.0.0"}]}
    first = svc.post("/deployments/d2/scans", SCANNER, scan, key="here")
    before = svc.snapshot(["d1", "d2", "d3"], ["H"])
    assert before["exposures"]

    def unchanged():
        assert svc.snapshot(["d1", "d2", "d3"], ["H"]) == before
        again = svc.post("/deployments/d2/scans", SCANNER, scan, key="here")
        assert (again.status_code, again.content) == (first.status_code, first.content)
        for token in (FEED, team_token("t1")):
            assert svc.get("/exposures", token).status_code != 401
        refused(svc.release("here", "1.0.0", 5), 409, "already_released")
    return unchanged


def members(documents):
    """Every member name of any document, with null and the empty values it has there."""
    seen = {name: [None, 0, "", [], {}, False] for name in NAMES}
    for document in documents.values():
        for _, node in places(document):
            for name, value in node.items() if isinstance(node, dict) else ():
                known = seen.setdefault(name, [None])
                if value is not None and not any(type(k) is type(value) for k in known):
                    known.append(zero(value))
    return seen


def taken(svc, texts):
    """What was imported, or refused in another way than §13 says, of (what, text)."""
    def one(what, text):
        answer = svc.send("POST", "/_test/import", raw=text)
        if answer.status_code == 422 and answer.json()["error"]["code"] == "validation_failed":
            return None
        return f"{what}: {answer.status_code}"
    return [got for got in together([lambda e=e: one(*e) for e in texts]) if got]


@pytest.mark.parametrize("kind", KINDS, ids=lambda k: k.__name__)
@pytest.mark.parametrize("name", DOCUMENTS)
def test_every_edit_is_refused(svc, here, documents, name, kind):
    document, seen = documents[name], members(documents)
    edits = [(f"{'/'.join(map(str, path)) or 'document'} {what}", write(put(document, path, new)))
             for path, node in places(document) for what, new in kind(node, seen)]
    assert len(edits) >= 5
    wrongly = taken(svc, edits)
    assert not wrongly, f"{len(wrongly)} of {len(edits)} edits not refused: {wrongly[:12]}"
    here()
    ok(svc.send("POST", "/_test/import", raw=write(document)), 204)      # unedited, it is good


def test_parts_of_two_documents(svc, here, documents):
    """One member of a good document in the place of the same one of another good document."""
    mixed = [(f"{b}'s {member} in {a}", write({**one, member: two[member]}))
             for a, one in documents.items() for b, two in documents.items()
             for member in one if member in two and one[member] != two[member]]
    assert mixed
    assert not taken(svc, mixed)
    here()


def test_text_around_a_document(svc, here, documents):
    texts = []
    for name, document in documents.items():
        text = write(document)
        texts += [(f"{name} {what}", raw) for what, raw in (
            ("twice", text + text), ("and {}", text + "{}"), ("and a letter", text + "x"),
            ("in a list", f"[{text}]"), ("as a text", json.dumps(text)), ("cut", text[:-1]),
            ("with a comma", text[:-1] + ",}"), ("and a brace", text + "}"))]
    assert not taken(svc, texts)
    here()


def test_a_refused_document_leaves_nothing_for_a_restart(svc, here, documents):
    for document in documents.values():
        refused(svc.send("POST", "/_test/import", raw=write({**document, "unknown": None})), 422,
                "validation_failed")
    kill_and_start()
    svc.reconnect()
    here()


def turned(node):
    """The same document with the members of every object in the opposite order."""
    if isinstance(node, dict):
        return {k: turned(node[k]) for k in reversed(node)}
    return [turned(part) for part in node] if isinstance(node, list) else node


def escaped(text):
    """The same JSON with every letter of every string written as an escape."""
    out, inside, n = [], False, 0
    while n < len(text):
        if inside and text[n] == "\\":
            size = 6 if text[n + 1] == "u" else 2
            out.append(text[n:n + size])
            n += size
            continue
        if text[n] == '"':
            inside = not inside
            out.append('"')
        else:
            out.append(f"\\u{ord(text[n]):04X}" if inside else text[n])
        n += 1
    return "".join(out)


@pytest.mark.parametrize("name", DOCUMENTS)
def test_the_same_document_written_anew(svc, documents, name):
    """Another order of members, other spaces and other escapes say the same: D8."""
    document = documents[name]
    ok(svc.send("POST", "/_test/import", raw=write(document)), 204)
    want = svc.snapshot()
    for text in (write(turned(document)), json.dumps(document, sort_keys=True),
                 json.dumps(document, indent="\t"), f"\r\n {write(document)} \n",
                 escaped(write(document)), write(document).replace("/", "\\/")):
        assert json.loads(text) == document
        ok(svc.reset(fleet()), 204)
        ok(svc.release("gone", "1.0.0", 9), 201)
        ok(svc.send("POST", "/_test/import", raw=text), 204)
        assert svc.snapshot() == want
