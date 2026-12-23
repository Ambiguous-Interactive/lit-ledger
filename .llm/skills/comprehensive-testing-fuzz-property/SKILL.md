---
name: "comprehensive-testing-fuzz-property"
description: "Tiers 6-7 of the testing strategy: Go native fuzz testing (seed corpus, invariant checks, make fuzz-smoke repo-level discovery) and property-based testing with pgregory.net/rapid (invariants, round-trip, idempotency), plus deterministic timing via testing/synctest. Use when adding fuzz targets or property tests for a feature or bug fix."
metadata:
  trigger: "fuzz testing, FuzzParseInput, fuzz-smoke, seed corpus, property-based testing, rapid, rapid.Check, invariants, round-trip property, idempotency, synctest"
  category: "feature"
---

# Skill: Comprehensive Testing — Fuzz & Property

Child of [comprehensive-testing](SKILL.md); tiers 1-5 and the
when-to-use guidance live in the parent.

### Tier 6: Fuzz Testing

Automated input generation for crash discovery:

```go
func FuzzParseInput(f *testing.F) {
    // Seed corpus with known-good and edge-case inputs
    f.Add("valid input")
    f.Add("")
    f.Add(strings.Repeat("a", 10000))

    f.Fuzz(func(t *testing.T, input string) {
        result, err := ParseInput(input)
        if err != nil {
            return // errors are acceptable, panics are not
        }
        // Verify invariants on successful parse
        if result.ID == "" {
            t.Error("successful parse must produce non-empty ID")
        }
    })
}
```

- [ ] Seed corpus includes valid, empty, and large inputs
- [ ] Fuzz target checks invariants, not specific values
- [ ] No panics, no nil dereferences, no infinite loops
- [ ] Run: `go test -fuzz=FuzzParseInput -fuzztime=30s`

**Repo-level fuzz smoke**:

- `make fuzz-smoke` runs every `func Fuzz*` under `internal/` + `cmd/` for
  5s each via `scripts/run-fuzz-smoke.sh`. CI runs the same script weekly
  (Sundays 04:00 UTC, `.github/workflows/fuzz-smoke.yml`) at 10s per target.
- Discovery is grep-based, so adding a new `func FuzzNewThing(f *testing.F)`
  is the only step required to be picked up — no allowlist to update.
- Failures do NOT fail-fast: every target gets its budget so one bad target
  cannot mask the others. Failing seed corpora are uploaded as the
  `fuzz-failures` artifact for triage.

### Tier 7: Property-Based Testing

Test invariants that must hold for all inputs (using `rapid` library — `pgregory.net/rapid`):

```go
func TestSortedOutput(t *testing.T) {
    rapid.Check(t, func(t *rapid.T) {
        input := rapid.SliceOf(rapid.Int()).Draw(t, "input")
        result := SortInts(input)

        // Property: output length equals input length
        if len(result) != len(input) {
            t.Fatalf("length changed: %d -> %d", len(input), len(result))
        }
        // Property: output is sorted
        for i := 1; i < len(result); i++ {
            if result[i] < result[i-1] {
                t.Fatal("not sorted")
            }
        }
    })
}
```

- [ ] Identify invariants: what must ALWAYS be true?
- [ ] Use generators for realistic random inputs
- [ ] Test round-trip properties (encode/decode, serialize/deserialize)
- [ ] Test idempotency (applying twice equals applying once)

**Repo-level rapid pilot**: the first `pgregory.net/rapid` test in
this repo is
`internal/metadata/querynorm/querynorm_test.go::TestNormalizeForCompare_RapidProperties`
(PR-D3). It pins token-shape and idempotence invariants for
`NormalizeForCompare` over arbitrary unicode strings — adding a new
property test is a one-import addition, no new tooling.

**Deterministic timing**: when an invariant involves goroutine timing
or context deadlines, prefer the `testing/synctest` bubble over real
time and polling — see
[synctest-patterns](../synctest-patterns/SKILL.md). The first synctest
conversion (PR-D3) is
`internal/deps/reconciler_test.go::TestReconciler_StopCancelsLoop`.

## Related Skills

- [comprehensive-testing](SKILL.md) — parent skill: tiers 1-5 and
  the testing strategy overview.
- [synctest-patterns](../synctest-patterns/SKILL.md) — deterministic
  timing patterns for timing-sensitive invariants.
- [go-testing-patterns](../go-testing-patterns/SKILL.md) — canonical
  test structure.
