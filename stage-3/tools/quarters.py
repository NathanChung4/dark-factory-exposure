"""Play stage 3 quarters and report each one's loss against the starting policy's.

Run with the kickoff package's Python, from the stage folder:

    python tools/quarters.py --kickoff <kickoff package> --seeds 100-109 \
        [--profile shared] [--largest] [--slots 1000] [--url URL]

The starting policy's loss is always worked out offline, by the planner bridge
(tools/planbridge). With --url the planner's loss is measured on the service at
that address, and audited; without it, offline through the same bridge. Offline
play keeps the simulator's checks of every plan but not of what a service
reports. --slots gives every day that many, to see how much of the loss more
slots could remove.
"""
import argparse
import json
import pathlib
import subprocess
import sys
import tempfile
import time

STAGE_DIR = pathlib.Path(__file__).resolve().parents[1]


def build_bridge(target: pathlib.Path) -> pathlib.Path:
    """Compile the planner bridge to `target`."""
    subprocess.run(["go", "build", "-o", str(target), "./tools/planbridge"], cwd=STAGE_DIR,
                   check=True)
    return target


class Offline:
    """Stands in for a service: accepts what the world sends and plans through the bridge."""

    def __init__(self, sim, bridge: pathlib.Path, policy: str):
        self.sim, self.policy = sim, policy
        self.world = None
        self.releases: dict[str, list] = {}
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
        return (201 if path in ("/releases", "/advisories", "/freezes") else 200), {}

    def plan(self, day: int, slots: int) -> list:
        """Ask the bridge for the day's plan, from what the world has told."""
        world = self.world
        exposures = []
        for deployment_id, advisory_id, held in world.pairs():
            severity = world.advisories[advisory_id]["severity"]
            exposures.append({"deployment_id": deployment_id, "advisory_id": advisory_id,
                              "package": held["package"], "opened_day": held["opened_day"],
                              "fix_by": self.sim.fix_by(held["opened_day"], severity)})
        request = {
            "policy": self.policy, "day": day, "slots": slots, "releases": self.releases,
            "exposures": exposures,
            "advisories": [{**a, "package": world.key_of(a), "published_day": a["day"]}
                           for a in world.advisories.values()],
            "deployments": [{**row, "packages": world.reported[deployment_id] or {},
                             "freezes": world.frozen.get(deployment_id, [])}
                            for deployment_id, row in world.deployments.items()],
        }
        started = time.monotonic()
        self.process.stdin.write(json.dumps(request) + "\n")
        self.process.stdin.flush()
        line = self.process.stdout.readline()
        if not line:
            raise RuntimeError("the planner bridge stopped")
        self.slowest = max(self.slowest, time.monotonic() - started)
        return json.loads(line)


def offline_loss(sim, bridge: pathlib.Path, quarter: dict, policy: str):
    """The loss of `policy` on the quarter, and the slowest plan in seconds."""
    service = Offline(sim, bridge, policy)

    class Unchecked(sim.World):
        """A world that does not list exposures: there is no service to list them."""

        def compare(self) -> None:
            pass

    service.world = Unchecked(quarter, service)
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


def quarter_of(sim, args, seed: int) -> dict:
    """The seed's quarter as asked for. Playing one changes it, so each play takes its own."""
    size = sim.largest(args.profile) if args.largest else {}
    quarter = sim.make_quarter(seed, profile=args.profile, **size)
    if args.slots is not None:
        for day in quarter["days"]:
            day["slots"] = args.slots
    return quarter


def main() -> None:
    """Play the quarters and print the table."""
    parser = argparse.ArgumentParser(description=__doc__.partition("\n")[0])
    parser.add_argument("--kickoff", required=True, type=pathlib.Path)
    parser.add_argument("--seeds", type=seed_list, default=seed_list("100-109"))
    parser.add_argument("--profile", default="standard", help="the simulator's kind of quarter")
    parser.add_argument("--largest", action="store_true", help="quarters at the full data volume")
    parser.add_argument("--slots", type=int, help="slots every day, instead of the quarter's")
    parser.add_argument("--url", help="a running service to measure instead of the offline planner")
    args = parser.parse_args()

    sys.path.append(str(args.kickoff / "challenges" / "exposure" / "test"))
    import held  # pylint: disable=import-outside-toplevel,import-error
    import world_3 as sim  # pylint: disable=import-outside-toplevel,import-error

    scores = []
    with tempfile.TemporaryDirectory() as scratch:
        bridge = build_bridge(pathlib.Path(scratch) / "planbridge")
        print(f"{'seed':>6} {'loss':>12} {'starting':>12} {'score':>6} {'slowest s':>9}")
        for seed in args.seeds:
            start_loss, _ = offline_loss(sim, bridge, quarter_of(sim, args, seed), "starting")
            if args.url:
                loss, slowest = service_loss(sim, args.url, quarter_of(sim, args, seed))
            else:
                loss, slowest = offline_loss(sim, bridge, quarter_of(sim, args, seed), "plan")
            scores.append(held.quarter_score(loss, start_loss))
            print(f"{seed:>6} {loss:>12} {start_loss:>12} {scores[-1]:>6} {slowest:>9.3f}",
                  flush=True)
    print(f"{args.profile}{' largest' if args.largest else ''}: mean score over "
          f"{len(scores)} quarters: {sum(scores) / len(scores):.1f}")


if __name__ == "__main__":
    main()
