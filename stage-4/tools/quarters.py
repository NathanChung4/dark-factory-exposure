"""Play stage 4 quarters and report each one's loss against the starting policy's.

Run with the kickoff package's Python, from the stage folder:

    python tools/quarters.py --kickoff <kickoff package> --seeds 100-103 \
        [--profile standard,interrupted] [--largest] [--jobs 4] [--url URL]

The starting policy's loss is always worked out offline, by the planner bridge
(tools/planbridge). With --url the planner's loss is measured on the service at
that address, and audited; without it, offline through the same bridge. Offline
play keeps the simulator's checks of every plan but not of what a service
reports.

Two options, offline only, show how much of the loss something could remove.
--slots gives every day that many. --knows tells the planner what a service
cannot know: with "upgrades", what each deployment truly runs; with "teams",
also which teams will carry nothing out today. Such plans are not checked.
"""
import argparse
import concurrent.futures
import json
import pathlib
import subprocess
import sys
import tempfile
import time

STAGE_DIR = pathlib.Path(__file__).resolve().parents[1]
ATTEMPT_DAYS = 28   # how long the service remembers the upgrades of a plan


def build_bridge(target: pathlib.Path) -> pathlib.Path:
    """Compile the planner bridge to `target`."""
    subprocess.run(["go", "build", "-o", str(target), "./tools/planbridge"], cwd=STAGE_DIR,
                   check=True)
    return target


class Offline:
    """Stands in for a service: accepts what the world sends and plans through the bridge."""

    def __init__(self, bridge: pathlib.Path, policy: str, knows: str | None):
        self.policy, self.knows = policy, knows
        self.world = None
        self.releases: dict[str, list] = {}
        self.attempts: list[dict] = []
        self.slowest = 0.0
        self.process = subprocess.Popen([str(bridge)], stdin=subprocess.PIPE,
                                        stdout=subprocess.PIPE, text=True)

    def close(self) -> None:
        """Stop the bridge."""
        self.process.stdin.close()
        self.process.wait()

    def reset(self, _body: dict) -> None:
        """Nothing to clear: each quarter gets its own stand-in."""

    def post(self, path: str, _token: str, body: dict, _key: str):
        """The status and body the world expects."""
        if path == "/plans":
            upgrades = self.plan(body["day"], body["slots"])
            return 201, {"plan": {**body, "upgrades": upgrades}}
        if path == "/releases":
            ecosystem = body.get("ecosystem", "plain")
            self.releases.setdefault(self.world.key_of(body), []).append(
                {"version": body["version"], "day": body["day"], "yanked": False,
                 "requires": [{"package": f"{ecosystem}/{r['package']}", "range": r["range"]}
                              for r in body.get("requires", [])]})
        elif path == "/yanks":
            key = self.world.key_of(body)
            for release in self.releases[key]:
                if self.world.same(key, release["version"], body["version"]):
                    release["yanked"] = True
        created = ("/releases", "/advisories", "/freezes", "/acceptances")
        return (201 if path in created else 200), {}

    def exposures(self) -> list[dict]:
        """The open exposures: as the world has told them, or with `knows`, as they are."""
        world = self.world
        if self.knows:
            found = []
            for deployment_id, running in world.truth.items():
                held = world.live.get(deployment_id, {"held": {}})["held"]
                for advisory_id, (key, _) in world.holding(deployment_id, running).items():
                    opened = held.get(advisory_id, {"opened_day": world.day})["opened_day"]
                    found.append((deployment_id, advisory_id, key, opened))
        else:
            found = [(deployment_id, advisory_id, record["key"], record["opened_day"])
                     for deployment_id, live in world.live.items()
                     for advisory_id, record in live["held"].items()]
        return [{"deployment_id": deployment_id, "advisory_id": advisory_id, "package": key,
                 "opened_day": opened, "fix_by": world.due(advisory_id, opened, world.day),
                 "accepted_until": world.until(deployment_id, advisory_id, world.day)}
                for deployment_id, advisory_id, key, opened in sorted(found)]

    def deployments(self) -> list[dict]:
        """The deployments the planner is given."""
        world = self.world
        runs = world.truth if self.knows else world.reported
        away = world.quarter["days"][world.day].get("unavailable_teams", ()) \
            if self.knows == "teams" else ()
        return [{**row, "packages": runs[deployment_id] or {},
                 "last_scan_day": world.scanned[deployment_id],
                 "freezes": world.frozen.get(deployment_id, [])}
                for deployment_id, row in world.deployments.items() if row["team_id"] not in away]

    def plan(self, day: int, slots: int) -> list:
        """Ask the bridge for the day's plan."""
        world = self.world
        deployments = self.deployments()
        listed = {d["deployment_id"] for d in deployments}
        request = {
            "policy": self.policy, "day": day, "slots": slots, "releases": self.releases,
            "deployments": deployments,
            "exposures": [e for e in self.exposures() if e["deployment_id"] in listed],
            "advisories": [{**a, "package": world.key_of(a), "published_day": a["day"]}
                           for advisory_id, a in world.advisories.items()
                           if advisory_id not in world.gone],
            "attempts": [a for a in self.attempts if a["day"] >= day - ATTEMPT_DAYS],
        }
        started = time.monotonic()
        self.process.stdin.write(json.dumps(request) + "\n")
        self.process.stdin.flush()
        line = self.process.stdout.readline()
        if not line:
            raise RuntimeError("the planner bridge stopped")
        self.slowest = max(self.slowest, time.monotonic() - started)
        upgrades = json.loads(line)
        self.attempts += [{"day": day, "deployment_id": u["deployment_id"],
                           "package": world.key_of(u), "version": u["version"]} for u in upgrades]
        return upgrades


