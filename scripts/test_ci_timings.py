import io
import json
import unittest
from unittest.mock import patch

from ci_timings import main, measure_run, nearest_rank, pr_number


class TimingTests(unittest.TestCase):
    def test_queue_and_retries_are_part_of_verdict(self) -> None:
        run = {
            "id": 91,
            "created_at": "2026-01-01T00:00:00Z",
            "run_attempt": 2,
            "conclusion": "success",
        }
        jobs = [
            self.job("test", 1, 2, 9, "failure"),
            self.job("CI Success", 1, 10, 11, "failure"),
            self.job("test", 2, 15, 20, "success"),
            self.job("CI Success", 2, 23, 24, "success"),
        ]
        data = measure_run(run, jobs)
        self.assertEqual(data["verdict_seconds"], 24)
        self.assertEqual(data["initial_queue_seconds"], 2)
        self.assertEqual(data["runner_seconds"], 14)
        self.assertEqual(data["first_failure_seconds"], 9)

    def test_success_requires_a_successful_final_gate(self) -> None:
        run = {
            "id": 91,
            "created_at": "2026-01-01T00:00:00Z",
            "run_attempt": 2,
            "conclusion": "success",
        }
        with self.assertRaisesRegex(ValueError, "CI Success"):
            measure_run(run, [self.job("CI Success", 1, 10, 11, "success")])

    def test_skipped_and_cancelled_jobs_dont_turn_into_green_verdicts(self) -> None:
        run = {
            "id": 12,
            "created_at": "2026-01-01T00:00:00Z",
            "run_attempt": 1,
            "conclusion": "cancelled",
        }
        data = measure_run(run, [self.job("unused", 1, 2, 2, "skipped")])
        self.assertIsNone(data["verdict_seconds"])
        self.assertIsNone(data["initial_queue_seconds"])
        self.assertEqual(data["runner_seconds"], 0)

    def test_p95_is_nearest_rank_in_seconds(self) -> None:
        self.assertEqual(nearest_rank(list(range(1, 21)), 0.95), 19)
        self.assertIsNone(nearest_rank([], 0.95))

    def test_sample_uses_one_green_verdict_per_pr_and_keeps_failed_attempts(
        self,
    ) -> None:
        runs = [
            {
                "id": i,
                "conclusion": status,
                "pull_requests": [{"number": number}],
                "head_branch": "branch",
                "html_url": "run",
                "run_attempt": 1,
                "created_at": "2026-01-01T00:00:00Z",
            }
            for i, status, number in [
                (14, "failure", 4),
                (13, "success", 3),
                (12, "success", 3),
                (11, "success", 2),
            ]
        ]

        def responses(path: str, key: str, **filters: str) -> list[dict]:
            if key == "workflow_runs":
                return runs
            run = next(r for r in runs if f"/{r['id']}/" in path)
            return [self.job("CI Success", 1, 1, run["id"], run["conclusion"])]

        with (
            patch("ci_timings.pages", responses),
            patch(
                "sys.argv",
                [
                    "ci_timings",
                    "--repo",
                    "org/repo",
                    "--since",
                    "2026-01-01",
                    "--samples",
                    "2",
                ],
            ),
            patch("sys.stdout", new_callable=io.StringIO) as output,
        ):
            main()
        report = json.loads(output.getvalue())
        self.assertEqual(report["green_sample_run_ids"], [13, 11])
        self.assertEqual(report["outcomes"], {"success": 3, "failure": 1})
        self.assertIsNone(report["meets_5m_target"])
        self.assertEqual(report["p95_first_failure_seconds"], 14)

    def test_ambiguous_sha_associations_fail_closed(self) -> None:
        run = {
            "id": 90,
            "pull_requests": [],
            "head_sha": "sha",
            "head_branch": "topic",
            "head_repository": {"id": 7},
        }
        association = {
            "head": {"ref": "topic", "repo": {"id": 7}},
            "base": {"ref": "main"},
            "number": 3,
        }
        with patch("ci_timings.api", return_value=[association, association]):
            with self.assertRaisesRegex(ValueError, "unique PR"):
                pr_number("repos/org/repo", run)

    @staticmethod
    def job(name: str, attempt: int, start: int, end: int, conclusion: str) -> dict:
        return {
            "name": name,
            "run_attempt": attempt,
            "started_at": f"2026-01-01T00:00:{start:02d}Z",
            "completed_at": f"2026-01-01T00:00:{end:02d}Z",
            "conclusion": conclusion,
            "steps": [],
        }
