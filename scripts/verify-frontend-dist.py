"""Check built UI references and, optionally, their embedding in a server binary."""

import argparse
from html.parser import HTMLParser
import mmap
from pathlib import Path
from urllib.parse import unquote, urlsplit


class IndexAssets(HTMLParser):
    def __init__(self) -> None:
        super().__init__()
        self.references: list[tuple[str, str]] = []

    def handle_starttag(self, tag: str, attrs: list[tuple[str, str | None]]) -> None:
        attributes = dict(attrs)
        if tag == "script":
            target = attributes.get("src")
        elif tag == "link" and set((attributes.get("rel") or "").lower().split()) & {
            "stylesheet",
            "icon",
            "modulepreload",
            "preload",
            "manifest",
        }:
            target = attributes.get("href")
        else:
            return
        if target:
            url = urlsplit(target)
            if not url.scheme and not url.netloc and url.path:
                self.references.append((tag, unquote(url.path).lstrip("/")))


def verify(dist: Path, binary: Path | None) -> None:
    index = IndexAssets()
    index.feed((dist / "index.html").read_text(encoding="utf8"))
    index.close()
    if not any(tag == "script" for tag, _ in index.references):
        raise ValueError("index.html has no local script bundle")
    for _, relative in index.references:
        asset = (dist / relative).resolve()
        if (
            not asset.is_relative_to(dist.resolve())
            or not asset.is_file()
            or not asset.stat().st_size
        ):
            raise ValueError(
                f"Missing or empty frontend asset referenced by index.html: {relative}"
            )
    if binary is not None:
        with (
            binary.open("rb") as server,
            mmap.mmap(server.fileno(), 0, access=mmap.ACCESS_READ) as embedded,
        ):
            for asset in dist.rglob("*"):
                if asset.is_file() and embedded.find(asset.read_bytes()) == -1:
                    raise ValueError(f"Frontend asset missing from {binary}: {asset}")


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("dist", type=Path)
    parser.add_argument("binary", type=Path, nargs="?")
    args = parser.parse_args()
    try:
        verify(args.dist, args.binary)
    except (ValueError, OSError) as error:
        parser.exit(1, f"{error}\n")


if __name__ == "__main__":
    main()
