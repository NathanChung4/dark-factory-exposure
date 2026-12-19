"""How the checks reach the service: over HTTP only, every answer held to the time limit."""
from __future__ import annotations

import json
import os
import subprocess
import time
import uuid
from concurrent.futures import ThreadPoolExecutor

import httpx

BASE_URL = os.environ.get("BASE_URL", "http://127.0.0.1:8103").rstrip("/")
CONTAINER = os.environ.get("CONTAINER", "")
LIMIT = 1.0         # §2: per request
LONG_LIMIT = 10.0   # §2: /_test/reset and /_test/import
LONG_PATHS = ("/_test/reset", "/_test/import")
IN_FLIGHT = 50      # §2
SLOWEST = [0.0, ""]  # the slowest request held to LIMIT, and what it was
REPORT = []         # lines printed after the run: what the whole quarters measured

FEED, SCANNER, OPS = "tok-feed", "tok-scanner", "tok-ops"


def team_token(team_id):
    return f"tok-{team_id}"


class Service:
    """Sends requests and checks what §2 and §4 say of every answer: time and error shape."""

    def __init__(self, base_url=BASE_URL):
        self.base_url = base_url
        self.http = httpx.Client(base_url=base_url, timeout=15, limits=httpx.Limits(
            max_connections=IN_FLIGHT, max_keepalive_connections=IN_FLIGHT))

    def close(self):
        self.http.close()

    def reconnect(self, base_url=None):
        """Drop the connections, after a restart or to go on with another service."""
        self.http.close()
        self.__init__(base_url or self.base_url)

    def send(self, method, path, token=None, key=None, body=None, raw=None, params=None,
             headers=None):
        """`body` is sent as JSON, `raw` as the exact text. No key header when `key` is None."""
        head = dict(headers or {})
        if token is not None:
            head["Authorization"] = f"Bearer {token}"
        if key is not None:
            head["Idempotency-Key"] = key
        content = raw if raw is not None else None if body is None else json.dumps(body)
        if content is not None:
            head.setdefault("Content-Type", "application/json")
        began = time.perf_counter()
        answer = self.http.request(method, path, headers=head, content=content, params=params)
        took = time.perf_counter() - began
        SLOWEST[:] = max(SLOWEST, [took, f"{method} {path}"]) if path not in LONG_PATHS else SLOWEST
        limit = LONG_LIMIT if path in LONG_PATHS else LIMIT
        assert took <= limit, f"{method} {path} took {took:.2f} s, the limit is {limit} s"
        if answer.status_code >= 400:
            error = answer.json()
            assert isinstance(error.get("error"), dict), f"no error envelope: {answer.text[:300]}"
            assert isinstance(error["error"].get("code"), str)
            assert isinstance(error["error"].get("message"), str)
        return answer

    def get(self, path, token=None, **params):
        return self.send("GET", path, token=token, params=params or None)

    def post(self, path, token, body=None, key=None, raw=None):
        """A POST with a fresh key unless `key` is given."""
        return self.send("POST", path, token=token, body=body, raw=raw,
                         key=uuid.uuid4().hex if key is None else key)

    # One call per kind of request, with the standard callers.
    def reset(self, body):
        return self.send("POST", "/_test/reset", body=body)

    # A package is a name, sent without an ecosystem and so in `plain`, or (ecosystem, name).
    def release(self, package, version, day=0, key=None, requires=None):
        """`requires`: [(name, introduced, fixed)], or None to send no such member."""
        more = {} if requires is None else {"requires": needs(*requires)}
        return self.post("/releases", FEED, {**named(package), "version": version, "day": day,
                                             **more}, key)

    def yank(self, package, version, day=0, key=None):
        return self.post("/yanks", FEED, {**named(package), "version": version, "day": day}, key)

    def freeze(self, deployment_id, first, last, day=0, token=OPS, key=None):
        return self.post("/freezes", token, {"deployment_id": deployment_id, "from": first,
                                             "until": last, "day": day}, key)

    def advise(self, advisory_id="A1", package="libz", ranges=((None, "2.0.0"),), severity=50,
               likelihood=100, day=0, key=None):
        return self.post("/advisories", FEED, advisory(advisory_id, package, ranges, severity,
                                                       likelihood, day), key)

    def flag(self, advisory_id, day=0, key=None, **since):
        return self.post(f"/advisories/{segment(advisory_id)}/exploited", FEED,
                         {"day": day, **since}, key)

    def amend(self, advisory_id, day=0, key=None, **new):
        return self.post(f"/advisories/{segment(advisory_id)}/amendments", FEED,
                         {"day": day, **new}, key)

    def withdraw(self, advisory_id, day=0, key=None):
        return self.post(f"/advisories/{segment(advisory_id)}/withdrawal", FEED, {"day": day}, key)

    def accept(self, deployment_id, advisory_id, until, day=0, token=OPS, key=None):
        return self.post("/acceptances", token, {"deployment_id": deployment_id,
                                                 "advisory_id": advisory_id, "until": until,
                                                 "day": day}, key)

    def scan(self, deployment_id, running, day=0, key=None):
        return self.post(f"/deployments/{segment(deployment_id)}/scans", SCANNER,
                         {"day": day, "packages": packages(running)}, key)

    def change(self, deployment_id, day=0, key=None, **new):
        return self.post(f"/deployments/{segment(deployment_id)}/changes", OPS,
                         {"day": day, **new}, key)

    def plan(self, day=0, slots=1000, key=None):
        return self.post("/plans", OPS, {"day": day, "slots": slots}, key)

    def timed_plan(self, day, slots):
        """(plan, seconds), however long it takes: the rules of a slow plan are judged too, and
        its time after them."""
        began = time.perf_counter()
        answer = self.http.post("/plans", json={"day": day, "slots": slots}, timeout=90, headers={
            "Authorization": f"Bearer {OPS}", "Idempotency-Key": uuid.uuid4().hex})
        took = time.perf_counter() - began
        SLOWEST[:] = max(SLOWEST, [took, "POST /plans"])
        return ok(answer, 201)["plan"], took

    def new_token(self, token, day=0, key=None, **who):
        return self.post("/tokens", OPS, {**who, "token": token, "day": day}, key)

    # Reads.
    def summary(self, **params):
        return ok(self.get("/summary", OPS, **params))

    def deployment(self, deployment_id, token=OPS, **params):
        return ok(self.get(f"/deployments/{segment(deployment_id)}", token, **params))[
            "deployment"]

    def advisory(self, advisory_id):
        return ok(self.get(f"/advisories/{segment(advisory_id)}", OPS))["advisory"]

    def exposures(self, token=OPS, limit=500, **params):
        """Every open exposure the token sees, page by page."""
        found = []
        while True:
            page = ok(self.get("/exposures", token, limit=limit, **params))
            rows = page["exposures"]
            assert len(rows) <= limit
            if rows and "after" in params:
                first = (rows[0]["deployment_id"], rows[0]["advisory_id"])
                assert first > tuple(params["after"].split("/")), (
                    f"the page after {params['after']} starts at {first}: it does not move on")
            found += rows
            if not page["has_more"]:
                return found
            assert len(page["exposures"]) == limit, "has_more on a page that is not full"
            last = found[-1]
            params["after"] = f"{last['deployment_id']}/{last['advisory_id']}"

    def snapshot(self, deployments=(), advisories=()):
        """Everything ops can read, to compare before and after."""
        return {"summary": self.summary(), "exposures": self.exposures(),
                "deployments": [self.deployment(d) for d in deployments],
                "advisories": [ok(self.get(f"/advisories/{a}", OPS)) for a in advisories]}


