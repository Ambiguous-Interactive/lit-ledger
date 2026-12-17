import unittest
from copy import deepcopy

from browser_coverage import verify


def make_report():
    return {
        "stats": {"expected": 1, "unexpected": 1, "skipped": 0, "flaky": 0},
        "errors": [],
        "suites": [
            {
                "specs": [],
                "suites": [
                    {
                        "specs": [
                            {
                                "file": name,
                                "tests": [
                                    {"status": status, "results": [{"status": result}]}
                                ],
                            }
                        ]
                    }
                ],
            }
            for name, status, result in [
                ("library.spec.ts", "expected", "passed"),
                ("sqlite.spec.ts", "unexpected", "failed"),
            ]
        ],
    }


class CoverageTest(unittest.TestCase):
    files = ["library.spec.ts", "sqlite.spec.ts"]

    def test_assertion_failure_is_completed_coverage(self):
        verify(make_report(), self.files)

    def test_testdir_and_workspace_relative_paths(self):
        report = make_report()
        for group, prefix in zip(report["suites"], ["e2e/", "web/e2e/"]):
            spec = group["suites"][0]["specs"][0]
            spec["file"] = prefix + spec["file"]
        verify(report, self.files)

    def test_missing_group_even_if_totals_match(self):
        report = make_report()
        report["suites"][1] = deepcopy(report["suites"][0])
        with self.assertRaisesRegex(ValueError, "sqlite"):
            verify(report, self.files)

    def test_missing_or_interrupted_results_and_runner_errors(self):
        for results in [[], [{"status": "interrupted"}], [{"status": "skipped"}]]:
            with self.subTest(results=results), self.assertRaises(ValueError):
                report = make_report()
                report["suites"][0]["suites"][0]["specs"][0]["tests"][0]["results"] = (
                    results
                )
                verify(report, self.files)
        report = make_report()
        report["errors"] = [{"message": "runner error"}]
        with self.assertRaises(ValueError):
            verify(report, self.files)
