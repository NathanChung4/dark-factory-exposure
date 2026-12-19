"""Stage 2, Dashboard, in a browser."""
import re
from urllib.parse import urlsplit

import pytest
from playwright.sync_api import expect, sync_playwright

from support import (BASE_URL, FEED, OPS, SCANNER, deployment, fleet, ok, refused, team_token)
from versions import CRANE, ECOSYSTEMS, HERON, PLAIN, WREN

FIGURES = {"summary-day": "day", "summary-open-exposures": "open_exposures",
           "summary-overdue": "overdue", "summary-exploited-open": "exploited_open",
           "summary-risk": "risk"}
FLEET = '[data-testid^="summary-"], [data-testid^="exposure-"]'
OLD = {PLAIN: "1.0.0", WREN: "1.0.0-rc.2+exp.7", HERON: "1!0.3", CRANE: "0:0.9~rc1-1"}
NEW = {PLAIN: "2.0.0", WREN: "2.0.0", HERON: "2!1", CRANE: "3:1"}


@pytest.fixture(scope="module")
def browser():
    with sync_playwright() as driver:
        chromium = driver.chromium.launch()
        yield chromium
        chromium.close()


@pytest.fixture
def page(browser):
    """A new page, not opened yet. At the end: no script error, and no request to another host."""
    context = browser.new_context(base_url=BASE_URL)
    page = context.new_page()
    page.set_default_timeout(5000)
    expect.set_options(timeout=5000)
    errors, hosts = [], set()
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.on("request", lambda request: hosts.add(urlsplit(request.url)[:2]))
    page.on("websocket", lambda socket: hosts.add(urlsplit(socket.url)[:2]))
    yield page
    context.close()
    assert not errors
    assert {h for h in hosts if h[0] not in ("data", "blob")} <= {tuple(urlsplit(BASE_URL)[:2])}


@pytest.fixture
def small(svc):
    """One exposure per ecosystem on d1 to d4; d1 is exploited and overdue, d2 overdue, d3
    exploited, d4 open. The risk has more than three digits."""
    ok(svc.reset(fleet([deployment(f"d{n}", criticality=5) for n in range(1, 5)])), 204)
    for n, e in enumerate(ECOSYSTEMS, start=1):
        ok(svc.release((e, f"lib{n}"), OLD[e]), 201)
        ok(svc.release((e, f"lib{n}"), NEW[e]), 201)
        ok(svc.advise(f"A{n}", (e, f"lib{n}"), severity=95 if n < 3 else 40,
                      ranges=[(None, NEW[e])]), 201)
        ok(svc.scan(f"d{n}", {(e, f"lib{n}"): OLD[e]}))
    ok(svc.flag("A1", 1))
    ok(svc.flag("A3", 8))
    return svc


def open_with(page, token, goto=True):
    if goto:
        page.goto("/dashboard")
    page.get_by_test_id("dashboard-token").fill(token)
    page.get_by_test_id("dashboard-open").click()


def visible(page, selector):
    return [e.get_attribute("data-testid") for e in page.locator(selector).all() if e.is_visible()]


def name_of(exposure):
    return f"exposure-{exposure['deployment_id']}/{exposure['advisory_id']}"


def text(page, testid):
    return page.get_by_test_id(testid).inner_text().strip()


def expect_rows(page, exposures):
    """The children of `exposures` are the rows of these exposures, in order, with their text."""
    rows = page.locator('[data-testid="exposures"] > *')
    expect(rows).to_have_count(len(exposures))
    for row, e in zip(rows.all(), exposures):
        expect(row).to_have_attribute("data-testid", name_of(e))
        expect(row).to_be_visible()
    for e in exposures:
        name = name_of(e)
        assert text(page, f"{name}-package") == f"{e['ecosystem']} {e['package']}"
        assert text(page, f"{name}-version") == e["version"]
        assert text(page, f"{name}-due") == str(e["fix_by"])
        assert text(page, f"{name}-state") == ("exploited" if e["exploited"] else
                                               "overdue" if e["overdue"] else "open")


