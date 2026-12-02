# Session 294 · Full Go race command

The mandatory-gates guide now uses the FTS5 build tag and the per-package
timeout from the [nightly race workflow](../.github/workflows/ci-nightly-race.yml).

On `56369c78c6d5` with Go 1.27.4 on Linux ARM64, the old command timed out
after 10 minutes in `internal/api`, `internal/db`, and `internal/services`.
The revised command ran the full suite with race detection. All packages
passed, including API (15m09s), database (13m29s), and services (19m06s).

```sh
GOMAXPROCS=4 go test -race -count=1 ./...
GOMAXPROCS=4 go test -race -timeout=50m -count=1 -tags fts5 ./...
```
