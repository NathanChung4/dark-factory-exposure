"use strict";

// The page holds no fleet data of its own: every look is a fresh read, and only
// the answer to the latest read is shown.

const PAGE_SIZE = 50;
const FIGURES = ["day", "open_exposures", "overdue", "exploited_open", "risk"];

const byId = (id) => document.getElementById(id);

let token = null; // the token the fleet was last opened with
let latest = 0;   // number of the newest read

class NotOps extends Error {}

async function get(path) {
  let headers;
  try {
    headers = new Headers({ Authorization: `Bearer ${token}` });
  } catch {
    throw new NotOps(); // no token the service issues has such characters
  }
  const response = await fetch(path, { headers, cache: "no-store" });
  if (response.status === 401 || response.status === 403) {
    throw new NotOps();
  }
  if (!response.ok) {
    throw new Error(`the service answered ${response.status}`);
  }
  return response.json();
}

// read fetches the fleet and shows it, unless a newer read has started since.
async function read() {
  const number = ++latest;
  const ecosystem = byId("ecosystem").value;
  const query = new URLSearchParams({ limit: PAGE_SIZE });
  if (ecosystem) {
    query.set("ecosystem", ecosystem);
  }
  for (const panel of ["intro", "token-error", "connection-error"]) {
    byId(panel).hidden = true;
  }
  progress("Reading the fleet…");
  byId("fleet").setAttribute("aria-busy", "true");

  try {
    // Only the summary is for ops alone, so it decides whether to show anything.
    const [summary, list] = await Promise.all([get("/summary"), get(`/exposures?${query}`)]);
    if (number === latest) {
      show(summary, list, ecosystem);
    }
  } catch (problem) {
    if (number !== latest) {
      return;
    }
    clear();
    byId(problem instanceof NotOps ? "token-error" : "connection-error").hidden = false;
  }
  if (number === latest) {
    progress("");
    byId("fleet").removeAttribute("aria-busy");
  }
}

// progress shows a message as a panel while there is nothing else to show, and
// otherwise in the margin, where it moves nothing.
function progress(message) {
  const element = byId("progress");
  element.textContent = message;
  element.className = message && byId("fleet").hidden ? "panel" : "";
}

// clear removes every part of the fleet from the page.
function clear() {
  byId("fleet").hidden = true;
  for (const name of FIGURES) {
    figure(name, "");
  }
  clearList();
}

function clearList() {
  byId("rows").replaceChildren();
  byId("table").hidden = true;
  byId("count").hidden = true;
  byId("empty").hidden = true;
}

function figure(name, value) {
  const element = byId(name);
  element.textContent = String(value);
  element.parentElement.classList.toggle("flagged", value > 0); // accents mark trouble only
}

function show(summary, list, ecosystem) {
  for (const name of FIGURES) {
    figure(name, summary[name]);
  }
  clearList();
  const shown = list.exposures.length;
  byId("rows").replaceChildren(...list.exposures.map((exposure) => row(exposure, summary.day)));
  byId("table").hidden = shown === 0;
  byId("count").textContent = countSentence(shown, list.has_more, ecosystem);
  byId("count").hidden = shown === 0;
  byId("empty").textContent = ecosystem
    ? `No open exposures in ${ecosystem}.`
    : "No open exposures. Nothing the fleet runs is affected by a published advisory.";
  byId("empty").hidden = shown !== 0;
  byId("fleet").hidden = false;
}

function countSentence(shown, more, ecosystem) {
  const where = ecosystem ? ` in ${ecosystem}` : "";
  if (more) {
    const advice = ecosystem ? "There are more." : "There are more; narrow the list by ecosystem.";
    return `Showing the first ${shown} exposures${where}. ${advice}`;
  }
  return `Showing ${shown} ${shown === 1 ? "exposure" : "exposures"}${where}.`;
}

function row(exposure, today) {
  const name = `exposure-${exposure.deployment_id}/${exposure.advisory_id}`;
  const state = exposure.exploited ? "exploited" : exposure.overdue ? "overdue" : "open";
  const accepted = exposure.accepted_until;

  const tr = document.createElement("tr");
  tr.dataset.testid = name;
  tr.setAttribute("role", "row");
  tr.className = state;
  tr.append(
    cell("deployment", text(exposure.deployment_id)),
    cell("advisory", text(exposure.advisory_id)),
    cell(
      "package",
      text(`${exposure.ecosystem} ${exposure.package}`, `${name}-package`),
      text(broughtIn(exposure), `${name}-via`, "via"),
    ),
    cell("version", text(exposure.version, `${name}-version`)),
    cell("due", text(String(exposure.fix_by), `${name}-due`), ...distance(exposure, today)),
    cell("state", text(state, `${name}-state`, `badge ${state}`)),
  );
  if (accepted !== null) {
    tr.querySelector(".state").append(text(`accepted until day ${accepted}`, `${name}-accepted`, "accepted"));
  }
  return tr;
}

// distance says how far the fix-by day is from today. An accepted exposure past
// its day is not late, so it gets nothing.
function distance({ fix_by: fixBy, accepted_until: accepted }, today) {
  const late = today - fixBy;
  if (late > 0) {
    return accepted === null ? [text(`${days(late)} late`, null, "when late")] : [];
  }
  return [text(late === 0 ? "today" : `in ${days(-late)}`, null, "when")];
}

// broughtIn says which top-level packages bring the exposure's package in. A
// package nothing requires is its own, and packages that only require each
// other have none.
function broughtIn({ via, package: name }) {
  if (via.includes(name)) {
    return "top-level";
  }
  return via.length > 0 ? `brought in by ${via.join(", ")}` : "brought in by no top-level package";
}

function days(count) {
  return count === 1 ? "1 day" : `${count} days`;
}

function cell(column, ...content) {
  const td = document.createElement("td");
  td.setAttribute("role", "cell");
  td.className = column; // places the value in a phone's card
  td.append(...content);
  return td;
}

// text makes a span holding exactly the given text, never read as HTML.
function text(content, testid, className) {
  const span = document.createElement("span");
  span.textContent = content;
  if (testid) {
    span.dataset.testid = testid;
  }
  if (className) {
    span.className = className;
  }
  return span;
}

byId("open-form").addEventListener("submit", (event) => {
  event.preventDefault();
  token = byId("token").value;
  clear(); // a different token may not be allowed to see what is there
  byId("refresh").hidden = false;
  read();
});

byId("refresh").addEventListener("click", () => read());

byId("ecosystem").addEventListener("change", () => {
  clearList(); // rows of the previous filter must not pass for this one's
  read();
});
