import unittest
from unittest.mock import patch
from publish import approval, proposals, verify_shadow_runs


class PublishTest(unittest.TestCase):
    finding = dict(
        checkpoint="library-mobile",
        category="visual",
        element="#search",
        impact="Search is clipped",
        check="Visit at 390px",
    )
    config = dict(
        model="gpt-6.1-terra",
        precision=0.75,
        approval_rate=0.6,
        false_high=1,
        shadow_runs=[12, 23],
    )

    def test_thresholds(self):
        approval(self.config, self.config["model"])
        for change in [
            dict(precision=0.69),
            dict(approval_rate=0.59),
            dict(false_high=2),
            dict(shadow_runs=[12, 12]),
            dict(model="unknown"),
        ]:
            with self.subTest(change=change), self.assertRaises(ValueError):
                approval(self.config | change, self.config["model"])

    def test_closed_duplicates_and_cap(self):
        screen = {
            "checkpoint": "library-mobile",
            "route": "/library",
            "viewport": "mobile",
            "expected": "Reach Search",
            "observed": "Right edge clipped",
            "status": "failed",
        }
        report = {
            "complete": True,
            "findings": [self.finding] * 2,
            "checkpoints": [screen],
        }
        (candidate,) = proposals(report, [], "8")
        for field in ("route", "viewport", "expected", "observed"):
            self.assertIn(screen[field], candidate[1])
        existing = [
            {
                "user": {"login": "github-actions[bot]"},
                "body": candidate[1],
                "state": "closed",
            }
        ]
        self.assertEqual(proposals(report, existing, "9"), [])
        report["findings"] = [self.finding | {"element": str(i)} for i in range(5)]
        self.assertEqual(len(proposals(report, existing, "8")), 2)
        self.assertEqual(proposals(report | {"complete": False}, [], "8"), [])

    def test_completed_report_counts_even_when_journey_failed(self):
        model = self.config["model"]
        step = {"name": f"Shadow report complete ({model})", "conclusion": "success"}
        jobs = [
            {"jobs": [{"name": "review", "conclusion": "success", "steps": [step]}]}
        ]
        meta = {
            "path": ".github/workflows/weekly-improvement.yml",
            "head_branch": "main",
            "conclusion": "failure",
        }
        responses = [
            meta | {"created_at": "2026-11-02T01:00:00Z"},
            jobs,
            meta | {"created_at": "2026-11-09T01:00:00Z"},
            jobs,
        ]
        with patch("publish.api", side_effect=responses):
            verify_shadow_runs("repos/example", [12, 23], model, "main")
        for field, value in (("name", "capture"), ("conclusion", "failure")):
            with (
                self.subTest(field=field),
                patch(
                    "publish.api",
                    side_effect=[
                        responses[0],
                        [{"jobs": [jobs[0]["jobs"][0] | {field: value}]}],
                    ],
                ),
                self.assertRaises(ValueError),
            ):
                verify_shadow_runs("repos/example", [12, 23], model, "main")
