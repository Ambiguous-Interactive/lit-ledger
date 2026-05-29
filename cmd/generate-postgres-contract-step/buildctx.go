package main

import (
	"go/ast"
	"go/build/constraint"
)

// ciBuildTags is the FIXED set of build tags the CI `postgres-migrations`
// job compiles internal/db with: `go test -tags fts5 ./internal/db` on
// ubuntu-latest. Discovery evaluates each file's //go:build expression
// against THIS fixed set — never the local developer's tags — so the
// generated regex is identical on macOS, Windows, and Linux developers.
// Diverging here would silently reintroduce the cross-OS drift this whole
// effort kills.
//
//   - fts5: passed explicitly via `-tags fts5`.
//   - cgo: the postgres-migrations job does NOT pin CGO_ENABLED, so it
//     inherits the ubuntu-latest runner default of CGO_ENABLED=1 (gcc is
//     present). The Go toolchain sets the implicit `cgo` build tag whenever
//     cgo is enabled, so a future internal/db contract test gated on
//     `//go:build cgo` WOULD compile and run in that job and therefore must
//     be named in the regex. Modeling cgo as satisfied (rather than
//     fail-safing it to exclusion) prevents that test from being silently
//     dropped from CI's Postgres coverage. The complementary loud guard
//     against any UNMODELED build tag lives in the internal/db discovery
//     contract test.
var ciBuildTags = map[string]bool{
	"fts5": true,
	"cgo":  true,
}

// ciGOOS / ciGOARCH pin the build context to the ubuntu-latest CI runner
// (GOOS=linux, GOARCH=amd64). A file constrained to `//go:build linux` is
// included regardless of the OS the generator itself runs on, and a file
// constrained to e.g. `//go:build windows` or `//go:build ignore` is
// excluded — matching exactly what CI compiles and runs.
const (
	ciGOOS   = "linux"
	ciGOARCH = "amd64"
)

// satisfiesCIBuildConstraints reports whether file would be compiled by
// the CI build context (GOOS=linux, GOARCH=amd64, tags fts5+cgo). A file
// with no //go:build constraint is always included. A file whose
// constraint is not satisfied by the fixed CI context is SKIPPED, so a
// test that never runs under CI is never named in the generated regex —
// the exact silent-coverage-divergence this generator exists to prevent.
//
// We deliberately evaluate against a fixed context rather than the host's
// because the generator must be deterministic across developer machines:
// generation that depended on the local GOOS/GOARCH/tags would produce a
// different ci.yml per platform and reintroduce drift.
func satisfiesCIBuildConstraints(file *ast.File) bool {
	expr, ok := buildConstraint(file)
	if !ok {
		// No //go:build line: unconditionally compiled, so included.
		return true
	}
	return expr.Eval(ciBuildTagSatisfied)
}

// buildConstraint returns the effective build constraint for file, if any,
// honoring Go's precedence and AND-ing rules:
//
//   - A constraint line must appear before the package clause; once we pass
//     it, no later comment can be a build constraint.
//   - The modern //go:build form (gofmt-canonical under Go 1.26) is
//     authoritative: a file has at most one, and when present it alone
//     defines the constraint — any legacy // +build lines are ignored,
//     exactly as the go toolchain does.
//   - Absent a //go:build line, ALL old-form // +build lines are AND-ed
//     together (Go semantics: each // +build line is a separate condition
//     and the file builds only if every line is satisfied). Honoring only
//     the first would wrongly include a file CI does not compile — the very
//     silent-divergence this generator exists to prevent.
//
// Comments are read from the token-positioned AST groups rather than
// re-reading bytes. constraint.Parse classifies a line via IsGoBuild /
// IsPlusBuild, so we never misread a //go:build line as a // +build line.
func buildConstraint(file *ast.File) (constraint.Expr, bool) {
	var plusBuild []constraint.Expr
	for _, group := range file.Comments {
		if group.Pos() >= file.Package {
			break
		}
		for _, comment := range group.List {
			text := comment.Text
			expr, err := constraint.Parse(text)
			if err != nil {
				continue
			}
			if constraint.IsGoBuild(text) {
				// //go:build wins outright and is unique per Go's rules;
				// return it immediately and ignore any // +build lines.
				return expr, true
			}
			// constraint.Parse succeeded and it is not a //go:build line, so
			// it is an old-form // +build line: accumulate for AND-ing.
			plusBuild = append(plusBuild, expr)
		}
	}
	switch len(plusBuild) {
	case 0:
		return nil, false
	case 1:
		return plusBuild[0], true
	default:
		combined := plusBuild[0]
		for _, expr := range plusBuild[1:] {
			combined = &constraint.AndExpr{X: combined, Y: expr}
		}
		return combined, true
	}
}

// ciBuildTagSatisfied reports whether a single build tag is satisfied by
// the fixed CI context. It resolves the well-known GOOS/GOARCH tags
// (linux, amd64) and the explicit/implicit CI build tags (fts5, cgo);
// every other tag — including other OSes, other arches, and the special
// `ignore` tag — is unsatisfied, so a file gated on it is excluded.
func ciBuildTagSatisfied(tag string) bool {
	switch tag {
	case ciGOOS, ciGOARCH:
		return true
	}
	// `unix` is a Go-defined meta-tag satisfied on linux; resolve it so a
	// `//go:build unix` test (linux is a unix GOOS) is correctly included.
	if tag == "unix" {
		return true
	}
	if ciBuildTags[tag] {
		return true
	}
	// Any tag we do not model (other OSes/arches, the special `ignore`
	// tag, goexperiment.*, etc.) is treated as unsatisfied: fail-safe
	// toward EXCLUSION so we never name a test CI would not compile. This
	// is intentional — see the doc on satisfiesCIBuildConstraints. No
	// internal/db test uses such a tag today; this only matters if one is
	// added.
	return false
}
