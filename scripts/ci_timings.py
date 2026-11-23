"""Report creation-to-gate latency and runner usage for a PR cohort as JSON."""

import argparse
from collections import Counter
from collections.abc import Iterator, Sequence
from datetime import datetime
import json
import math
import re
import subprocess
from urllib.parse import urlencode


def nearest_rank(values: Sequence[float], fraction: float) -> float | None:
    if not values:
        return None
    return sorted(values)[math.ceil(len(values) * fraction) - 1]


def seconds(start: str, end: str) -> int:
    return int(
        (
            datetime.fromisoformat(end.replace("Z", "+00:00"))
            - datetime.fromisoformat(start.replace("Z", "+00:00"))
        ).total_seconds()
    )


def measure_run(run: dict, jobs: list[dict]) -> dict:
    created = run["created_at"]
    gate = [
        j
        for j in jobs
        if j["name"] == "CI Success"
        and j["run_attempt"] == run["run_attempt"]
        and j["conclusion"] == "success"
    ]
    green = run["conclusion"] == "success"
    if green and (len(gate) != 1 or not gate[0]["completed_at"]):
        raise ValueError(f"Run {run['id']} is missing its successful final CI Success")
    active = [
        j
        for j in jobs
        if j["started_at"]
        and j["completed_at"]
        and j["conclusion"] != "skipped"
        and j["started_at"] >= created
    ]
    failures = [
        s["completed_at"]
        for j in active
        for s in [j, *j["steps"]]
        if s["conclusion"] in ("failure", "timed_out") and s["completed_at"]
    ]
    return {
        "verdict_seconds": seconds(created, gate[0]["completed_at"]) if green else None,
        "initial_queue_seconds": min(
            (seconds(created, j["started_at"]) for j in active), default=None
        ),
        "first_failure_seconds": seconds(created, min(failures)) if failures else None,
        "runner_seconds": sum(
            seconds(j["started_at"], j["completed_at"]) for j in active
        ),
        "attempts": run["run_attempt"],
        "jobs": [
            {
                "name": j["name"],
                "attempt": j["run_attempt"],
                "conclusion": j["conclusion"],
                "seconds": seconds(j["started_at"], j["completed_at"]),
                "steps": {
                    s["name"]: seconds(s["started_at"], s["completed_at"])
                    for s in j["steps"]
                    if s.get("started_at")
                    and s.get("completed_at")
                    and s.get("conclusion") != "skipped"
                },
            }
            for j in active
        ],
    }


def api(endpoint: str) -> dict | list:
    return json.loads(subprocess.check_output(["gh", "api", endpoint]))


def pages(endpoint: str, key: str, **filters: str) -> Iterator[dict]:
    page = 1
    while True:
        params = urlencode(dict(filters, per_page=100, page=page))
        records = api(f"{endpoint}?{params}")[key]
        yield from records
        if len(records) < 100:
            return
        page += 1


def pr_number(base: str, run: dict) -> int:
    attached = run["pull_requests"]
    if len(attached) == 1:
        return attached[0]["number"]
    associated = api(f"{base}/commits/{run['head_sha']}/pulls?per_page=100")
    matching = [
        p
        for p in associated
        if p["head"]["ref"] == run["head_branch"]
        and p["base"]["ref"] == "main"
        and p["head"].get("repo")
        and run.get("head_repository")
        and p["head"]["repo"]["id"] == run["head_repository"]["id"]
    ]
    if len(matching) != 1:
        raise ValueError(f"Cannot attribute successful run {run['id']} to a unique PR")
    return matching[0]["number"]


def cache_evidence(repo: str, run_id: int, attempt: int) -> dict:
    """Actions only exposes exact restore output via logs, which can expire."""
    run = subprocess.run(
        [
            "gh",
            "run",
            "view",
            str(run_id),
            "--repo",
            repo,
            "--attempt",
            str(attempt),
            "--log",
        ],
        stdout=subprocess.PIPE,
        text=True,
    )
    if run.returncode:
        return {"available": False}
    # Count only unambiguous cache restore/miss messages. Some action versions
    # emit neither, so report observations instead of inferring a hit ratio.
    return {
        "available": True,
        "restore_messages": len(
            re.findall(r"Cache restored from key:", run.stdout, re.I)
        ),
        "miss_messages": len(
            re.findall(r"Cache not found for input keys:", run.stdout, re.I)
        ),
    }


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo", required=True, help="GitHub owner/repository")
    parser.add_argument(
        "--since", required=True, help="First UTC rollout date or timestamp"
    )
    parser.add_argument("--until", help="Last UTC date or timestamp (inclusive)")
    parser.add_argument("--samples", type=int, default=20)
    parser.add_argument(
        "--cache-logs",
        action="store_true",
        help="Also download selected green job logs",
    )
    parser.add_argument(
        "--nightly-workflow", help="Nightly workflow filename to include"
    )
    args = parser.parse_args()
    if args.samples < 1:
        parser.error("--samples must be positive")
    base = f"repos/{args.repo}"
    green_prs = set()
    rows = []
    sample = []
    for run in pages(
        f"{base}/actions/workflows/ci.yml/runs",
        "workflow_runs",
        event="pull_request",
        status="completed",
        created=f"{args.since}..{args.until}" if args.until else f">={args.since}",
    ):
        jobs = list(
            pages(f"{base}/actions/runs/{run['id']}/jobs", "jobs", filter="all")
        )
        row = {
            "id": run["id"],
            "created_at": run["created_at"],
            "url": run["html_url"],
            "branch": run["head_branch"],
            "conclusion": run["conclusion"],
            **measure_run(run, jobs),
        }
        rows.append(row)
        if run["conclusion"] == "success":
            number = pr_number(base, run)
            row["pr"] = number
            if number not in green_prs:
                green_prs.add(number)
                sample.append(row)
                if args.cache_logs:
                    row["cache_logs"] = cache_evidence(
                        args.repo, run["id"], run["run_attempt"]
                    )
        if len(sample) == args.samples:
            break
    verdicts = [r["verdict_seconds"] for r in sample]
    p95 = nearest_rank(verdicts, 0.95)
    outcomes = Counter(r["conclusion"] for r in rows)
    report = {
        "green_pr_count": len(sample),
        "completed_run_count": len(rows),
        "p95_green_pr_seconds": p95,
        "meets_5m_target": p95 < 300 if len(sample) >= 20 else None,
        "p95_initial_queue_seconds": nearest_rank(
            [r["initial_queue_seconds"] for r in sample], 0.95
        ),
        "p95_first_failure_seconds": nearest_rank(
            [
                r["first_failure_seconds"]
                for r in rows
                if r["first_failure_seconds"] is not None
            ],
            0.95,
        ),
        "runner_minutes_all_attempts": sum(r["runner_seconds"] for r in rows) / 60,
        "outcomes": outcomes,
        "cancellation_rate": outcomes["cancelled"] / len(rows) if rows else None,
        "extra_attempts": sum(r["attempts"] - 1 for r in rows),
        "green_sample_run_ids": [r["id"] for r in sample],
        "runs": rows,
    }
    if args.nightly_workflow and rows:
        nightly = pages(
            f"{base}/actions/workflows/{args.nightly_workflow}/runs",
            "workflow_runs",
            status="completed",
            event="schedule",
            created=f"{rows[-1]['created_at']}..{args.until}"
            if args.until
            else f">={rows[-1]['created_at']}",
        )
        report["nightly_runs"] = [
            {"url": r["html_url"], "conclusion": r["conclusion"]} for r in nightly
        ]
    print(json.dumps(report, indent=2))


if __name__ == "__main__":
    main()
