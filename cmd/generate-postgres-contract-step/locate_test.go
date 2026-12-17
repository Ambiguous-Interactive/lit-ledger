package main

import (
	"strings"
	"testing"
)

// wrapStep embeds a run-block body inside a representative postgres-migrations
// job so the locator is exercised against realistic surrounding steps.
func wrapStep(body string) string {
	indented := indentLines(body, "          ")
	return `name: CI
jobs:
  postgres-migrations:
    runs-on: ubuntu-latest
    steps:
      - name: Checkout
        uses: actions/checkout@v6
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
` + indented + `      - name: Done
        run: echo done
`
}

func indentLines(body, indent string) string {
	var sb strings.Builder
	for _, line := range splitLines(strings.TrimRight(body, "\n")) {
		if line == "" {
			sb.WriteString("\n")
			continue
		}
		sb.WriteString(indent)
		sb.WriteString(line)
		sb.WriteString("\n")
	}
	return sb.String()
}

const sampleBody = `host_port="x"
repository_contracts='^(TestA|TestB)$'
go test -tags fts5 ./internal/db \
  -run "$repository_contracts" \
  -count=1
`

func TestLocateRunBlockExtractsBody(t *testing.T) {
	source := wrapStep(sampleBody)
	block, err := locateRunBlock(source)
	if err != nil {
		t.Fatalf("locateRunBlock returned error: %v", err)
	}
	got := block.extractBody()
	if got != sampleBody {
		t.Fatalf("extractBody mismatch\n got: %q\nwant: %q", got, sampleBody)
	}
	if block.indent != "          " {
		t.Fatalf("block indent = %q, want 10 spaces", block.indent)
	}
}

func TestLocateRunBlockRewritePreservesSurroundings(t *testing.T) {
	source := wrapStep(sampleBody)
	block, err := locateRunBlock(source)
	if err != nil {
		t.Fatalf("locateRunBlock returned error: %v", err)
	}
	newBody := generateRunBody([]string{"TestPostgresMigrationUpWithDSN", "TestZebra"})
	updated := block.rewrite(newBody)

	// Surrounding steps must be untouched.
	for _, marker := range []string{"name: Checkout", "uses: actions/checkout@v6", "name: Done", "run: echo done"} {
		if !strings.Contains(updated, marker) {
			t.Fatalf("rewrite dropped surrounding content %q\n%s", marker, updated)
		}
	}
	// New body must be present at the right indent.
	if !strings.Contains(updated, "          repository_contracts='^(TestPostgresMigrationUpWithDSN|TestZebra)$'") {
		t.Fatalf("rewrite did not re-indent the new body\n%s", updated)
	}
	// Re-locating must round-trip the new body exactly.
	reblock, err := locateRunBlock(updated)
	if err != nil {
		t.Fatalf("re-locate returned error: %v", err)
	}
	if got := reblock.extractBody(); got != newBody {
		t.Fatalf("round-trip body mismatch\n got: %q\nwant: %q", got, newBody)
	}
}

func TestLocateRunBlockRejectsCRLF(t *testing.T) {
	source := strings.ReplaceAll(wrapStep(sampleBody), "\n", "\r\n")
	if _, err := locateRunBlock(source); err == nil {
		t.Fatal("expected CRLF rejection, got nil")
	} else if !strings.Contains(err.Error(), "CR/CRLF") {
		t.Fatalf("expected CR/CRLF error, got: %v", err)
	}
}

func TestLocateRunBlockRejectsTabsInBody(t *testing.T) {
	// The tabbed line is space-indented deeper than the run: key (so it is
	// inside the block) but contains an embedded tab, which the locator
	// must reject rather than silently round-trip.
	source := `name: CI
jobs:
  postgres-migrations:
    steps:
      - name: Run Postgres migration-up and repository contracts
        run: |
          host_port="x"
          repository_contracts=` + "'^(\tTestTabbed)$'\n"
	if _, err := locateRunBlock(source); err == nil {
		t.Fatal("expected tab rejection, got nil")
	} else if !strings.Contains(err.Error(), "tab") {
		t.Fatalf("expected tab error, got: %v", err)
	}
}

