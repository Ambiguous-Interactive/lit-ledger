from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
import unittest


class FrontendDistTests(unittest.TestCase):
    def test_missing_stylesheet_and_missing_embedded_asset(self) -> None:
        with TemporaryDirectory() as fixture:
            dist = Path(fixture) / "dist"
            dist.mkdir()
            index = (
                '<script src="/app.js"></script><link rel="stylesheet" href="/app.css">'
            )
            (dist / "index.html").write_text(index, encoding="utf8")
            (dist / "app.js").write_text("js-bundle", encoding="utf8")

            def verify(*args: Path) -> subprocess.CompletedProcess[str]:
                script = Path(__file__).with_name("verify-frontend-dist.py")
                return subprocess.run(
                    [sys.executable, str(script), str(dist), *args],
                    capture_output=True,
                    text=True,
                )

            missing_file = verify()
            self.assertNotEqual(missing_file.returncode, 0)
            self.assertIn("app.css", missing_file.stderr)
            (dist / "app.css").write_text("css-bundle", encoding="utf8")
            self.assertEqual(verify().returncode, 0)
            binary = Path(fixture) / "server"
            binary.write_text(index + "js-bundle", encoding="utf8")
            missing_bytes = verify(binary)
            self.assertNotEqual(missing_bytes.returncode, 0)
            self.assertIn("app.css", missing_bytes.stderr)
            binary.write_text(index + "js-bundle" + "css-bundle", encoding="utf8")
            self.assertEqual(verify(binary).returncode, 0)


if __name__ == "__main__":
    unittest.main()