def expect_summary(page, svc):
    for testid, field in FIGURES.items():
        expect(page.get_by_test_id(testid)).to_be_visible()
        expect(page.get_by_test_id(testid)).to_have_text(re.compile(
            rf"^\s*{svc.summary()[field]}\s*$"))


def expect_refused(page):
    """The error with a message, and no part of the fleet."""
    error = page.get_by_test_id("dashboard-error")
    expect(error).to_be_visible()
    assert error.inner_text().strip()
    assert visible(page, FLEET) == []
    shown = page.locator("body").inner_text()
    assert not re.search(r"\bd[1-4]\b|\blib[1-4]\b|\bA[1-4]\b", shown), shown


# --- before anything is opened -----------------------------------------------------------

def test_the_page_needs_no_token(svc):
    answer = svc.get("/dashboard")
    assert answer.status_code == 200
    assert answer.headers["content-type"].startswith("text/html")
    refused(svc.send("POST", "/dashboard"), 405, "method_not_allowed")


def test_before_open(page, small):
    page.goto("/dashboard")
    for testid in ("dashboard-token", "dashboard-open"):
        expect(page.get_by_test_id(testid)).to_be_visible()
    assert visible(page, FLEET) == []
    expect(page.get_by_test_id("dashboard-error")).to_be_hidden()
    assert page.get_by_test_id("dashboard-token").evaluate("e => e.tagName") == "INPUT"
    for testid in ("dashboard-open", "dashboard-refresh"):
        assert page.get_by_test_id(testid).evaluate(
            "e => e.tagName === 'BUTTON' || ['button', 'submit'].includes(e.type)")


# --- the fleet ---------------------------------------------------------------------------

def test_the_whole_fleet(page, small):
    open_with(page, OPS)
    assert small.summary()["risk"] > 10000           # so that a separator would show
    expect_summary(page, small)
    exposures = small.exposures()
    assert [(e["exploited"], e["overdue"]) for e in exposures] == [
        (True, True), (False, True), (True, False), (False, False)]
    expect_rows(page, exposures)
    expect(page.get_by_test_id("dashboard-error")).to_be_hidden()


def test_accepted_exposures(page, small):
    """Stage 4: no longer overdue, and still there. d1 stays `exploited`, d2 becomes `open`;
    the figures and the fix-by days are those of the API; a day after the last one it is as
    before."""
    for n in (1, 2):
        ok(small.accept(f"d{n}", f"A{n}", 10, 9), 201)
    for day in (9, 10, 11):
        ok(small.change("d4", day, criticality=5))
        exposures = small.exposures()
        assert [(e["exploited"], e["overdue"]) for e in exposures] == [
            (True, day > 10), (False, day > 10), (True, False), (False, False)]
        open_with(page, OPS)
        expect_summary(page, small)
        expect_rows(page, exposures)


def test_the_ecosystem_select(page, small):
    open_with(page, OPS)
    select = page.get_by_test_id("exposures-ecosystem")
    assert select.evaluate("e => e.tagName") == "SELECT"
    values = select.locator("option").evaluate_all("all => all.map(o => o.value)")
    assert sorted(values) == ["", "crane", "heron", "plain", "wren"]
    assert select.input_value() == ""
    expect_rows(page, small.exposures())
    for e in (*ECOSYSTEMS, ""):
        select.select_option(e)
        want = [x for x in small.exposures() if e in ("", x["ecosystem"])]
        expect_rows(page, want)
        expect_summary(page, small)                                             # D20


def test_no_match(page, small):
    ok(small.scan("d4", {}, 8))
    open_with(page, OPS)
    expect_rows(page, small.exposures())
    page.get_by_test_id("exposures-ecosystem").select_option(CRANE)
    expect_rows(page, [])
    expect_summary(page, small)
    expect(page.get_by_test_id("dashboard-error")).to_be_hidden()


def test_an_empty_fleet(page, svc):
    open_with(page, OPS)
    expect_summary(page, svc)
    expect_rows(page, [])