def offline_loss(sim, bridge: pathlib.Path, quarter: dict, policy: str, knows: str | None = None):
    """The loss of `policy` on the quarter, and the slowest plan in seconds."""
    service = Offline(bridge, policy, knows)

    class Unlisted(sim.World):
        """A world that does not list exposures: there is no service to list them."""

        def compare(self) -> None:
            pass

    class Unchecked(Unlisted):
        """A world whose planner sees what truly runs, so that its plans do not fit what
        the service was told and cannot be checked against it."""

        def allowed(self, upgrade, done: set) -> None:
            done.add((upgrade["deployment_id"], self.key_of(upgrade)))

        def conflict(self, upgrades: list) -> str | None:
            return None

        def closing(self, *_args) -> list | None:
            return None

    service.world = (Unchecked if knows else Unlisted)(quarter, service)
    try:
        return service.world.play().loss, service.slowest
    finally:
        service.close()


def service_loss(sim, url: str, quarter: dict):
    """The loss the service at `url` ends the quarter with, and its slowest answer."""
    service = sim.Http(url)
    try:
        world = sim.World(quarter, service)
        loss = world.play().loss
        sim.audit(world)
        return loss, service.slowest
    finally:
        service.close()


def seed_list(text: str) -> list[int]:
    """Seeds from "1,2,7" or "100-109"."""
    seeds = []
    for part in text.split(","):
        first, _, last = part.partition("-")
        seeds += range(int(first), int(last or first) + 1)
    return seeds


def simulator(kickoff: pathlib.Path):
    """The kickoff package's stage 4 world and its score of a quarter."""
    sys.path.append(str(kickoff / "challenges" / "exposure" / "test"))
    import held  # pylint: disable=import-outside-toplevel,import-error
    import world_4  # pylint: disable=import-outside-toplevel,import-error
    return world_4, held.quarter_score


def play(args, bridge: pathlib.Path, profile: str, seed: int):
    """One row of the table: the quarter's loss, starting loss, score and slowest answer."""
    sim, quarter_score = simulator(args.kickoff)

    def quarter() -> dict:
        """The quarter as asked for. Playing one changes it, so each play takes its own."""
        size = sim.largest(profile) if args.largest else {}
        made = sim.make_quarter(seed, profile=profile, **size)
        if args.slots is not None:
            for day in made["days"]:
                day["slots"] = args.slots
        return made

    start_loss, _ = offline_loss(sim, bridge, quarter(), "starting")
    if args.url:
        loss, slowest = service_loss(sim, args.url, quarter())
    else:
        loss, slowest = offline_loss(sim, bridge, quarter(), "plan", args.knows)
    return loss, start_loss, quarter_score(loss, start_loss), slowest


def main() -> None:
    """Play the quarters and print the table."""
    parser = argparse.ArgumentParser(description=__doc__.partition("\n")[0])
    parser.add_argument("--kickoff", required=True, type=pathlib.Path)
    parser.add_argument("--seeds", type=seed_list, default=seed_list("100-103"))
    parser.add_argument("--profile", default="standard,shared,staggered,interrupted",
                        help="the simulator's kinds of quarter")
    parser.add_argument("--largest", action="store_true", help="quarters at the full data volume")
    parser.add_argument("--slots", type=int, help="slots every day, instead of the quarter's")
    parser.add_argument("--knows", choices=("upgrades", "teams"),
                        help="what the planner is told that a service cannot know")
    parser.add_argument("--jobs", type=int, default=1, help="quarters played at once")
    parser.add_argument("--url", help="a running service to measure instead of the offline planner")
    args = parser.parse_args()
    if args.url and (args.knows or args.jobs != 1):
        parser.error("--url plays one quarter at a time, and as the service knows it")

    means, scores = [], []
    with tempfile.TemporaryDirectory() as scratch, \
            concurrent.futures.ProcessPoolExecutor(args.jobs) as pool:
        bridge = build_bridge(pathlib.Path(scratch) / "planbridge")
        print(f"{'profile':>11} {'seed':>6} {'loss':>12} {'starting':>12} {'score':>6} "
              f"{'slowest s':>9}")
        profiles = args.profile.split(",")
        running = {(profile, seed): pool.submit(play, args, bridge, profile, seed)
                   for profile in profiles for seed in args.seeds}
        for (profile, seed), done in running.items():
            loss, start_loss, score, slowest = done.result()
            scores.append(score)
            print(f"{profile:>11} {seed:>6} {loss:>12} {start_loss:>12} {score:>6} "
                  f"{slowest:>9.3f}", flush=True)
        for number, profile in enumerate(profiles):
            of_profile = scores[number * len(args.seeds):][:len(args.seeds)]
            means.append(f"{profile} {sum(of_profile) / len(of_profile):.1f}")
    print(f"mean score{', largest' if args.largest else ''}: {', '.join(means)}; "
          f"all {len(scores)} quarters {sum(scores) / len(scores):.1f}")


if __name__ == "__main__":
    main()
