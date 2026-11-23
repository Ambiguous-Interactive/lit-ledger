"""Verify that every selected weekly Playwright spec ran through a terminal result."""

import json
import sys
from pathlib import Path


def all_specs(suite):
    yield from suite["specs"]
    for child in suite.get("suites", []):
        yield from all_specs(child)


def spec_path(path):
    # Accept paths relative to the repository, web workspace, or Playwright testDir.
    return path.replace("\\", "/").removeprefix("web/").removeprefix("e2e/")


def verify(report, required):
    required = {spec_path(path) for path in required}
    stats = report["stats"]
    if report["errors"] or stats["skipped"] or stats["flaky"]:
        raise ValueError(
            "Weekly capture contains runner errors, skipped tests or retries"
        )
    covered = set()
    executed = 0
    for suite in report["suites"]:
        for spec in all_specs(suite):
            for test in spec["tests"]:
                results = test["results"]
                if (
                    test["status"] not in {"expected", "unexpected"}
                    or len(results) != 1
                    or results[0]["status"] not in {"passed", "failed"}
                ):
                    raise ValueError(f"Incomplete weekly test in {spec['file']}")
                covered.add(spec_path(spec["file"]))
                executed += 1
    if covered != required:
        raise ValueError(f"Weekly spec list differs: {sorted(covered ^ required)}")
    if not executed or executed != stats["expected"] + stats["unexpected"]:
        raise ValueError("Weekly test total differs from the recorded results")


if __name__ == "__main__":
    verify(json.loads(Path(sys.argv[1]).read_text()), sys.argv[2:])
