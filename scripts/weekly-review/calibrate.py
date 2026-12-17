"""Replay a frozen paired browser corpus, blind the findings, and score human labels."""

import argparse
import csv
import hashlib
import json
import os
import re
import secrets
import shutil
from collections import Counter, defaultdict
from itertools import product
from pathlib import Path

import review

MODELS = ("gpt-6-luna", "gpt-6.1-terra")
REPEATS = (1, 2)
TASKS = ("clipping", "focus", "recovery", "name", "persistence", "contrast")
GRADES = ("valid", "approved", "matches_seed", "deterministic", "duplicate")


def read_json(path):
    return json.loads(path.read_text(encoding="utf-8"))


def save(path, value):
    temporary = path.with_suffix(".tmp")
    temporary.write_text(json.dumps(value, indent=2) + "\n", encoding="utf-8")
    temporary.replace(path)


def corpus(root):
    labels = read_json(root / "labels.json")
    if Counter((case["task"], case["seeded"]) for case in labels) != Counter(
        product(TASKS, (True, False))
    ):
        raise ValueError("Expected six matched pairs")
    result = {}
    digest = hashlib.sha256(Path(review.__file__).read_bytes())
    digest.update((root / "labels.json").read_bytes())
    for case in labels:
        checkpoint = case["checkpoint"]
        if Path(checkpoint).name != checkpoint or checkpoint in result:
            raise ValueError("Invalid or repeated checkpoint")
        directory = root / "screens" / checkpoint
        screen_path = directory / "weekly-screen.json"
        screen = review.load_screen(screen_path)
        if screen["checkpoint"] != checkpoint:
            raise ValueError("Screen identity mismatch")
        image = directory / "weekly-screen.png"
        digest.update(screen_path.read_bytes())
        digest.update(image.read_bytes())
        result[checkpoint] = (screen, image)
    return labels, result, digest.hexdigest()


def csv_text(text):
    # Spreadsheet applications may interpret imported text as a formula.
    return "'" + text if text.lstrip().startswith(("=", "+", "-", "@")) else text


def replay(root):
    labels, screens, digest = corpus(root)
    key = os.environ.get("OPENAI_API_KEY")
    if not key:
        raise ValueError(
            "Replay requires OPENAI_API_KEY; capture and scoring work offline"
        )
    manifest = root / "replay.json"
    if manifest.exists() and read_json(manifest) != digest:
        raise ValueError("Evidence or judge changed; capture a fresh corpus")
    save(manifest, digest)
    output = root / "responses"
    output.mkdir(exist_ok=True)
    calls = list(product(labels, MODELS, REPEATS))
    secrets.SystemRandom().shuffle(calls)
    for case, model, repetition in calls:
        checkpoint = case["checkpoint"]
        path = output / f"{checkpoint}-{model}-{repetition}.json"
        if path.exists():
            continue
        screen, image = screens[checkpoint]
        findings, metadata = review.analyze([screen], model, key, [(checkpoint, image)])
        save(
            path,
            {
                "model": model,
                "repeat": repetition,
                "checkpoint": checkpoint,
                "metadata": metadata,
                "findings": [
                    {"id": secrets.token_hex(12), "finding": finding}
                    for finding in findings
                ],
            },
        )
    if not (root / "blind.csv").exists():
        rows = []
        for response in responses(root, labels):
            checkpoint = response["checkpoint"]
            for record in response["findings"]:
                finding = record["finding"]
                rows.append(
                    {
                        "id": record["id"],
                        "evidence": f"screens/{checkpoint}/weekly-screen.json",
                        "element": csv_text(finding["element"]),
                        "impact": csv_text(finding["impact"]),
                        "check": csv_text(finding["check"]),
                        **dict.fromkeys(GRADES, ""),
                    }
                )
        secrets.SystemRandom().shuffle(rows)
        with (root / "blind.csv").open("x", newline="", encoding="utf-8") as file:
            writer = csv.DictWriter(
                file,
                fieldnames=["id", "evidence", "element", "impact", "check", *GRADES],
            )
            writer.writeheader()
            writer.writerows(rows)


def grader_bundle(root, output):
    """Copy only the shuffled sheet and the two artifacts for each opaque screen."""
    _, screens, _ = corpus(root)
    output.mkdir()
    shutil.copyfile(root / "blind.csv", output / "blind.csv")
    for checkpoint in sorted(screens):
        directory = output / "screens" / checkpoint
        directory.mkdir(parents=True)
        for name in ("weekly-screen.json", "weekly-screen.png"):
            shutil.copyfile(root / "screens" / checkpoint / name, directory / name)


def responses(root, labels):
    for case, model, repetition in product(labels, MODELS, REPEATS):
        checkpoint = case["checkpoint"]
        record = read_json(
            root / "responses" / f"{checkpoint}-{model}-{repetition}.json"
        )
        if (record["model"], record["repeat"], record["checkpoint"]) != (
            model,
            repetition,
            checkpoint,
        ):
            raise ValueError("Mismatched replay record")
        yield record


