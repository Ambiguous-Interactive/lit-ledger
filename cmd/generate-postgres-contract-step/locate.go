package main

import (
	"errors"
	"fmt"
	"strings"
)

// protectedStepName is the `name:` value of the step whose run-block body
// the generator owns. The locator finds the block by this name, never by
// line number, so unrelated edits above/below it cannot misalign it.
const protectedStepName = "Run Postgres migration-up and repository contracts"

// errStepNotFound is returned when the protected step (or its run: |
// block) cannot be located. Surfaced verbatim to the operator with a
// remediation hint.
var errStepNotFound = errors.New("could not locate the protected step's run: | block")

// runBlock describes the located `run: |` literal block: the byte range
// of its body lines and the indentation to re-apply on write-back.
type runBlock struct {
	// bodyStart is the index of the first body line in the lines slice.
	bodyStart int
	// bodyEnd is one past the index of the last body line (half-open).
	bodyEnd int
	// indent is the leading-space prefix every body line shares (the
	// run: key indent + the block's extra indent). Body lines are
	// re-emitted at exactly this indent.
	indent string
	// lines is the full file split on "\n" (no trailing-newline entry is
	// dropped; see splitLines).
	lines []string
	// trailingNewline records whether the original file ended with "\n",
	// so a write-back round-trips the final byte exactly.
	trailingNewline bool
}

// locateRunBlock finds the protected step's `run: |` literal block in the
// workflow source.
//
// Algorithm (a small, well-tested literal locator rather than a full YAML
// round-trip, which would reflow/re-quote the whole file):
//  1. Reject CRLF up front — the committed workflow is LF-only and a
//     mixed-ending file would make byte-equality checks platform-fragile.
//  2. Find the unique `- name: <protectedStepName>` line.
//  3. Within that step, find the `run: |` (or `run: |-` etc. — rejected,
//     see below) key at a deeper indent than the step's `- name:` content.
//  4. The body is the run of subsequent lines indented strictly deeper
//     than the `run:` key, up to (but excluding) the first line whose
//     indent returns to <= the run: key indent (or EOF). Blank lines
//     inside the body are tolerated.
//  5. Reject tabs in the located region (YAML forbids tab indentation;
//     a tab here would mean the file was hand-edited in a way the locator
//     cannot safely round-trip).
func locateRunBlock(source string) (runBlock, error) {
	if strings.Contains(source, "\r") {
		return runBlock{}, fmt.Errorf("%w: workflow contains CR/CRLF line endings; the generator requires LF-only files", errStepNotFound)
	}

	trailingNewline := strings.HasSuffix(source, "\n")
	lines := splitLines(source)

	nameLine, err := findUniqueStepNameLine(lines)
	if err != nil {
		return runBlock{}, err
	}

	runIdx, runIndent, err := findRunKey(lines, nameLine)
	if err != nil {
		return runBlock{}, err
	}

	bodyStart := runIdx + 1
	bodyEnd, bodyIndent, err := findBodyExtent(lines, bodyStart, runIndent)
	if err != nil {
		return runBlock{}, err
	}

	return runBlock{
		bodyStart:       bodyStart,
		bodyEnd:         bodyEnd,
		indent:          bodyIndent,
		lines:           lines,
		trailingNewline: trailingNewline,
	}, nil
}

// findUniqueStepNameLine returns the index of the single
// `- name: <protectedStepName>` line. Missing → error; duplicated →
// error (the guard separately forbids a duplicate step, but the locator
// must also refuse to guess which one to rewrite).
func findUniqueStepNameLine(lines []string) (int, error) {
	idx := -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		// Match both `- name: X` (sequence item) and `name: X` forms;
		// the protected step is authored as a sequence item.
		afterDash := strings.TrimSpace(strings.TrimPrefix(trimmed, "-"))
		if afterDash == "name: "+protectedStepName {
			if idx != -1 {
				return -1, fmt.Errorf("%w: found multiple steps named %q", errStepNotFound, protectedStepName)
			}
			idx = i
		}
	}
	if idx == -1 {
		return -1, fmt.Errorf("%w: no step named %q", errStepNotFound, protectedStepName)
	}
	return idx, nil
}

