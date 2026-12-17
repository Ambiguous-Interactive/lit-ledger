import json
import unittest
from io import BytesIO, StringIO
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest.mock import patch

from review import (
    CHECKPOINTS,
    DEFAULT_MODEL,
    analyze,
    build_request,
    load_screen,
    run_review,
    select_images,
    ReviewResponseError,
    estimated_cost,
    validate_findings,
)

SCREEN = {
    "checkpoint": "library-desktop",
    "route": "/library",
    "viewport": "desktop",
    "expected": "Search the library",
    "observed": "Search input received focus",
    "status": "passed",
    "overflow": False,
    "snapshot": '- button "Add book"',
    "violations": [
        {"id": "region", "impact": "moderate", "elements": 1, "selector": "#controls"}
    ],
}
FINDING = {
    "checkpoint": "library-desktop",
    "element": "Add book",
    "category": "usability",
    "severity": "medium",
    "impact": "Example impact",
    "check": "Reproduce by keyboard",
}


class ReviewTest(unittest.TestCase):
    def test_request_limits_and_images(self):
        with TemporaryDirectory() as tmp:
            path = Path(tmp) / "weekly-screen.png"
            path.write_bytes(b"\x89PNG\r\n\x1a\n" + b"x" * 20)
            request = build_request(
                [SCREEN], DEFAULT_MODEL, [(SCREEN["checkpoint"], path)]
            )
            self.assertFalse(request["store"])
            self.assertEqual(request["reasoning"]["effort"], "medium")
            self.assertEqual(request["max_output_tokens"], 1500)
            self.assertTrue(request["text"]["format"]["strict"])
            self.assertEqual(request["input"][0]["content"][-1]["type"], "input_image")
            path.write_bytes(b"invalid")
            with self.assertRaises(ValueError):
                build_request([SCREEN], DEFAULT_MODEL, [(SCREEN["checkpoint"], path)])

    def test_validation(self):
        self.assertEqual(validate_findings([], [SCREEN]), [])
        for element in (
            "Add book",
            'button "Add book"',
            '- button "Add book"',
            "#controls",
            SCREEN["observed"],
        ):
            finding = FINDING | {"element": element}
            self.assertEqual(validate_findings([finding], [SCREEN]), [finding])
        for invalid in [
            {"element": "unseen"},
            {"element": "a"},
            {"element": "Add"},
            {"checkpoint": "missing"},
            {"severity": "invented"},
            {"impact": ""},
        ]:
            with self.subTest(invalid=invalid), self.assertRaises(ValueError):
                validate_findings([FINDING | invalid], [SCREEN])
        with self.assertRaises(ValueError):
            validate_findings([FINDING] * 4, [SCREEN])

    def test_capture_bounds(self):
        with TemporaryDirectory() as tmp:
            path = Path(tmp) / "weekly-screen.json"
            path.write_text(json.dumps(SCREEN))
            self.assertEqual(load_screen(path), SCREEN)
            for change in [
                {"snapshot": "x" * 6001},
                {"extra": "disallowed"},
                {"overflow": 0},
                {"route": "https://other.example"},
                {"snapshot": ""},
                {"violations": [SCREEN["violations"][0] | {"selector": "x" * 401}]},
            ]:
                with self.subTest(change=list(change)), self.assertRaises(ValueError):
                    path.write_text(json.dumps(SCREEN | change))
                    load_screen(path)

    def test_failed_action_then_overflow_get_images(self):
        captures = [
            SCREEN | {"checkpoint": "ordinary"},
            SCREEN | {"checkpoint": "overflow", "overflow": True},
            SCREEN | {"checkpoint": "failed", "status": "failed"},
        ]
        self.assertEqual(select_images(captures, week=0), ["failed", "overflow"])

    def test_missing_evidence_preserves_observed_failure_and_skips_api(self):
        with TemporaryDirectory() as tmp, patch("review.analyze") as api:
            root = Path(tmp)
            path = root / "failed"
            path.mkdir()
            (path / "weekly-screen.json").write_text(
                json.dumps(SCREEN | {"status": "failed"})
            )
            summary = StringIO()
            result = run_review(root, summary, "key", DEFAULT_MODEL)
            self.assertFalse(result["complete"])
            self.assertIn("failed", summary.getvalue())
            self.assertIn("book-persistence", summary.getvalue())
            api.assert_not_called()
            self.assertGreater(len(CHECKPOINTS), 4)

    def test_openai_envelope_and_cost(self):
        result = {
            "status": "completed",
            "model": "gpt-6.1-terra",
            "usage": {"input_tokens": 11327, "output_tokens": 1075},
            "output": [
                {
                    "type": "message",
                    "content": [
                        {
                            "type": "output_text",
                            "text": json.dumps({"findings": [FINDING]}),
                        }
                    ],
                }
            ],
        }

        def call(response):
            with patch(
                "review.urlopen", return_value=BytesIO(json.dumps(response).encode())
            ):
                return analyze([SCREEN], DEFAULT_MODEL, "fake")

        for invalid in ([], None, result | {"output": [None]}):
            with self.subTest(response=invalid), self.assertRaises(ValueError):
                call(invalid)
        findings, metadata = call(result)
        self.assertEqual(findings, [FINDING])
        self.assertEqual(metadata["model"], DEFAULT_MODEL)
        self.assertAlmostEqual(metadata["estimated_cost_usd"], 0.016702)
        with self.assertRaises(ReviewResponseError) as context:
            call(result | {"status": "incomplete"})
        self.assertEqual(context.exception.metadata, metadata)
        with self.assertRaises(ValueError):
            call(result | {"output": []})

    def test_cost_accounts_for_cache_retention_and_unknown_model(self):
        usage = {
            "input_tokens": 1000,
            "output_tokens": 100,
            "input_tokens_details": {
                "cached_tokens": 150,
                "cache_write_tokens": 50,
                "cache_write_tokens_details": {
                    "ttl_30m_tokens": 40,
                    "ttl_12h_tokens": 10,
                },
            },
        }
        self.assertAlmostEqual(
            estimated_cost(DEFAULT_MODEL, usage), (800 + 50 + 25 + 7.5 + 500) / 1e6
        )
        self.assertIsNone(estimated_cost("unknown", usage))