def segment(an_id):
    """An id as a path segment. `.` and `..` are ids, which a client would drop if unescaped."""
    return an_id.replace(".", "%2E") if an_id in (".", "..") else an_id


def ok(answer, status=200):
    assert answer.status_code == status, (
        f"{answer.request.method} {answer.request.url}: expected {status}, got "
        f"{answer.status_code} {answer.text[:300]}")
    return answer.json() if answer.content else None


def refused(answer, status, code):
    got = answer.json().get("error", {}).get("code") if answer.content else None
    assert (answer.status_code, got) == (status, code), (
        f"{answer.request.method} {answer.request.url} body "
        f"{answer.request.content[:300]!r}: expected {status} {code}, got "
        f"{answer.status_code} {answer.text[:300]}")


def like(got, want):
    """Assert that `got` has everything `want` names; extra response members are allowed."""
    assert _named(got, want) == want


def _named(got, want):
    if isinstance(want, dict) and isinstance(got, dict):
        return {k: _named(got.get(k, "(missing)"), v) for k, v in want.items()}
    if isinstance(want, list) and isinstance(got, list) and len(got) == len(want):
        return [_named(g, w) for g, w in zip(got, want)]
    return got


def named(package):
    """A package as a request names it: see `Service.release`."""
    if isinstance(package, str):
        return {"package": package}
    return {"ecosystem": package[0], "package": package[1]}


