"""Publish owner-approved, calibrated weekly review proposals using the Actions token."""

from datetime import datetime, timedelta
import hashlib
import html
import json
import os
from pathlib import Path
import re
import subprocess


def approval(config, model):
    runs = config.get("shadow_runs", [])
    if (
        config.get("model") != model
        or not model
        or not all(
            type(config.get(k)) in (int, float) and low <= config[k] <= 1
            for k, low in (("precision", 0.70), ("approval_rate", 0.60))
        )
        or type(config.get("false_high")) is not int
        or not 0 <= config["false_high"] <= 1
        or not isinstance(runs, list)
        or len(runs) != 2
        or not all(type(run) is int and run > 0 for run in runs)
        or runs[0] == runs[1]
    ):
        raise ValueError(
            "Publication requires an eligible reviewed model and two shadow runs"
        )


def api(path, *, payload=None, paginate=False):
    args = ["gh", "api", path]
    if paginate:
        args.extend(["--paginate", "--slurp"])
    if payload is not None:
        args.extend(["--method", "POST", "--input", "-"])
    response = subprocess.run(
        args,
        input=json.dumps(payload) if payload else None,
        text=True,
        capture_output=True,
    )
    if response.returncode:
        raise RuntimeError(
            f"GitHub API operation failed for {path}: {response.stderr[:300]}"
        )
    return json.loads(response.stdout)


def verify_shadow_runs(base, runs, model, branch):
    dates = []
    for run in runs:
        path = f"{base}/actions/runs/{run}"
        meta = api(path)
        if (
            meta["path"] != ".github/workflows/weekly-improvement.yml"
            or meta["head_branch"] != branch
            or meta["conclusion"] not in ("success", "failure")
        ):
            raise ValueError(
                "Shadow run must be a finished default-branch weekly review"
            )
        jobs = [
            job
            for page in api(path + "/jobs?per_page=100", paginate=True)
            for job in page["jobs"]
        ]
        if not any(
            step["name"] == f"Shadow report complete ({model})"
            and step["conclusion"] == "success"
            for job in jobs
            if job["name"] == "review" and job["conclusion"] == "success"
            for step in job.get("steps", [])
        ):
            raise ValueError(
                "Shadow run lacks a complete report for the approved model"
            )
        dates.append(datetime.fromisoformat(meta["created_at"].replace("Z", "+00:00")))
    if abs(dates[1].date() - dates[0].date()) < timedelta(days=7):
        raise ValueError("Shadow reports must span two weekly runs")


def proposals(report, issues, run_id):
    if report.get("complete") is not True:
        return []
    bodies = [
        issue.get("body") or ""
        for issue in issues
        if "pull_request" not in issue
        and issue["user"]["login"] == "github-actions[bot]"
    ]
    run_marker = f"<!-- weekly-review-run:{run_id} -->"
    remaining = max(0, 3 - sum(run_marker in body for body in bodies))
    seen = {
        marker
        for body in bodies
        for marker in re.findall(r"<!-- weekly-review:[0-9a-f]{64} -->", body)
    }
    checkpoints = {s["checkpoint"]: s for s in report["checkpoints"]}
    result = []
    for finding in report["findings"]:
        identity = [
            finding[k].strip().casefold() for k in ("checkpoint", "category", "element")
        ]
        digest = hashlib.sha256(json.dumps(identity).encode()).hexdigest()
        marker = f"<!-- weekly-review:{digest} -->"
        if marker in seen or len(result) >= remaining:
            continue
        seen.add(marker)
        title = "Weekly review · " + " ".join(finding["impact"].split())[:150]
        screen = checkpoints[finding["checkpoint"]]
        evidence = "\n".join(
            [
                f"Checkpoint: {finding['checkpoint']} ({screen['viewport']}, {screen['route']})",
                f"Expected: {screen['expected']}",
                f"Observed: {screen['observed']}",
                f"Element: {finding['element']}",
                f"Potential impact: {finding['impact']}",
                f"Reproduction check: {finding['check']}",
            ]
        )
        body = f"Automated proposal for owner review.\n\n<pre>{html.escape(evidence)}</pre>\n\n{marker}\n{run_marker}"
        result.append((title, body))
    return result


def main():
    report = json.loads(Path("weekly-review.json").read_text())
    config = json.loads(os.environ["UI_REVIEW_APPROVAL"])
    approval(config, report["model"])
    repo = os.environ["GITHUB_REPOSITORY"]
    base = f"repos/{repo}"
    verify_shadow_runs(
        base, config["shadow_runs"], report["model"], os.environ["DEFAULT_BRANCH"]
    )
    issues = [
        issue
        for page in api(base + "/issues?state=all&per_page=100", paginate=True)
        for issue in page
    ]
    run = os.environ["GITHUB_RUN_ID"]
    candidates = proposals(report, issues, run)
    if candidates:
        labels = api(base + "/labels?per_page=100", paginate=True)
        if not any(
            label["name"] == "needs-owner-review" for page in labels for label in page
        ):
            api(
                base + "/labels",
                payload={"name": "needs-owner-review", "color": "e4e669"},
            )
    for title, body in candidates:
        link = f"{os.environ['GITHUB_SERVER_URL']}/{repo}/actions/runs/{run}"
        api(
            base + "/issues",
            payload={
                "title": title,
                "body": body + f"\n\n[Browser evidence and report]({link})",
                "labels": ["needs-owner-review"],
            },
        )
    print(f"Published {len(candidates)} proposals")


if __name__ == "__main__":
    main()
