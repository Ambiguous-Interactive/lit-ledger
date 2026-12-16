# Session 356 · Export Docker image build gate and the reviewed gitleaks skip list (O6b)

Focus item **O6b** (#373, #396): the export verification's Docker image
build gate through CI's Docker runtime, and the reviewed gitleaks skip
list. Tracker: #360.

## Baseline

The devcontainer has no Docker daemon (`docker: command not found`), so
the export gate suite's missing Docker gate could only be exercised
through CI. #396 measured the scan gap at 7861cac: 8 skipped files, 0
reviewed. Measured again on main at 5f2c038e: a gitleaks 8.30.1 debug
scan of the extracted HEAD tree reports **21 skipped paths** — 8 by the
default config's global allowlist (`.gitleaks.toml`, two design-system
PNG uploads, `go.mod`, `go.sum`, `package-lock.json`, two `web/public`
SVG icons) and 13 empty `.gitkeep` placeholders — and none reviewed.
Debug at the gate's decode depth of 5 also printed every decoded
segment: ~15 GB of stderr for a 19 MB tree, most of it `segment found`
lines carrying file content, which is why the skip enumeration runs a
second scan with decoding off (2.3 KB of stderr, same skip set: file
skips are decided before decoding).

## Change

- `scripts/build-export-docker-image.sh <export-dir>`: the one source of
  truth for the Docker image build gate command.
- `scripts/export-public-tree.sh --gates`: gate 6/6 builds the image
  from the export directory through the builder; without docker on PATH
  it records an explicit skip naming CI as the authoritative runner.
- CI: new `Export Verification` job exports the tree fresh from HEAD,
  builds the image through ubuntu-latest's Docker runtime, records
  `.public-export.json` in the job summary, and gates `CI Success`.
- `scripts/scan-secrets.mjs`: after the gate scan, tree and directory
  scans run the skip-enumeration scan and fail closed on any skipped
  path missing from `gitleaks-skip-list` (same block format as
  `public-export.manifest`), on unattributable skip lines, and on a
  missing or malformed list. The commit scan is unchanged: it reads
  binary diffs via `--text`, so the unread-file gap is tree-scan-only.
- `gitleaks-skip-list`: the reviewed list — the 21 tracked-tree skips
  with reasons, plus the gate-suite artifacts (`.git/`, `node_modules/`,
  `.cache/`), which exist only inside the export gate suite's working
  directory.

## Tests

- `scripts/scan-secrets.test.mjs`: the parser fixtures are lines
  captured from gitleaks 8.30.1; planted keys in a SQLite-shaped file
  (`SQLite format 3\0` prefix, detected as
  `application/vnd.sqlite3`), in a `%PDF-`-prefixed text file, and under
  `node_modules/` each fail the scan naming the path (#396's gate), a
  reviewed `node_modules/` entry keeps the scan green, and the
  end-to-end `main` test goes red without the list and green once the
  skips are reviewed.
- `scripts/build-export-docker-image.test.sh`: a fake docker proves the
  invocation (export directory as working directory/context, production
  Dockerfile, pinned tag), and that failures and non-export directories
  fail closed.
- `scripts/export-public-tree.test.sh`: the gate suite must delegate the
  Docker gate to the shared builder as its last gate.

## Results

- `make agent-workflow-checks`: pass on the source tree.
- `scripts/export-public-tree.sh /tmp/opencode/export-o6b --gates`:
  gate 6 recorded its skip (no Docker in the devcontainer); file count
  and byte size recorded in the run output.

<!-- CI evidence lands in the PR: Export Verification builds the image
through CI's Docker runtime; Secret Scan runs the reviewed skip list
against the real tree. -->