def packages(running):
    """A scan's list, of {package: version}."""
    return [{**named(p), "version": v} for p, v in running.items()]


def recorded(running):
    """The `packages` of a deployment's record: always with the ecosystem, and in order."""
    rows = [{"ecosystem": "plain", **row} for row in packages(running)]
    return sorted(rows, key=lambda row: (row["ecosystem"], row["package"]))


def needs(*requires):
    """A release's `requires`, of (name, introduced, fixed) each."""
    return [{"package": name, "range": {"introduced": low, "fixed": high}}
            for name, low, high in requires]


def ranges_of(pairs):
    return [{"introduced": i, "fixed": f} for i, f in pairs]


def advisory(advisory_id="A1", package="libz", ranges=((None, "2.0.0"),), severity=50,
             likelihood=100, day=0):
    return {"advisory_id": advisory_id, **named(package), "ranges": ranges_of(ranges),
            "severity": severity, "likelihood": likelihood, "day": day}


def deployment(deployment_id, team_id="t1", criticality=3, windows=(0, 1, 2, 3, 4, 5, 6)):
    return {"deployment_id": deployment_id, "team_id": team_id, "criticality": criticality,
            "windows": list(windows)}


def fleet(deployments=None, teams=("t1", "t2")):
    """A reset body: by default d1 and d3 of team t1 and d2 of team t2."""
    if deployments is None:
        deployments = [deployment("d1", "t1", 3, [0, 3]), deployment("d2", "t2", 5),
                       deployment("d3", "t1", 1, [6, 1])]
    return {"teams": [{"team_id": t, "token": team_token(t)} for t in teams],
            "deployments": deployments,
            "feed_token": FEED, "scanner_token": SCANNER, "ops_token": OPS}


def together(calls, width=IN_FLIGHT):
    """Run the calls at the same time, up to 50 in flight, and return their results in order."""
    with ThreadPoolExecutor(width) as pool:
        return [f.result() for f in [pool.submit(c) for c in calls]]


def wait_healthy(limit=60, base_url=BASE_URL):
    """§2: 60 s from start to the first healthy response."""
    deadline = time.monotonic() + limit
    while time.monotonic() < deadline:
        try:
            if httpx.get(f"{base_url}/health", timeout=2).status_code == 200:
                return
        except httpx.HTTPError:
            pass
        time.sleep(0.05)
    raise AssertionError(f"no healthy response {limit} s after the start")


def docker_run(*args):
    done = subprocess.run(["docker", *args], capture_output=True, text=True, check=False)
    assert done.returncode == 0, done.stderr
    return done.stdout.strip()


def docker(*args):
    """A docker command on the container under test."""
    assert CONTAINER, "this check needs the container: set CONTAINER to its name"
    return docker_run(*args, CONTAINER)


def kill_and_start():
    """End the process with no chance to shut down, then start the same container again."""
    docker("kill", "-s", "KILL")
    docker("start")
    wait_healthy()