func TestLocateRunBlockMissingStep(t *testing.T) {
	source := `name: CI
jobs:
  other:
    steps:
      - name: Something Else
        run: |
          echo hi
`
	_, err := locateRunBlock(source)
	if err == nil {
		t.Fatal("expected missing-step error, got nil")
	}
	if !strings.Contains(err.Error(), "no step named") {
		t.Fatalf("expected no-step error, got: %v", err)
	}
}

func TestLocateRunBlockDuplicateStep(t *testing.T) {
	body := indentLines(sampleBody, "          ")
	source := `name: CI
jobs:
  postgres-migrations:
    steps:
      - name: Run Postgres migration-up and repository contracts
        run: |
` + body + `      - name: Run Postgres migration-up and repository contracts
        run: |
` + body
	_, err := locateRunBlock(source)
	if err == nil {
		t.Fatal("expected duplicate-step error, got nil")
	}
	if !strings.Contains(err.Error(), "multiple steps") {
		t.Fatalf("expected multiple-steps error, got: %v", err)
	}
}

func TestLocateRunBlockRejectsNonLiteralRun(t *testing.T) {
	for name, runValue := range map[string]string{
		"folded":          "run: >",
		"inline":          "run: echo hi",
		"chomped":         "run: |-",
		"kept":            "run: |+",
		"foldedChomped":   "run: >-",
		"quoted":          `run: "echo hi"`,
		"trailingComment": "run: | # heal me",
	} {
		t.Run(name, func(t *testing.T) {
			source := `name: CI
jobs:
  postgres-migrations:
    steps:
      - name: Run Postgres migration-up and repository contracts
        ` + runValue + `
          echo hi
`
			if _, err := locateRunBlock(source); err == nil {
				t.Fatalf("expected non-literal run rejection for %q, got nil", runValue)
			}
		})
	}
}

func TestLocateRunBlockTrailingWhitespaceRoundTrips(t *testing.T) {
	// A body line carrying trailing whitespace must survive extract→rewrite
	// unchanged (the body indent is stripped, not the trailing spaces).
	bodyWithTrailing := "host_port=\"x\"   \nrepository_contracts='^(TestA)$'\n"
	source := wrapStep(bodyWithTrailing)
	block, err := locateRunBlock(source)
	if err != nil {
		t.Fatalf("locateRunBlock returned error: %v", err)
	}
	if got := block.extractBody(); got != bodyWithTrailing {
		t.Fatalf("trailing-whitespace body not preserved\n got: %q\nwant: %q", got, bodyWithTrailing)
	}
}

func TestLocateRunBlockNoTrailingNewline(t *testing.T) {
	source := strings.TrimRight(wrapStep(sampleBody), "\n")
	block, err := locateRunBlock(source)
	if err != nil {
		t.Fatalf("locateRunBlock returned error: %v", err)
	}
	if block.trailingNewline {
		t.Fatal("trailingNewline should be false for a file without a final newline")
	}
	updated := block.rewrite(sampleBody)
	if strings.HasSuffix(updated, "\n") {
		t.Fatal("rewrite must not add a trailing newline when the source had none")
	}
}

func TestLocateRunBlockOtherStepRunNotMatched(t *testing.T) {
	// The protected step has no run block but a LATER step does; the
	// locator must not borrow the later step's run block.
	source := `name: CI
jobs:
  postgres-migrations:
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
      - name: Other
        run: |
          echo other
`
	if _, err := locateRunBlock(source); err == nil {
		t.Fatal("expected missing run-block error, got nil")
	}
}

func TestSplitLinesRoundTrip(t *testing.T) {
	for _, s := range []string{"", "a", "a\n", "a\nb", "a\nb\n", "\n", "\n\n"} {
		parts := splitLines(s)
		joined := strings.Join(parts, "\n")
		if strings.HasSuffix(s, "\n") {
			joined += "\n"
		}
		if joined != s {
			t.Fatalf("splitLines round-trip failed for %q: got %q", s, joined)
		}
	}
}
