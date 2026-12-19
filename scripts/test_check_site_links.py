#!/usr/bin/env python3
"""Tests for scripts/check_site_links.py.

Each test builds a tiny fixture site on a local HTTP server and asserts what
the checker reports against it, so the checker's contract is exercised
without any external network access: the helper below defaults to an empty
required-URL list so the checker never fetches the production defaults.
"""

from __future__ import annotations

import http.server
import tempfile
import threading
import unittest
from pathlib import Path

import check_site_links
from check_site_links import SiteChecker, split_findings


class _FixtureHandler(http.server.BaseHTTPRequestHandler):
    """Serves files from a directory and can fake selected status codes."""

    server_dir = ""
    status_overrides: dict[str, int] = {}

    def do_GET(self) -> None:  # noqa: N802 - http.server API
        path = self.path.split("?", 1)[0].split("#", 1)[0]
        override = self.status_overrides.get(path)
        if override is not None:
            self.send_response(override)
            self.send_header("Content-Type", "text/plain")
            body = b"override"
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
            return
        relative = path.lstrip("/")
        if relative.endswith("/"):
            relative += "index.html"
        full = Path(self.server_dir) / relative
        if not full.is_file():
            self.send_response(404)
            self.send_header("Content-Type", "text/plain")
            body = b"not found"
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
            return
        body = full.read_bytes()
        self.send_response(200)
        if full.suffix == ".yaml":
            self.send_header("Content-Type", "text/yaml")
        elif full.suffix == ".css":
            self.send_header("Content-Type", "text/css")
        else:
            self.send_header("Content-Type", "text/html")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, format: str, *args: object) -> None:  # silence
        del format, args


def _start_fixture_server(site_dir: str) -> http.server.ThreadingHTTPServer:
    handler = type(
        "Handler",
        (_FixtureHandler,),
        {"server_dir": site_dir, "status_overrides": {}},
    )
    server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), handler)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    # Cleanups run last-added-first: shutdown must run before join.
    server._lit_thread = thread  # type: ignore[attr-defined]
    return server


def _stop_fixture_server(server: http.server.ThreadingHTTPServer) -> None:
    server.shutdown()
    server._lit_thread.join()  # type: ignore[attr-defined]
    server.server_close()


class SiteCheckerTestCase(unittest.TestCase):
    """Base class wiring a throwaway static server."""

    def setUp(self) -> None:
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.site_dir = Path(self.tmp.name) / "site"
        self.site_dir.mkdir(parents=True)
        self._site_server = _start_fixture_server(str(self.site_dir))
        self.addCleanup(_stop_fixture_server, self._site_server)
        self.base_url = f"http://127.0.0.1:{self._site_server.server_port}"

    def external_server(self, status_overrides: dict[str, int]) -> str:
        """Starts a second fixture server on a different port, so tests can
        exercise how the checker treats a genuinely external origin."""
        external_dir = Path(self.tmp.name) / "external"
        external_dir.mkdir(exist_ok=True)
        server = _start_fixture_server(str(external_dir))
        self.addCleanup(_stop_fixture_server, server)
        server.RequestHandlerClass.status_overrides = status_overrides
        return f"http://127.0.0.1:{server.server_port}"

    def write(self, name: str, content: str) -> None:
        full = self.site_dir / name
        full.parent.mkdir(parents=True, exist_ok=True)
        full.write_text(content, encoding="utf-8")

    def check(self, **kwargs: object) -> list[str]:
        # Hermetic by default: fixture checks never fetch the production
        # default URLs; a test that wants them passes required_urls itself.
        kwargs.setdefault("required_urls", ())
        checker = SiteChecker(base_url=self.base_url, timeout=5.0, **kwargs)
        return checker.run()

    def minimal_site(self) -> None:
        self.write(
            "index.html",
            '<!doctype html><html><head><link rel="stylesheet" href="assets/style.css">'
            "</head><body><a href=\"privacy.html\">Privacy</a></body></html>",
        )
        self.write("assets/style.css", "body { color: #222 }")
        self.write("privacy.html", "<!doctype html><html><body>privacy</body></html>")


