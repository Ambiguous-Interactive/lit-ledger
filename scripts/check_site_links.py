#!/usr/bin/env python3
"""Link checker for the Lit Ledger docs site.

Crawls a deployed (or locally built) site from its entry page, verifies that
every same-origin link resolves, requires a set of pages to exist, and
verifies a list of external URLs. Built for GitHub Pages project sites,
where the site root is a subpath (for example
``https://<org>.github.io/<repo>/``), so pages must link relatively: an
absolute-path link would break the deployed site even though it works on a
root-mounted local preview server, and is reported as a failure.

Usage:

    python3 -B scripts/check_site_links.py \
        --base-url http://127.0.0.1:8123            # local built artifact
    python3 -B scripts/check_site_links.py \
        --base-url https://<org>.github.io/lit-ledger  # deployed site

Exit code 0 means green; exit code 1 means at least one check failed and a
``FAIL:`` line names each problem.
"""

from __future__ import annotations

import argparse
import posixpath
import sys
import urllib.error
import urllib.parse
import urllib.request
from html.parser import HTMLParser

DEFAULT_ENTRY = "/index.html"

# Pages the C6 gate names plus the pages every other page links to. The
# checker refuses to pass unless each of these paths resolves under the site
# root.
DEFAULT_REQUIRED_PATHS = (
    "index.html",
    "self-hosting.html",
    "api.html",
    "opds.html",
    "kosync.html",
    "apps.html",
    "privacy.html",
    "support.html",
    "api/openapi.yaml",
)

DEFAULT_REQUIRED_URLS = (
    "https://github.com/Ambiguous-Interactive/lit-ledger",
    "https://github.com/Ambiguous-Interactive/lit-ledger/blob/main/LICENSE",
    "https://github.com/Ambiguous-Interactive/lit-ledger/blob/main/SECURITY.md",
    "https://github.com/Ambiguous-Interactive/lit-ledger/blob/main/CONTRIBUTING.md",
    "https://github.com/Ambiguous-Interactive/lit-ledger/releases",
)

# Schemes that are not fetchable links: fragments and custom schemes stay in
# the pages (invite deep links) but are not HTTP checks.
SKIP_SCHEMES = ("mailto:", "tel:", "litledger:", "javascript:", "data:")

USER_AGENT = "lit-ledger-site-link-checker/1.0"

MAX_SAME_ORIGIN_PAGES = 100


class LinkCollector(HTMLParser):
    """Collects fetchable URLs referenced by one HTML document."""

    def __init__(self) -> None:
        super().__init__(convert_charrefs=True)
        self.links: list[str] = []

    def handle_starttag(self, tag: str, attrs: list[tuple[str, str | None]]) -> None:
        attributes = dict(attrs)
        if tag == "a":
            href = attributes.get("href")
            if href:
                self.links.append(href)
        elif tag == "link":
            # Stylesheets and icons are assets the page depends on.
            if (attributes.get("rel") or "").lower() in {"stylesheet", "icon"}:
                href = attributes.get("href")
                if href:
                    self.links.append(href)
        elif tag in {"script", "img", "source"}:
            src = attributes.get("src")
            if src:
                self.links.append(src)