def test_refresh_reads_again_and_keeps_the_filter(page, small):
    open_with(page, OPS)
    select = page.get_by_test_id("exposures-ecosystem")
    select.select_option(WREN)
    expect_rows(page, [e for e in small.exposures() if e["ecosystem"] == WREN])
    ok(small.scan("d1", {(WREN, "lib2"): "1.0.0-rc.2"}, 50))
    ok(small.scan("d3", {}, 50))
    page.get_by_test_id("dashboard-refresh").click()
    expect_summary(page, small)
    assert select.input_value() == WREN
    want = [e for e in small.exposures() if e["ecosystem"] == WREN]
    assert len(want) == 2
    expect_rows(page, want)
    select.select_option("")
    expect_rows(page, small.exposures())


def test_opening_again_keeps_nothing_stale(page, small):
    open_with(page, OPS)
    expect_rows(page, small.exposures())
    ok(small.scan("d2", {}, 60))
    open_with(page, OPS, goto=False)
    expect_summary(page, small)
    expect_rows(page, small.exposures())


AWKWARD = ["d.1", "d:1", "d_1", "d-1", "D1", "d1", "d10", "d2", "a", "a-b", "a.b", "-", ".", ":",
           "x" * 64]


def test_awkward_ids_in_order(page, svc):
    ok(svc.reset(fleet([deployment(d) for d in AWKWARD])), 204)
    ok(svc.release((HERON, "libz"), "1.0"), 201)
    for a in ("A.1:2_3-4", "a"):
        ok(svc.advise(a, (HERON, "libz"), [(None, None)]), 201)
    for d in AWKWARD:
        ok(svc.scan(d, {(HERON, "libz"): "0!1.0.0"}))
    open_with(page, OPS)
    exposures = svc.exposures()
    assert [e["deployment_id"] for e in exposures] == [d for d in sorted(AWKWARD) for _ in "12"]
    expect_rows(page, exposures)


def test_the_first_fifty(page, svc):
    """65 exposures, of which 52 in crane: 50 rows at most, in the order of the listing."""
    ok(svc.reset(fleet([deployment(f"d{n}") for n in range(65)])), 204)
    for e in (CRANE, PLAIN):
        ok(svc.release((e, "libz"), OLD[e]), 201)
        ok(svc.advise(f"A-{e}", (e, "libz"), [(None, None)]), 201)
    for n in range(65):
        e = PLAIN if n % 5 == 0 else CRANE
        ok(svc.scan(f"d{n}", {(e, "libz"): OLD[e]}))
    everything = svc.exposures()
    open_with(page, OPS)
    expect_rows(page, everything[:50])
    expect_summary(page, svc)
    assert text(page, "summary-open-exposures") == "65"
    select = page.get_by_test_id("exposures-ecosystem")
    select.select_option(CRANE)
    expect_rows(page, [e for e in everything if e["ecosystem"] == CRANE][:50])
    select.select_option(PLAIN)
    expect_rows(page, [e for e in everything if e["ecosystem"] == PLAIN])


# --- tokens ------------------------------------------------------------------------------

WRONG = ["nobody", "", FEED, SCANNER, team_token("t1"), OPS.upper(), "t\u00f6ken \u2192 \U0001f511",
         f"Bearer {OPS}"]


@pytest.mark.parametrize("token", WRONG)
def test_a_token_that_is_not_the_ops_token(page, small, token):
    open_with(page, token)
    expect_refused(page)
    open_with(page, OPS, goto=False)                            # the right one clears the error
    expect_rows(page, small.exposures())
    expect_summary(page, small)
    expect(page.get_by_test_id("dashboard-error")).to_be_hidden()
    open_with(page, token, goto=False)                          # and the fleet goes away again
    expect_refused(page)


def test_a_token_replaced_before_a_refresh(page, small):                # D20
    open_with(page, OPS)
    expect_rows(page, small.exposures())
    ok(small.reset({**fleet([deployment("d1")]), "ops_token": "ops-2"}), 204)
    page.get_by_test_id("dashboard-refresh").click()
    expect_refused(page)
    open_with(page, "ops-2", goto=False)
    expect(page.get_by_test_id("summary-day")).to_have_text(re.compile(r"^\s*0\s*$"))
    expect_rows(page, [])
    expect(page.get_by_test_id("dashboard-error")).to_be_hidden()