class TestSiteChecker(SiteCheckerTestCase):
    def test_green_site_passes(self) -> None:
        self.minimal_site()
        failures = self.check(entry="/index.html", required_paths=("privacy.html",))
        self.assertEqual([], failures)

    def test_dead_same_origin_link_fails(self) -> None:
        self.minimal_site()
        self.write(
            "index.html",
            '<!doctype html><html><body><a href="missing.html">dead</a></body></html>',
        )
        failures = self.check(entry="/index.html", required_paths=("privacy.html",))
        self.assertTrue(
            any("missing.html" in line and line.startswith("FAIL:") for line in failures),
            failures,
        )

    def test_absolute_path_link_fails(self) -> None:
        self.minimal_site()
        self.write(
            "index.html",
            '<!doctype html><html><body><a href="/privacy.html">abs</a></body></html>',
        )
        failures = self.check(entry="/index.html", required_paths=("privacy.html",))
        self.assertTrue(
            any("absolute path" in line for line in failures),
            failures,
        )

    def test_missing_required_path_fails(self) -> None:
        self.minimal_site()
        failures = self.check(
            entry="/index.html", required_paths=("privacy.html", "support.html")
        )
        self.assertTrue(
            any("support.html" in line and "required path" in line for line in failures),
            failures,
        )

    def test_missing_stylesheet_fails(self) -> None:
        self.minimal_site()
        self.write(
            "index.html",
            '<!doctype html><html><head><link rel="stylesheet" href="assets/gone.css">'
            "</head><body>hi</body></html>",
        )
        failures = self.check(entry="/index.html", required_paths=("privacy.html",))
        self.assertTrue(
            any("gone.css" in line for line in failures),
            failures,
        )

    def test_same_origin_429_is_a_failure(self) -> None:
        self.minimal_site()
        self._site_server.RequestHandlerClass.status_overrides["/privacy.html"] = 429
        failures = self.check(entry="/index.html", required_paths=("privacy.html",))
        self.assertTrue(
            any("privacy.html" in line and line.startswith("FAIL:") for line in failures),
            failures,
        )

    def test_required_external_url_404_fails(self) -> None:
        self.minimal_site()
        dead = f"{self.base_url}/no-such-page.html"
        failures = self.check(
            entry="/index.html",
            required_paths=("privacy.html",),
            required_urls=(dead,),
        )
        self.assertTrue(
            any(dead in line and "required URL" in line for line in failures),
            failures,
        )

    def test_rate_limited_external_url_is_tolerated(self) -> None:
        self.minimal_site()
        external = self.external_server({"/throttled": 429})
        failures = self.check(
            entry="/index.html",
            required_paths=("privacy.html",),
            required_urls=(f"{external}/throttled",),
        )
        self.assertFalse(
            any(line.startswith("FAIL:") for line in failures), failures
        )
        self.assertTrue(any("429" in line for line in failures), failures)

    def test_broken_external_anchor_fails(self) -> None:
        self.minimal_site()
        self.write(
            "index.html",
            '<!doctype html><html><body><a href="https://127.0.0.1:1/">dead ext</a>'
            "</body></html>",
        )
        failures = self.check(entry="/index.html", required_paths=("privacy.html",))
        self.assertTrue(
            any(line.startswith("FAIL:") for line in failures), failures
        )

    def test_deep_link_schemes_are_skipped(self) -> None:
        self.minimal_site()
        self.write(
            "index.html",
            '<!doctype html><html><body>'
            '<a href="litledger://invite/abc">invite</a>'
            '<a href="mailto:support@example.com">mail</a>'
            '<a href="#section">anchor</a></body></html>',
        )
        failures = self.check(entry="/index.html", required_paths=("privacy.html",))
        self.assertEqual([], failures)

    def test_index_html_and_directory_urls_dedupe(self) -> None:
        self.minimal_site()
        self.write(
            "index.html",
            '<!doctype html><html><body><a href="./privacy.html">a</a>'
            '<a href="privacy.html">b</a></body></html>',
        )
        failures = self.check(entry="/index.html", required_paths=("privacy.html",))
        self.assertEqual([], failures)


class TestSplitFindings(unittest.TestCase):
    def test_notes_never_fail_the_run(self) -> None:
        hard, notes = split_findings(
            [
                "NOTE: external https://example.com/x answered 429 (rate limited); treated as present",
            ]
        )
        self.assertEqual([], hard)
        self.assertEqual(1, len(notes))

    def test_fail_lines_stay_hard(self) -> None:
        hard, notes = split_findings(
            ["FAIL: required path privacy.html resolved to HTTP 404", "NOTE: tolerated"]
        )
        self.assertEqual(1, len(hard))
        self.assertEqual(1, len(notes))


class TestMainExitCode(SiteCheckerTestCase):
    def test_note_only_findings_exit_zero(self) -> None:
        self.minimal_site()
        external = self.external_server({"/throttled": 429})
        code = check_site_links.main(
            [
                "--base-url",
                self.base_url,
                "--entry",
                "/index.html",
                "--require-url",
                f"{external}/throttled",
            ],
            required_paths=("privacy.html",),
            required_urls=(),
        )
        self.assertEqual(0, code)

    def test_failure_exits_one(self) -> None:
        self.minimal_site()
        code = check_site_links.main(
            ["--base-url", self.base_url, "--entry", "/index.html"],
            required_paths=("privacy.html", "missing.html"),
            required_urls=(),
        )
        self.assertEqual(1, code)


if __name__ == "__main__":
    unittest.main()
