// Command generate-settings-registry emits a TypeScript mirror of the
// Go settings registry at internal/settings.
//
// The Go registry is the source of truth. This generator serializes a
// snapshot of settings.All() into a typed TypeScript module that the
// frontend (web/src/lib/settings-registry.ts) consumes for the Settings
// UI's search, reset-to-defaults, and modified-vs-default badges.
//
// Output is byte-deterministic: entries are sorted by Key, the template
// has no timestamp or environment leakage, line endings are LF only,
// and the file always ends in a single trailing newline. The companion
// scripts/lint-settings-registry-mirror.sh reruns this generator with
// -check to verify the committed mirror is byte-equal to a fresh run.
//
// Flags:
//
//	-output PATH   write the generated module to PATH (default: stdout)
//	-check         compare a fresh generation to the on-disk -output (or
//	               web/src/lib/settings-registry.ts when -output is empty)
//	               and exit non-zero if they differ. Implies "do not
//	               write."
//
// Regenerate via: make generate-settings-registry
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/settings"
)

// normalizeLineEndings collapses CRLF/CR to LF so the -check byte-equality
// comparison is autocrlf-immune. The on-disk worktree copy may have been
// rewritten to CRLF by Git for Windows' default core.autocrlf=true on a
// pre-existing local clone whose checkout pre-dated .gitattributes's
// `* text=auto eol=lf` anchor; the generator's output is always LF-only.
// Without this normalization, a Windows contributor's first `make
// lint-settings-registry-mirror` run spuriously reports "out of date" even
// though the LF-only registry source is byte-equal to a fresh generation.
func normalizeLineEndings(b []byte) []byte {
	out := bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
	out = bytes.ReplaceAll(out, []byte("\r"), []byte("\n"))
	return out
}

func main() {
	output := flag.String("output", "", "write generated TypeScript module to this path (default: stdout)")
	check := flag.Bool("check", false, "compare a fresh generation against the on-disk file and exit non-zero if they differ")
	flag.Parse()

	all := settings.All()

	body, err := Generate(all)
	if err != nil {
		fmt.Fprintf(os.Stderr, "generate-settings-registry: %v\n", err)
		os.Exit(1)
	}

	if *check {
		target := *output
		if target == "" {
			target = defaultMirrorPath
		}
		//#nosec G304 -- developer-facing code generator; target is a CLI -output flag (or repo-relative defaultMirrorPath) supplied by the build
		existing, err := os.ReadFile(target)
		if err != nil {
			fmt.Fprintf(os.Stderr, "generate-settings-registry: reading %q for -check: %v\n", target, err)
			fmt.Fprintf(os.Stderr, "generate-settings-registry: regenerate via: make generate-settings-registry\n")
			os.Exit(1)
		}
		// Normalize line endings before comparing: a worktree autocrlf
		// conversion on Windows can rewrite the on-disk file to CRLF
		// even though the generator's output is always LF-only. Without
		// this, the comparison spuriously reports "out of date" on a
		// Windows clone whose checkout pre-dated .gitattributes.
		existingNorm := normalizeLineEndings(existing)
		bodyNorm := normalizeLineEndings(body)
		if !bytes.Equal(existingNorm, bodyNorm) {
			fmt.Fprintf(os.Stderr, "generate-settings-registry: %q is out of date (%d bytes on disk, %d bytes fresh; line-ending-normalized comparison)\n", target, len(existing), len(body))
			fmt.Fprintf(os.Stderr, "generate-settings-registry: regenerate via: make generate-settings-registry\n")
			os.Exit(1)
		}
		return
	}

	if *output == "" {
		if _, err := os.Stdout.Write(body); err != nil {
			fmt.Fprintf(os.Stderr, "generate-settings-registry: writing stdout: %v\n", err)
			os.Exit(1)
		}
		return
	}

	//#nosec G306 -- generated TS source mirror is checked into the repo and read by every developer/CI; world-readable mode matches the rest of the tree
	if err := os.WriteFile(*output, body, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "generate-settings-registry: writing %q: %v\n", *output, err)
		os.Exit(1)
	}
}

// defaultMirrorPath is the on-disk location of the generated TS module.
// Used when -check is invoked without an explicit -output. Path is
// repo-relative; the generator is intended to be run from the repo
// root (`make generate-settings-registry` and the lint script both
// guarantee this), so a relative path is sufficient and avoids the
// embedded-build-time-path footgun.
const defaultMirrorPath = "web/src/lib/settings-registry.ts"