def test_a_token_replaced_before_the_filter_changes(page, small):
    open_with(page, OPS)
    expect_rows(page, small.exposures())
    ok(small.reset({**fleet([deployment("d1")]), "ops_token": "ops-2"}), 204)
    page.get_by_test_id("exposures-ecosystem").select_option(WREN)
    expect_refused(page)


def test_refresh_keeps_the_token_that_was_opened(page, small):
    """Text typed but not opened is not the token in use."""
    open_with(page, OPS)
    expect_rows(page, small.exposures())
    ok(small.scan("d2", {}, 60))
    page.get_by_test_id("dashboard-token").fill("nobody")
    page.get_by_test_id("dashboard-refresh").click()
    expect_summary(page, small)
    expect_rows(page, small.exposures())


# --- slow and lost answers ---------------------------------------------------------------

class Slow:
    """Holds back the page's matching requests until `release`."""

    def __init__(self, page, wanted):
        self.page, self.held = page, []
        self.wanted = wanted
        page.route("**/*", self.handle)

    def handle(self, route):
        if self.wanted(route.request):
            self.held.append(route)
        else:
            route.continue_()

    def wait(self):
        for _ in range(100):
            if self.held:
                return
            self.page.wait_for_timeout(20)
        raise AssertionError("the page sent no request this check could delay")

    def release(self):
        self.wanted = lambda request: False
        for route in self.held:
            route.continue_()
        self.page.wait_for_timeout(400)


def test_the_last_filter_wins(page, small):
    """Two quick choices; the answer to the first arrives last."""
    open_with(page, OPS)
    expect_rows(page, small.exposures())
    slow = Slow(page, lambda request: "wren" in request.url)
    select = page.get_by_test_id("exposures-ecosystem")
    select.select_option(WREN)
    slow.wait()
    select.select_option(HERON)
    want = [e for e in small.exposures() if e["ecosystem"] == HERON]
    expect_rows(page, want)
    slow.release()
    assert select.input_value() == HERON
    expect_rows(page, want)


def carries(token):
    return lambda request: token in (request.headers.get("authorization", "") + request.url
                                     + (request.post_data or ""))


def test_a_late_fleet_does_not_show_under_an_error(page, small):
    """Open with the ops token, its answer held back; then open with a wrong one."""
    page.goto("/dashboard")
    slow = Slow(page, carries(OPS))
    open_with(page, OPS, goto=False)
    slow.wait()
    open_with(page, "nobody", goto=False)
    expect_refused(page)
    slow.release()
    expect_refused(page)


def test_a_late_refusal_does_not_hide_the_fleet(page, small):
    page.goto("/dashboard")
    slow = Slow(page, carries("nobody"))
    open_with(page, "nobody", goto=False)
    slow.wait()
    open_with(page, OPS, goto=False)
    expect_rows(page, small.exposures())
    slow.release()
    expect_rows(page, small.exposures())
    expect(page.get_by_test_id("dashboard-error")).to_be_hidden()


def test_a_lost_connection_is_not_a_wrong_token(page, small):             # D20
    open_with(page, OPS)
    expect_rows(page, small.exposures())
    page.route("**/*", lambda route: route.abort())
    page.get_by_test_id("dashboard-refresh").click()
    page.wait_for_timeout(300)
    expect(page.get_by_test_id("dashboard-error")).to_be_hidden()
    page.unroute("**/*")
    page.get_by_test_id("dashboard-refresh").click()
    expect_summary(page, small)
    expect_rows(page, small.exposures())


def test_the_page_source_names_no_other_host(svc):
    source = svc.get("/dashboard").text
    links = re.findall(r"""(?:src|href|action)\s*=\s*["']?([^"'\s>]+)|url\(["']?([^"')]+)""", source)
    outside = [a or b for a, b in links if re.match(r"(?:https?:)?//", a or b)]
    assert outside == []