class SiteChecker:
    """Crawls one site and accumulates failure lines."""

    def __init__(
        self,
        base_url: str,
        entry: str = DEFAULT_ENTRY,
        timeout: float = 15.0,
        required_paths: tuple[str, ...] = DEFAULT_REQUIRED_PATHS,
        required_urls: tuple[str, ...] = DEFAULT_REQUIRED_URLS,
    ) -> None:
        self.base_url = base_url.rstrip("/") + "/"
        self.entry = entry
        self.timeout = timeout
        self.required_paths = required_paths
        self.required_urls = required_urls
        self.failures: list[str] = []
        self.visited: set[str] = set()
        self.queue: list[str] = []
        self.checked_urls = 0
        base = urllib.parse.urlsplit(self.base_url)
        self.base_origin = (base.scheme, base.netloc)

    # -- URL helpers ------------------------------------------------------

    def normalize(self, url: str) -> str:
        """Canonical key for a URL: dot segments resolved, index.html folded
        onto its directory form, fragment dropped."""
        parts = urllib.parse.urlsplit(url)
        path = posixpath.normpath(urllib.parse.unquote(parts.path) or "/")
        if path.endswith("/index.html"):
            path = path[: -len("index.html")]
        if not path.startswith("/"):
            path = "/" + path
        return urllib.parse.urlunsplit((parts.scheme, parts.netloc, path, "", ""))

    def is_same_origin(self, url: str) -> bool:
        parts = urllib.parse.urlsplit(url)
        return (parts.scheme, parts.netloc) == self.base_origin

    def root_url(self, path: str) -> str:
        return urllib.parse.urljoin(self.base_url, path)

    # -- fetching ---------------------------------------------------------

    def fetch(self, url: str) -> tuple[int, str, str]:
        """Returns (status, final_url, body_prefix). Status 0 marks a
        transport error already recorded as a failure."""
        request = urllib.request.Request(
            url, headers={"User-Agent": USER_AGENT}, method="GET"
        )
        try:
            with urllib.request.urlopen(request, timeout=self.timeout) as response:
                status = response.status
                final_url = response.geturl()
                body = response.read(262144).decode("utf-8", errors="replace")
        except urllib.error.HTTPError as error:
            final_url = url
            body = ""
            if error.code == 429 and not self.is_same_origin(url):
                # Rate limited by an external host: the host answered
                # deliberately, so this is not evidence of a broken link.
                # A 429 from the site being checked is a real failure: the
                # page did not load, so it stays an error below.
                status = 200
                self.failures.append(
                    f"NOTE: external {url} answered 429 (rate limited); treated as present"
                )
            else:
                status = error.code
        except (urllib.error.URLError, OSError, ValueError) as error:
            self.failures.append(f"FAIL: could not fetch {url}: {error}")
            return 0, url, ""
        return status, final_url, body

    # -- crawling ---------------------------------------------------------

    def check_required(self) -> None:
        for path in self.required_paths:
            url = self.root_url(path)
            self.checked_urls += 1
            status, _, _ = self.fetch(url)
            if status != 200:
                self.failures.append(
                    f"FAIL: required path {path} resolved to HTTP {status} ({url})"
                )

    def check_required_urls(self) -> None:
        for url in self.required_urls:
            self.checked_urls += 1
            status, _, _ = self.fetch(url)
            if status < 200 or status >= 400:
                self.failures.append(f"FAIL: required URL {url} answered HTTP {status}")

    def crawl(self) -> None:
        self.queue.append(self.root_url(self.entry.lstrip("/")))
        html_pages = 0
        while self.queue:
            url = self.queue.pop(0)
            key = self.normalize(url)
            if key in self.visited:
                continue
            self.visited.add(key)
            self.checked_urls += 1
            status, final_url, body = self.fetch(url)
            if status != 200:
                self.failures.append(f"FAIL: link target {url} answered HTTP {status}")
                continue
            final_key = self.normalize(final_url)
            if not self.is_same_origin(final_url):
                self.failures.append(
                    f"FAIL: same-origin link {url} redirected off-site to {final_url}"
                )
                continue
            if not body.lstrip().lower().startswith(("<!doctype", "<html")):
                # Not an HTML document (css, yaml, binary): no links to walk.
                continue
            html_pages += 1
            if html_pages > MAX_SAME_ORIGIN_PAGES:
                self.failures.append(
                    f"FAIL: crawled more than {MAX_SAME_ORIGIN_PAGES} pages; aborting"
                )
                return
            collector = LinkCollector()
            collector.feed(body)
            page_path = urllib.parse.urlsplit(final_key).path
            for href in collector.links:
                stripped = href.strip()
                if not stripped or stripped.startswith("#"):
                    continue
                lowered = stripped.lower()
                if any(lowered.startswith(scheme) for scheme in SKIP_SCHEMES):
                    continue
                if stripped.startswith("/"):
                    self.failures.append(
                        "FAIL: "
                        f"{page_path} links with an absolute path ({stripped}); "
                        "project Pages serve under a subpath, use a relative link"
                    )
                    continue
                resolved = urllib.parse.urljoin(final_url, stripped)
                if self.is_same_origin(resolved):
                    self.queue.append(resolved)
                else:
                    self.checked_urls += 1
                    ext_status, _, _ = self.fetch(resolved)
                    if ext_status < 200 or ext_status >= 400:
                        self.failures.append(
                            f"FAIL: external link {resolved} (on {page_path}) "
                            f"answered HTTP {ext_status}"
                        )

    def run(self) -> list[str]:
        self.check_required()
        self.check_required_urls()
        self.crawl()
        return self.failures


def split_findings(failures: list[str]) -> tuple[list[str], list[str]]:
    """Splits checker output into (hard failures, notes).

    Notes (for example an external host answering 429) are recorded but
    never fail the run; only ``FAIL:`` lines do.
    """
    hard = [line for line in failures if line.startswith("FAIL:")]
    notes = [line for line in failures if not line.startswith("FAIL:")]
    return hard, notes


def main(
    argv: list[str] | None = None,
    *,
    required_paths: tuple[str, ...] | None = None,
    required_urls: tuple[str, ...] | None = None,
) -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument(
        "--base-url",
        required=True,
        help="site root, including any GitHub Pages subpath, e.g. "
        "https://<org>.github.io/lit-ledger",
    )
    parser.add_argument(
        "--entry",
        default=DEFAULT_ENTRY,
        help=f"crawl entry path under the site root (default {DEFAULT_ENTRY})",
    )
    parser.add_argument(
        "--require",
        action="append",
        default=None,
        help="extra path (under the site root) that must resolve; repeatable",
    )
    parser.add_argument(
        "--require-url",
        action="append",
        default=None,
        help="extra absolute URL that must resolve; repeatable",
    )
    parser.add_argument("--timeout", type=float, default=15.0)
    args = parser.parse_args(argv)

    required = (
        DEFAULT_REQUIRED_PATHS if required_paths is None else required_paths
    ) + tuple(args.require or ())
    required_urls = (
        DEFAULT_REQUIRED_URLS if required_urls is None else required_urls
    ) + tuple(args.require_url or ())
    checker = SiteChecker(
        base_url=args.base_url,
        entry=args.entry,
        timeout=args.timeout,
        required_paths=required,
        required_urls=required_urls,
    )
    failures = checker.run()
    hard, notes = split_findings(failures)
    print(
        f"checked {checker.checked_urls} urls, crawled {len(checker.visited)} pages"
    )
    for line in failures:
        print(line)
    print(f"site link check: {len(hard)} failure(s), {len(notes)} note(s)")
    return 1 if hard else 0


if __name__ == "__main__":
    sys.exit(main())
