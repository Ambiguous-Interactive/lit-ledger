"""Decide whether the weekly UI review report may publish an issue.

Reads the report produced by scripts/weekly-review/review.py, applies the
publish gate — a complete report, a named review model, and a capture job
that finished every selected spec — and prints the GitHub Actions
step-output lines. The workflow redirects this script's stdout into
``$GITHUB_OUTPUT``:

    python3 scripts/weekly-review/completeness.py weekly-review.json \
        --coverage "$COVERAGE" >> "$GITHUB_OUTPUT"
"""

from __future__ import annotations

import argparse
import json
import re
import sys
from pathlib import Path

# Review model IDs arrive from an external grader; constrain them to a
# single-line slug before the value reaches a workflow output (and from
# there an issue title).
MODEL_ID_PATTERN = re.compile(r"[a-zA-Z0-9._-]{1,100}")


def validate_model(model: str) -> str:
    """Return the model ID if it is a safe slug, else raise ValueError."""
    if not MODEL_ID_PATTERN.fullmatch(model):
        raise ValueError("Invalid returned model ID")
    return model


def output_lines(report: dict, coverage: str) -> list[str]:
    """The GITHUB_OUTPUT lines for one report: model first when eligible,
    then eligible=true|false."""
    eligible = (
        report.get("complete") is True
        and bool(report.get("model"))
        and coverage == "true"
    )
    lines = []
    if eligible:
        model = report["model"]
        lines.append(f"model={validate_model(model)}")
    lines.append(f"eligible={str(eligible).lower()}")
    return lines


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument(
        "report", type=Path, help="path to the weekly review report JSON"
    )
    parser.add_argument(
        "--coverage",
        required=True,
        help="capture job's finished output ('true' when every selected spec ran)",
    )
    args = parser.parse_args(argv)
    report = json.loads(args.report.read_text(encoding="utf-8"))
    for line in output_lines(report, args.coverage):
        print(line)
    return 0


if __name__ == "__main__":
    sys.exit(main())
