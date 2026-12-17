import io
import json
import unittest
from unittest.mock import patch

from ci_timings import cache_evidence, main, measure_run, nearest_rank, pages, pr_number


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

    def test_newer_retries_do_not_change_the_captured_run(self) -> None:
        run = {
            "id": 91,
            "created_at": "2026-01-01T00:00:00Z",
            "run_attempt": 2,
            "conclusion": "success",
        }
        for previous_outcome, first_failure in (("cancelled", None), ("failure", 9)):
            with self.subTest(previous_outcome=previous_outcome):
                jobs = [
                    self.job("test", 1, 2, 9, previous_outcome),
                    self.job("CI Success", 2, 15, 16, "success"),
                    self.job("test", 3, 25, 35, "failure"),
                ]
                data = measure_run(run, jobs)
                self.assertEqual(data["runner_seconds"], 8)
                self.assertEqual(data["first_failure_seconds"], first_failure)
                self.assertEqual(data["attempts"], 2)
                self.assertEqual([job["attempt"] for job in data["jobs"]], [1, 2])

    def test_selective_retry_counts_reused_jobs_once(self) -> None:
        run = {
            "id": 91,
            "created_at": "2026-01-01T00:00:00Z",
            "run_attempt": 2,
            "conclusion": "success",
        }
        jobs = [
            self.job("test", 2, 2, 9, "success") | {"id": 100},
            self.job("test", 1, 2, 9, "success") | {"id": 101},
            self.job("test", 1, 2, 9, "success") | {"id": 102},
            self.job("test", 2, 15, 20, "success") | {"id": 103},
            self.job("CI Success", 2, 23, 24, "success") | {"id": 104},
        ]
        data = measure_run(run, jobs)
        self.assertEqual(data["verdict_seconds"], 24)
        self.assertEqual(data["runner_seconds"], 20)
        self.assertEqual(
            [(job["name"], job["attempt"], job["seconds"]) for job in data["jobs"]],
            [("test", 1, 7), ("test", 1, 7), ("test", 2, 5), ("CI Success", 2, 1)],
        )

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

    def test_truncated_pages_fail_closed(self) -> None:
        with patch(
            "ci_timings.api", return_value={"total_count": 2, "jobs": [{"id": 1}]}
        ):
            with self.assertRaisesRegex(ValueError, "Incomplete GitHub results"):
                list(pages("run-jobs", "jobs"))

    def test_pages_reject_results_that_shift_during_a_scan(self) -> None:
        for key in ("workflow_runs", "jobs"):
            with (
                self.subTest(key=key),
                patch(
                    "ci_timings.api",
                    side_effect=[
                        {
                            "total_count": 101,
                            key: [{"id": n} for n in range(101, 1, -1)],
                        },
                        {"total_count": 102, key: [{"id": 2}, {"id": 1}]},
                    ],
                ),
            ):
                with self.assertRaisesRegex(
                    ValueError, "retry or shorten the time window"
                ):
                    list(pages("listing", key))

    def test_workflow_pages_reject_overlapping_ids_when_the_total_is_stable(
        self,
    ) -> None:
        with patch(
            "ci_timings.api",
            side_effect=[
                {
                    "total_count": 101,
                    "workflow_runs": [{"id": n} for n in range(101, 1, -1)],
                },
                {"total_count": 101, "workflow_runs": [{"id": 2}]},
            ],
        ):
            with self.assertRaisesRegex(ValueError, "retry or shorten the time window"):
                list(pages("workflow-runs", "workflow_runs"))

    def test_workflow_search_limit_requires_a_shorter_window(self) -> None:
        for total in (999, 1000, 1001):
            with (
                self.subTest(total=total),
                patch(
                    "ci_timings.api",
                    side_effect=[
                        {
                            "total_count": total,
                            "workflow_runs": [
                                {"id": n} for n in range(start, start + 100)
                            ],
                        }
                        for start in range(1, 1001, 100)
                    ],
                ) as fetch,
            ):
                if total == 1000:
                    completed = list(pages("workflow-runs", "workflow_runs"))
                    self.assertEqual(len(completed), total)
                    self.assertEqual(fetch.call_count, 10)
                else:
                    with self.assertRaisesRegex(ValueError, "shorten the time window"):
                        list(pages("workflow-runs", "workflow_runs"))

    def test_invalid_full_window_fails_before_requesting_jobs(self) -> None:
        def shifting_runs():
            yield {
                "id": 1,
                "created_at": "2026-01-01T00:00:00Z",
                "html_url": "run",
                "head_branch": "branch",
                "conclusion": "cancelled",
                "run_attempt": 1,
            }
            raise ValueError("retry or shorten the time window")

        argv = [
            "ci_timings",
            "--repo",
            "org/repo",
            "--since",
            "2026-01-01",
            "--full-window",
        ]
        with (
            patch("sys.argv", argv),
            patch("ci_timings.pages", side_effect=[shifting_runs(), []]) as fetch,
        ):
            with self.assertRaisesRegex(ValueError, "retry or shorten the time window"):
                main()
        self.assertEqual(fetch.call_count, 1)

    def test_cache_evidence_counts_setup_go_and_cache_action_misses(self) -> None:
        with patch("ci_timings.subprocess.run") as run:
            run.return_value.returncode = 0
            run.return_value.stdout = (
                "Go\tSetup\t2026-01-01T00:00:01Z Cache is not found\n"
                "Lint\tRestore\t2026-01-01T00:00:02Z Cache not found for input keys: lint\n"
                "Web\tRestore\t2026-01-01T00:00:03Z Cache restored from key: web\n"
            )
            self.assertEqual(
                cache_evidence("org/repo", 91, 1),
                {"available": True, "restore_messages": 1, "miss_messages": 2},
            )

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
                (10, "failure", 1),
                (9, "cancelled", 1),
                (8, "success", 1),
            ]
        ]
        nightly_start = []

        def responses(path: str, key: str, **filters: str) -> list[dict]:
            if "ci-nightly-race.yml" in path:
                nightly_start.append(filters["created"])
                return []
            if key == "workflow_runs":
                return runs
            run = next(r for r in runs if f"/{r['id']}/" in path)
            return [
                self.job("CI Success", 1, run["id"] - 1, run["id"], run["conclusion"])
            ]

        args = [
            "ci_timings",
            "--repo",
            "org/repo",
            "--since",
            "2026-01-01",
            "--until",
            "2026-01-31",
            "--samples",
            "2",
            "--nightly-workflow",
            "ci-nightly-race.yml",
        ]
        for full_window, outcomes in [
            (False, {"success": 3, "failure": 1}),
            (True, {"success": 4, "failure": 2, "cancelled": 1}),
        ]:
            with self.subTest(full_window=full_window):
                with (
                    patch("ci_timings.pages", responses),
                    patch(
                        "sys.argv", args + (["--full-window"] if full_window else [])
                    ),
                    patch("sys.stdout", new_callable=io.StringIO) as output,
                ):
                    main()
                report = json.loads(output.getvalue())
                self.assertEqual(report["green_sample_run_ids"], [13, 11])
                self.assertEqual(report["outcomes"], outcomes)
                self.assertEqual(report["completed_run_count"], 7 if full_window else 4)
                self.assertEqual(
                    report["runner_minutes_all_attempts"],
                    (7 if full_window else 4) / 60,
                )
                self.assertEqual(report["p50_green_pr_seconds"], 12)
                self.assertIsNone(report["meets_5m_target"])
                self.assertEqual(report["p95_first_failure_seconds"], 14)
        self.assertEqual(
            nightly_start,
            ["2026-01-01T00:00:00Z..2026-01-31", "2026-01-01..2026-01-31"],
        )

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