// findRunKey locates the `run: |` key belonging to the step that starts
// at nameLine. It scans forward from nameLine and stops at the next step
// boundary (a line at or shallower than the step's own indent that starts
// a new sequence item or a shallower mapping), so a `run:` from a later
// step is never matched.
func findRunKey(lines []string, nameLine int) (int, string, error) {
	stepIndent := leadingSpaces(lines[nameLine])
	for i := nameLine + 1; i < len(lines); i++ {
		line := lines[i]
		if strings.TrimSpace(line) == "" {
			continue
		}
		indent := leadingSpaces(line)
		// A new sequence item ("- ...") at the step indent ends this step.
		if indent <= stepIndent && strings.HasPrefix(strings.TrimSpace(line), "-") {
			break
		}
		// A shallower mapping key ends the steps list entirely.
		if indent < stepIndent {
			break
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "run: |" {
			return i, indent, nil
		}
		// KNOWN-SAFE LIMITATION (intentional, fail-safe): we accept ONLY the
		// exact `run: |` literal block. Every other run: scalar form is
		// rejected with a clear error rather than rewritten —
		//   - `run: |` with a trailing comment ("run: | # note"),
		//   - chomped/kept indicators (`run: |-`, `run: |+`),
		//   - folded scalars (`run: >`, `run: >-`),
		//   - quoted or inline scalars (`run: "..."`, `run: echo hi`).
		// These would each need different block-extent/newline semantics to
		// round-trip byte-exactly; refusing them is safe (it never corrupts
		// the file) and the protected step is authored as plain `run: |`.
		// The workflow-contracts structural guard separately pins `run: |`
		// + `shell: bash` for this step, so an author cannot silently switch
		// the step to a rejected form without that guard failing too.
		if strings.HasPrefix(trimmed, "run:") {
			return -1, "", fmt.Errorf("%w: the step's run: value must be a literal block (`run: |`), got %q", errStepNotFound, trimmed)
		}
	}
	return -1, "", fmt.Errorf("%w: step %q has no run: | block", errStepNotFound, protectedStepName)
}

// findBodyExtent returns the half-open [start, end) range of body lines
// for a `run: |` block whose key sits at runIndent, plus the shared body
// indentation. The body is every line indented strictly deeper than
// runIndent until the indentation returns to <= runIndent (non-blank) or
// EOF. Trailing blank lines that belong to the block (deeper-or-blank
// run) are kept inside the block but the body indent is derived from the
// first non-blank body line.
func findBodyExtent(lines []string, start int, runIndent string) (int, string, error) {
	runIndentLen := len(runIndent)
	bodyIndent := ""
	haveIndent := false
	end := start
	for i := start; i < len(lines); i++ {
		line := lines[i]
		if strings.TrimSpace(line) == "" {
			// A blank line is part of the block only if a later non-blank
			// line is still deeper than runIndent; decide lazily by
			// continuing and trimming trailing blanks afterward.
			end = i + 1
			continue
		}
		indent := leadingSpaces(line)
		if len(indent) <= runIndentLen {
			break
		}
		if containsTab(line) {
			return 0, "", fmt.Errorf("%w: body line %d contains a tab; YAML block bodies in this workflow are space-indented", errStepNotFound, i+1)
		}
		if !haveIndent {
			bodyIndent = indent
			haveIndent = true
		}
		end = i + 1
	}
	if !haveIndent {
		return 0, "", fmt.Errorf("%w: step %q has an empty run: | block", errStepNotFound, protectedStepName)
	}
	// Trim trailing blank lines back out of the block: they belong to the
	// inter-step spacing, not the run body.
	for end > start && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	return end, bodyIndent, nil
}

// extractBody returns the located block's body as a de-indented string
// (each line stripped of the shared block indent), with a trailing
// newline. This is the form compared against the generated body.
func (b runBlock) extractBody() string {
	var sb strings.Builder
	for i := b.bodyStart; i < b.bodyEnd; i++ {
		line := b.lines[i]
		if strings.TrimSpace(line) == "" {
			sb.WriteString("\n")
			continue
		}
		sb.WriteString(strings.TrimPrefix(line, b.indent))
		sb.WriteString("\n")
	}
	return sb.String()
}

// rewrite returns the full workflow source with the located block's body
// replaced by the supplied de-indented body (re-indented to the block's
// indent). Everything outside the body byte range is preserved exactly.
func (b runBlock) rewrite(newBody string) string {
	bodyLines := splitLines(strings.TrimRight(newBody, "\n"))
	indented := make([]string, 0, len(bodyLines))
	for _, line := range bodyLines {
		if line == "" {
			indented = append(indented, "")
			continue
		}
		indented = append(indented, b.indent+line)
	}

	out := make([]string, 0, len(b.lines)-(b.bodyEnd-b.bodyStart)+len(indented))
	out = append(out, b.lines[:b.bodyStart]...)
	out = append(out, indented...)
	out = append(out, b.lines[b.bodyEnd:]...)

	joined := strings.Join(out, "\n")
	if b.trailingNewline {
		joined += "\n"
	}
	return joined
}

// splitLines splits on "\n" and drops the empty trailing element that a
// final newline produces, so re-joining with "\n" plus the recorded
// trailingNewline flag round-trips the original bytes exactly.
func splitLines(s string) []string {
	parts := strings.Split(s, "\n")
	if len(parts) > 0 && parts[len(parts)-1] == "" && strings.HasSuffix(s, "\n") {
		parts = parts[:len(parts)-1]
	}
	return parts
}

func leadingSpaces(s string) string {
	n := 0
	for n < len(s) && s[n] == ' ' {
		n++
	}
	return s[:n]
}

func containsTab(s string) bool {
	return strings.ContainsRune(s, '\t')
}
