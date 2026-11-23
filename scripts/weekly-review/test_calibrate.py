import unittest
import csv
import json
from collections import Counter
from contextlib import redirect_stdout
from io import StringIO
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest.mock import patch

from calibrate import (
    MODELS,
    TASKS,
    choose_model,
    evidence_scores,
    grader_bundle,
    replay,
    score,
)


class SelectionTests(unittest.TestCase):
    def test_only_repeatable_additional_signal_earns_upgrade(self):
        luna, terra = MODELS
        baseline = dict(eligible=True, recovered_both=["focus"], unsupported=1)
        variants = {model: baseline.copy() for model in MODELS}
        self.assertEqual(choose_model(variants), luna)
        variants[terra]["recovered_both"] = ["focus", "clipping"]
        self.assertEqual(choose_model(variants), terra)
        variants[terra]["eligible"] = False
        self.assertEqual(choose_model(variants), luna)
        variants[luna]["eligible"] = False
        self.assertIsNone(choose_model(variants))

    def test_scores_keep_judgment_and_measurement_denominators_separate(self):
        metrics = evidence_scores(
            Counter(total=4, valid=3, approved=2),
            {"clipping", "recovery"},
            {"focus", "clipping"},
        )
        self.assertEqual(metrics["precision"], 0.75)
        self.assertEqual(metrics["repeatable_recall"], 0.5)
        self.assertIsNone(evidence_scores(Counter(), set(), set())["precision"])

    def test_blind_bundle_and_per_group_repeatability_in_full_score(self):
        with TemporaryDirectory() as tmp:
            root = Path(tmp) / "corpus"
            labels = []
            expected_files = {"blind.csv"}
            for task_index, task in enumerate(TASKS):
                for seeded in (True, False):
                    checkpoint = f"screen-{task_index}-{int(seeded)}"
                    labels.append(dict(checkpoint=checkpoint, task=task, seeded=seeded))
                    folder = root / "screens" / checkpoint
                    folder.mkdir(parents=True)
                    screen = dict(
                        checkpoint=checkpoint,
                        route="/library",
                        viewport="desktop",
                        expected="Reach Save",
                        observed="Save visible",
                        status="failed" if seeded and task != "recovery" else "passed",
                        overflow=False,
                        violations=[],
                        snapshot='button "Save"',
                    )
                    (folder / "weekly-screen.json").write_text(json.dumps(screen))
                    (folder / "weekly-screen.png").write_bytes(b"image")
                    (folder / "ground-truth.json").write_text(json.dumps(seeded))
                    expected_files.update(
                        f"screens/{checkpoint}/weekly-screen.{ext}"
                        for ext in ["json", "png"]
                    )
            (root / "labels.json").write_text(json.dumps(labels))
            cases = {case["checkpoint"]: case for case in labels}

            def analyze(evidence, model, key, images):
                seeded = cases[evidence[0]["checkpoint"]]["seeded"]
                findings = (
                    [
                        dict(
                            element="Save",
                            impact="Impact",
                            check="Check",
                            severity="medium",
                        )
                    ]
                    if seeded
                    else []
                )
                return findings, dict(model=model, estimated_cost_usd=0)

            with (
                patch("review.analyze", side_effect=analyze),
                patch.dict("os.environ", OPENAI_API_KEY="test"),
            ):
                replay(root)

            grader = Path(tmp) / "grader"
            grader_bundle(root, grader)
            self.assertEqual(
                {
                    str(path.relative_to(grader))
                    for path in grader.rglob("*")
                    if path.is_file()
                },
                expected_files,
            )
            with (grader / "blind.csv").open() as stream:
                rows = list(csv.DictReader(stream))
            self.assertNotIn("model", rows[0])
            by_id = {row["id"]: row for row in rows}
            for path in (root / "responses").glob("*.json"):
                response = json.loads(path.read_text())
                task = cases[response["checkpoint"]]["task"]
                for record in response["findings"]:
                    # Recovery is a judgment seed; clipping is a measured seed.
                    # Both get only wrong-group findings. Focus spans groups.
                    measured_grade = task != "clipping" and (
                        task != "focus" or response["repeat"] == 1
                    )
                    by_id[record["id"]].update(
                        valid="yes",
                        approved="yes",
                        duplicate="no",
                        matches_seed="yes",
                        deterministic="yes" if measured_grade else "no",
                    )
            with (root / "blind.csv").open("w", newline="") as stream:
                writer = csv.DictWriter(stream, fieldnames=rows[0])
                writer.writeheader()
                writer.writerows(rows)
            with redirect_stdout(StringIO()):
                score(root)
            for variant in json.loads((root / "score.json").read_text())[
                "models"
            ].values():
                self.assertEqual(set(variant["recovered_both"]), set(TASKS))
                judgment = variant["by_evidence"]["judgment"]
                self.assertEqual(judgment["repeatable_recall"], 0)
                measured = variant["by_evidence"]["deterministic"]
                self.assertEqual(
                    measured["recovered_both"], ["contrast", "name", "persistence"]
                )
                self.assertEqual(measured["repeatable_recall"], 3 / 5)
