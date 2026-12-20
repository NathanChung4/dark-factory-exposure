# The factory

Five Claude Code seats share one Band Desktop room and one git repository. One seat plans,
two build, one writes checks from the specification instead of from the code, and one tries
to reject the result. A person sends the task once and then stays out.

**What it did here:** four stages from one dispatch, in 8 h 45 min of stage time, for about
$198 of tokens at API list prices.

- [Seats](#seats)
- [How work moves](#how-work-moves)
- [Stand it up yourself](#stand-it-up-yourself)
- [Design choices](#design-choices-and-why)
- [How it catches bad work](#how-it-catches-bad-work)
- [What it cost](#what-it-cost)
- [What went wrong](#what-went-wrong)
- [Known gaps](#known-gaps)

## Seats

| Seat | Model | Effort | Owns | Never does |
|---|---|---|---|---|
| Coordinator | `claude-opus-5-5` | high | Plan, handoffs, decisions, closing a stage | Write product code or tests |
| Builder | `claude-sonnet-5-5` | high | Product code for its assigned items | Touch files another seat owns |
| Builder 2 | `claude-sonnet-5-5` | high | Product code for its assigned items | Touch files another seat owns |
| Spec Tester | `claude-opus-5-5` | high | Requirements ledger and black-box checks | Edit product code |
| Reviewer | `claude-opus-5-5` | high | PASS or REJECT for a named commit | Change the implementation |

All five run in Claude Code. Their complete instructions are in [`mandates/`](mandates/).
Nothing in them names this track, so they can be pointed at a different problem unchanged.

### Why I split it into five

I wanted each agent to have a clear, specific scope: focus on its own task, and not deal with
context or information it doesn't need.

- I wanted a Coordinator to plan, assign and coordinate, and a Reviewer to accept or reject the
  code. Neither of them writes any code.
- I wanted a Spec Tester to turn the specification into checks without looking at the code.
- I wanted two builders, for speed as well as for the coding itself.

That was the aim. In the run, the Spec Tester did open the code during every stage, including to
plant bugs in copies of it and see whether its checks would notice.

## How work moves

```text
person ──one dispatch──▶ Coordinator
                             │  full specification text + items + file ownership
              ┌──────────────┼──────────────┐
              ▼              ▼              ▼
           Builder       Builder 2     Spec Tester
              │              │              │  checks written from the text
              └───commits────┴──────┬───────┘
                                    ▼
                                Reviewer ──REJECT + evidence──▶ back to the builder
                                    │
                                   PASS
                                    ▼
                 Coordinator freezes the folder, then opens the next specification
```

1. The Coordinator reads one stage's specification and splits it into numbered items, each
   with acceptance criteria and the files it owns.
2. It sends the same full text to both builders and the Spec Tester at the same time.
3. Builders commit in small steps under their own names and hand over a commit hash.
4. The Reviewer checks out exactly that commit, builds its container with no outbound
   network, and runs the event's check, the Spec Tester's checks and its own.
5. Only a PASS for a named commit closes an item. Only a full sign-off closes a stage.
6. The finished folder is frozen and copied, and only then is the next specification opened.

## Stand it up yourself

You need Band Desktop, its `band` command, Claude Code signed in, Docker and git. I ran it
on a Mac Studio (M2 Max, 32 GB) with Band 0.6.3.

**1. Give the seats an empty Claude Code setup.** Personal instructions, hooks and memory
would act as hidden mandates. Save this as `claude-factory` with your own path to `claude`,
make it executable, run it once and sign in:

```sh
#!/bin/sh
export CLAUDE_CONFIG_DIR="$HOME/.claude-factory"
exec /path/to/claude "$@"
```

Check it too: my claude.ai plugins synced into the new setup, and I had to turn them off.

**2. Make a result repository** that holds only `mandates/`.

**3. Create the five seats** in Band Desktop under **Agents > New agent**, named and
configured as in the table above. For each one, set:
- the command to your `claude-factory` script;
- the working directory to the result repository;
- the permission mode to Auto, because nobody will be there to approve anything.

**4. Link each mandate to its seat**, with your own Band handle:

```sh
for s in coordinator builder builder-2 spec-tester reviewer; do
  band agent instructions set --as <you>/$s --instructions-file <result repo>/mandates/$s.md
done
```

**5. Create a new room** with only these five seats, and send one dispatch:

```text
@coordinator You are the lead seat for our factory. Build <all stages> of the task below
with @builder, @builder-2, @spec-tester and @reviewer.

Result repository (commit only here): <absolute path>
Specifications, in order: <absolute paths>
Rules for every seat: <absolute path>
Check command: <command, and the result you want to see>

Do not open a later specification until the stage before it is final, and do not change a
finished stage folder. The provided checks are a sample: build to the specification.
Run everything without asking me anything. If you cannot proceed, record the blocker.
At the end, report each final commit, the reviewer's evidence and anything that went wrong.
```

**6. Leave the room alone.** Keep the computer awake and Docker running. The dispatch I sent
is the first text message in [`room.json`](room.json).

**Before a run, check your model plan's usage limits.** They stopped this run twice; see
[What went wrong](#what-went-wrong).

## Design choices, and why

| Choice | Why | What it costs |
|---|---|---|
| **The Spec Tester works from the text, not the code** | Checks written from the code repeat the code's mistakes. The shipped checks are only a sample, so green there proves little. | A whole Opus seat: about $49 of the $198 |
| **The Reviewer can't edit code** | A reviewer that can fix things starts to negotiate. This one can only show a failure. | Every fix takes another round |
| **The Reviewer and Spec Tester plant defects** | Checks that can't fail are worthless. They broke copies of the service on purpose to see whether the checks noticed. | Time in both seats |
| **Opus for judgment, Sonnet for code** | Planning, reading a specification and finding faults seemed the harder part. Builders get precise items and fast feedback. | Sonnet wrote more output than the three Opus seats together, for 31% of the cost |
| **Two builders with file ownership** | One builder wrote all the product code in my first rehearsal. Owning files lets two work in one repository. | The Coordinator must plan who owns what |
| **Handoffs carry the full text** | Seats don't share memory. "See above" loses requirements. | Longer messages |
| **One heavy check at a time** | Load tests on a shared machine spoil each other's timings. | Some waiting |
| **Frozen folders** | Each stage has to stand on its own, and later knowledge must not leak back. | A fault found late stays in. It happened once |

### What I changed after rehearsals

I ran the factory twice before the submitted run. None of that code was reused, and it was
moved out of the seats' workspace first.

- **Practice example, four stages, 23 minutes.** It worked, but one seat wrote all the product
  code. I realized two builders would be more effective than one, so I added Builder 2 and the
  rules on file ownership.
- **Stages 1 and 2 of this track, 93 minutes.** The Spec Tester found three replies slower
  than the limit, but the Reviewer never rejected anything: it wrote "PASS" and listed a gap.
  I made it stricter by adding this rule to its mandate: if any criterion, limit or check fails, the verdict is
  REJECT. In the submitted run it rejected work at every stage.

## How it catches bad work

Each case can be followed in `room.json` (times are UTC, December 19) and in the git history.

**A service that couldn't restart within its memory limit (stage 4).** This version passes all the
provided checks; I ran them on it again afterwards. The Reviewer loaded the largest quarter the
specification allows, killed the container and started it again with swap off. It ran out of its
3 GiB reading its own journal and never became healthy. (With Docker's default swap it did come
back.) The Coordinator sent it back with a limit to meet, and Builder changed the journal to be
read one record at a time (`675d744`). In the accepted version, a restart at full volume takes
about 28 s and 1,859 of 3,072 MiB, with swap off. *REJECT at 20:59, PASS at 21:30.*

**Planted bugs: 50 of 53 caught, against 22 for the provided checks (stage 4).** The Spec Tester
put one bug at a time into copies of the service to see whether its checks would notice. Its logs
show 53 bugs, of which its checks caught 50; it judged that the other three break no rule. (Its
room report says 49 of 52, a miscount by one.) After the run, I ran the provided checks on the
same 53 bugs. They caught 22, all of them among the 50, and passed the two versions without a bug.
The Spec Tester chose these bugs itself, so this compares the two sets of checks; it doesn't
estimate how many bugs are left. *Reported at 21:40.*

**The Reviewer overturned itself (stage 2).** It had passed the export, then noticed that its
"full volume" was 12,100 scans when the specification allows 54,000. It withdrew its own PASS.
At the real volume, the export took up to 2.88 s against a limit of 1 s, and the service ran
out of memory. The final version takes 0.08 s. *05:23.*

**Six rejections of one planner (stage 3).** It was first too slow, then missed valid sets of
upgrades. After the third rejection, the Coordinator split the item, as its mandate says to, and
soon moved the planner to the other builder for a fresh look. *06:58 to 10:25.*

**Checks that couldn't fail (stage 1).** The Reviewer planted 12 defects. One went unnoticed
and one made the run hang, so it rejected the *checks*, though the service was right. *04:49.*

**When a seat goes quiet.** The Coordinator noticed that neither builder had changed a file for
about 40 minutes and asked them to carry on. *06:48.* The factory can't recover when the
Coordinator itself is the one that stops.

## What it cost

### Time

| | Time |
|---|---|
| Stage 1 | 29 min |
| Stage 2 | 56 min |
| Stage 3 | 5 h 7 min |
| Stage 4 | 2 h 13 min |
| **Stage time** | **8 h 45 min** |
| Stopped between stages 3 and 4 | about 8 h 45 min |
| **First to last seat message** | **17 h 43 min** |

### Tokens

The seats ran on a Claude Max subscription, so I paid nothing per token. This is what the same
tokens cost at API list prices on December 19, 2026, rounded to the dollar:

| Seat | Output tokens | Cost at list price |
|---|---|---|
| Coordinator (Opus 5.5) | 204,433 | $30 |
| Reviewer (Opus 5.5) | 621,723 | $59 |
| Spec Tester (Opus 5.5) | 607,736 | $49 |
| Builder (Sonnet 5.5) | 879,601 | $32 |
| Builder 2 (Sonnet 5.5) | 732,094 | $29 |
| **Total** | **3,045,587** | **$198** |

Per million tokens, I used $20 output, $8 one-hour cache writes and $0.20 cache reads for
Opus 5.5, and $10, $4 and $0.10 for Sonnet 5.5. Cache reads were 571 million tokens and 44% of
the cost: long-lived seats reread their conversation on every step.

[`usage.json`](usage.json) covers the five seats in this run only. The two rehearsals used about
$69 more at the same prices. Checking and writing up the entry is not included.

## What went wrong

**The plan's usage limit stopped the band twice.** The seats shared one subscription with a
5-hour limit.
- **06:06 UTC, stage 3:** both builders and the Reviewer stopped. The room recovered by itself
  when the limit reset.
- **11:06 UTC, start of stage 4:** the Coordinator hit the limit just after opening the stage 4
  specification. Every other seat was waiting for it, so nothing could wake the room.

**I restarted the Coordinator by hand.** This is all I did in the run after the dispatch:
- At 19:51 UTC I ran `band restart` for that seat. It reopened its conversation but stayed idle.
- At 19:53 UTC I used **Stop agent in this room**, then **Start agent in this room**. Band's own
  notice woke it, and it continued from where it had stopped.

I sent no message, changed no file, and gave no hint, approval or instruction. The log shows
"Stopped Coordinator" and "Resumed Coordinator" under my name. Before restarting it, I asked in
the BAND Discord whether this was allowed. No one answered.

The band's final report says it doesn't know why the room stood still. The limit errors are in
the log as `error` messages.

**The Coordinator saw later terms early.** At the start of stage 2 it opened
`vocabulary.json`, which lists words from all four stages. It reported this itself, and says it
passed nothing on.

**What I would change next time**
- Put the Coordinator on a separate plan or provider from the seats that use the most tokens.
- Give the Spec Tester a duty to wake the Coordinator when the room goes quiet.
- Cap the rounds spent on one hard item. Stage 3 took over half of the stage time, and the planner
  was the only item sent back.

## Known gaps

The band reported these itself:

1. **The planner can miss valid upgrades on very hard fleets (stages 3 and 4).** From about 25
   packages whose releases each require different ones, it can leave slots unused although a set
   of upgrades would close an exposure. The specification doesn't allow that. No simulated
   quarter triggered it.
2. **`stage-1/` accepts some edited exports** that it should refuse. It was found after the
   folder was frozen. In later stages, only an edit that also recomputes the checksum gets in.
3. **Restart time depends on the machine.** At full volume, stage 4 takes about 28 s of the 60 s
   allowed on the test machine.
4. **`stage-3/` has little memory to spare** when it restarts after the largest quarter: it uses
   2,430 of 3,072 MiB.
5. **Power loss wasn't tested,** only kills and stops.

## How this entry was prepared

I designed the factory, drafted the mandates and checked the results with help from a separate
Claude assistant. It also helped me write this file and `README.md`. It had no seat in the room
and wrote none of the code under `stage-1/` to `stage-4/`. The seats' setup also had Anthropic's
standard skills available, but the session logs show no seat used one.