def choose_model(variants):
    luna, terra = MODELS
    a, b = variants[luna], variants[terra]
    if not a["eligible"]:
        return terra if b["eligible"] else None
    if b["eligible"]:
        cheap, candidate = set(a["recovered_both"]), set(b["recovered_both"])
        if len(candidate) >= len(cheap) and (
            candidate - cheap or b["unsupported"] < a["unsupported"]
        ):
            return terra
    return luna


def evidence_scores(counts, recovered, tasks):
    return {
        "findings": counts["total"],
        "precision": counts["valid"] / counts["total"] if counts["total"] else None,
        "approval_rate": counts["approved"] / counts["total"]
        if counts["total"]
        else None,
        "seeded_tasks": sorted(tasks),
        "recovered_both": sorted(recovered & tasks),
        "repeatable_recall": len(recovered & tasks) / len(tasks) if tasks else None,
    }


def score(root):
    labels, screens, digest = corpus(root)
    if read_json(root / "replay.json") != digest:
        raise ValueError("Scoring must use the frozen evidence and judge")
    cases = {case["checkpoint"]: case for case in labels}
    targets = defaultdict(set)
    for case in labels:
        if case["seeded"]:
            screen, _ = screens[case["checkpoint"]]
            measured = screen["status"] == "failed" or bool(screen["violations"])
            targets["deterministic" if measured else "judgment"].add(case["task"])
    grades = {}
    with (root / "blind.csv").open(newline="", encoding="utf-8") as file:
        for row in csv.DictReader(file):
            if row["id"] in grades or any(
                row[field] not in ("yes", "no") for field in GRADES
            ):
                raise ValueError("Every finding needs one complete yes/no grade")
            grades[row["id"]] = {field: row[field] == "yes" for field in GRADES}
    counts = defaultdict(Counter)
    groups = defaultdict(Counter)
    recovered = defaultdict(set)
    group_recovered = defaultdict(set)
    for response in responses(root, labels):
        model = response["model"]
        stats = counts[model]
        case = cases[response["checkpoint"]]
        actual = response["metadata"]["model"]
        if not re.fullmatch(re.escape(model) + r"(-\d{4}-\d{2}-\d{2})?", actual):
            raise ValueError("Returned model does not match the comparison arm")
        cost = response["metadata"]["estimated_cost_usd"]
        if cost is None:
            stats["unpriced"] += 1
        else:
            stats["cost"] += cost
        for record in response["findings"]:
            grade = grades.pop(record["id"])
            if (grade["approved"] or grade["matches_seed"]) and not grade["valid"]:
                raise ValueError("An approved or seed-matched finding must be valid")
            if grade["matches_seed"] and not case["seeded"]:
                raise ValueError("A control cannot match a seeded defect")
            name = "deterministic" if grade["deterministic"] else "judgment"
            if grade["matches_seed"]:
                group_recovered[model, name, response["repeat"]].add(case["task"])
                recovered[model, response["repeat"]].add(case["task"])
            stats.update({key: int(value) for key, value in grade.items()})
            stats["total"] += 1
            group = groups[model, name]
            group["total"] += 1
            group["valid"] += grade["valid"]
            group["approved"] += grade["approved"]
            if not case["seeded"] and not grade["valid"]:
                stats["control_false_positives"] += 1
            if not grade["valid"] and record["finding"]["severity"] in (
                "high",
                "critical",
            ):
                stats["false_high"] += 1
    if grades:
        raise ValueError("Unknown finding grades in blind.csv")
    variants = {}
    for model in MODELS:
        stats = counts[model]
        precision = stats["valid"] / max(stats["total"], 1)
        approval = stats["approved"] / max(stats["total"], 1)
        variants[model] = {
            "findings": stats["total"],
            "precision": precision,
            "approval_rate": approval,
            "unsupported": stats["total"] - stats["valid"],
            "false_high": stats["false_high"],
            "duplicates": stats["duplicate"],
            "deterministic_findings": stats["deterministic"],
            "recovered_both": sorted(recovered[model, 1] & recovered[model, 2]),
            "recovered_by_repeat": [sorted(recovered[model, r]) for r in REPEATS],
            "estimated_cost_usd": None if stats["unpriced"] else stats["cost"],
            "control_false_positives": stats["control_false_positives"],
            "by_evidence": {
                name: evidence_scores(
                    groups[model, name],
                    group_recovered[model, name, 1] & group_recovered[model, name, 2],
                    targets[name],
                )
                for name in ("judgment", "deterministic")
            },
            "eligible": precision >= 0.70
            and approval >= 0.60
            and stats["false_high"] <= 1,
        }
    result = {
        "schema_version": 1,
        "selected_model": choose_model(variants),
        "models": variants,
    }
    save(root / "score.json", result)
    print(json.dumps(result, indent=2))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=["replay", "grader-bundle", "score"])
    parser.add_argument("--run-dir", type=Path, required=True)
    parser.add_argument("--output-dir", type=Path, help="New grader bundle directory")
    args = parser.parse_args()
    if args.command == "grader-bundle":
        if args.output_dir is None:
            parser.error("grader-bundle requires --output-dir")
        grader_bundle(args.run_dir, args.output_dir)
    else:
        (replay if args.command == "replay" else score)(args.run_dir)
