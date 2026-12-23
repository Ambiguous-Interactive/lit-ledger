import unittest
import json
from contextlib import redirect_stdout
from io import StringIO
from pathlib import Path
from tempfile import TemporaryDirectory

from completeness import main, output_lines, validate_model


def write_report(directory: str, **fields: object) -> Path:
    path = Path(directory) / "weekly-review.json"
    path.write_text(json.dumps(fields), encoding="utf-8")
    return path


class ModelValidationTests(unittest.TestCase):
    def test_accepts_a_typical_model_slug(self) -> None:
        self.assertEqual(validate_model("gpt-6.1-terra"), "gpt-6.1-terra")

    def test_accepts_the_maximum_length_model_id(self) -> None:
        self.assertEqual(validate_model("a" * 100), "a" * 100)

    def test_rejects_model_ids_over_the_length_limit(self) -> None:
        with self.assertRaises(ValueError):
            validate_model("a" * 101)

    def test_rejects_model_ids_with_outside_characters(self) -> None:
        for model in ("openai/gpt-6", "gpt 6", "gpt;6", "gpt\n6"):
            with self.subTest(model=model):
                with self.assertRaises(ValueError):
                    validate_model(model)


class EligibilityTests(unittest.TestCase):
    def test_an_eligible_report_emits_model_then_eligible(self) -> None:
        lines = output_lines({"complete": True, "model": "gpt-6.1-terra"}, "true")
        self.assertEqual(lines, ["model=gpt-6.1-terra", "eligible=true"])

    def test_complete_must_be_exactly_true(self) -> None:
        for complete in (False, None, "yes", 1):
            with self.subTest(complete=complete):
                lines = output_lines(
                    {"complete": complete, "model": "gpt-6.1-terra"}, "true"
                )
                self.assertEqual(lines, ["eligible=false"])

    def test_an_empty_or_missing_model_is_not_eligible(self) -> None:
        for model in ("", None):
            with self.subTest(model=model):
                report = {"complete": True}
                if model is not None:
                    report["model"] = model
                self.assertEqual(output_lines(report, "true"), ["eligible=false"])

    def test_unfinished_coverage_is_not_eligible(self) -> None:
        lines = output_lines({"complete": True, "model": "gpt-6.1-terra"}, "false")
        self.assertEqual(lines, ["eligible=false"])

    def test_an_ineligible_report_never_names_a_model(self) -> None:
        lines = output_lines({"complete": False, "model": "gpt-6.1-terra"}, "true")
        self.assertNotIn("model=", "".join(lines))


class CommandLineTests(unittest.TestCase):
    def test_main_prints_outputs_for_an_eligible_report(self) -> None:
        with TemporaryDirectory() as tmp:
            report = write_report(tmp, complete=True, model="gpt-6-luna")
            stdout = StringIO()
            with redirect_stdout(stdout):
                code = main([str(report), "--coverage", "true"])
            self.assertEqual(code, 0)
            self.assertEqual(stdout.getvalue(), "model=gpt-6-luna\neligible=true\n")

    def test_main_prints_only_eligible_for_a_failed_capture(self) -> None:
        with TemporaryDirectory() as tmp:
            report = write_report(tmp, complete=True, model="gpt-6-luna")
            stdout = StringIO()
            with redirect_stdout(stdout):
                code = main([str(report), "--coverage", "false"])
            self.assertEqual(code, 0)
            self.assertEqual(stdout.getvalue(), "eligible=false\n")

    def test_main_fails_without_output_on_an_invalid_model_id(self) -> None:
        with TemporaryDirectory() as tmp:
            report = write_report(tmp, complete=True, model="bad model id")
            stdout = StringIO()
            with redirect_stdout(stdout), self.assertRaises(ValueError):
                main([str(report), "--coverage", "true"])
            self.assertEqual(stdout.getvalue(), "")


if __name__ == "__main__":
    unittest.main()
