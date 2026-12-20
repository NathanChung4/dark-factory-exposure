# Exposure, built by a five-seat dark factory

**Team:** Nathan Chung (solo)
**Track:** Exposure
**Stages completed:** 4 of 4
**Event:** Dark Factory Hackathon, Starfield Labs × BAND

Five coding agents in one Band Desktop room built this service from the four stage
specifications. I sent one message, the dispatch. The band planned, built, tested, reviewed
and rejected its own work until stage 4 was signed off.

I used five agents because I wanted each one to have a clear, specific job and focus only on
that: one plans, two build, one writes checks from the specification, and one accepts or
rejects the work.

To see whether its checks were any good, the band planted 53 bugs in copies of the stage 4
service. Its own checks caught 50. The event's sample checks caught 22 of the same 53.

![The operations dashboard, showing made-up data from the event's simulator](docs/img/dashboard-desktop.png)

## Where to look

| Path | What it is |
|---|---|
| [`FACTORY.md`](FACTORY.md) | The factory: seats, setup, design choices, costs, failures, how it catches bad work |
| [`mandates/`](mandates/) | The instructions each seat ran on, one file per seat |
| [`room.json`](room.json) | The full room log, exactly as Band exported it |
| [`usage.json`](usage.json) | Tokens used by the five seats in this run |
| [`stage-1/`](stage-1/) to [`stage-4/`](stage-4/) | One complete service per stage, each with its own `Dockerfile` and `RUN.md` |
| `stage-N/tests/spec/LEDGER.md` | Every requirement of the specification next to the check that covers it, and the band's decisions |

## Run it

```sh
cd stage-4
docker build -t exposure-stage-4 . && docker run -d --name exposure-stage-4 -e PORT=8080 -p 8080:8080 exposure-stage-4
curl http://localhost:8080/health
```

The dashboard is at `http://localhost:8080/dashboard`. A new service is empty; the fleet and
its tokens are loaded through the API. Each stage's `RUN.md` has the details.

## Results

| Stage | Final commit | Band time | Mean quarter score, Reviewer's seeds | Mean quarter score, my seeds |
|---|---|---|---|---|
| 1 | `4c4f50e` | 29 min | 53.7 | 54.9 |
| 2 | `acc78c4` | 56 min | 60.7 | 60.3 |
| 3 | `622a302` | 5 h 7 min | 78.6 | 76.0 |
| 4 | `7f7e19f` | 2 h 13 min | 69.5 | 72.0 |

A score of 0 is the specification's starting policy and 100 is no loss. These are local,
raw estimates from the event's simulator, not the judges' scores. My seeds were six new
quarters per stage, played after the run ended. Every one passed the simulator's audit.

On a fresh clone, the event's isolated check reports that each folder claims its own stage
on the shipped checks. Those are only a sample of what the judges run. The known gaps are in
[`FACTORY.md`](FACTORY.md#known-gaps).

## Who wrote what

Everything under `stage-1/` to `stage-4/` was written and committed by the band. Commit
authors are the seats: Spec Tester 38, Builder 31, Builder 2 29. I added only this file,
`FACTORY.md`, `mandates/`, `room.json`, `usage.json` and `docs/`, after the run had ended.
