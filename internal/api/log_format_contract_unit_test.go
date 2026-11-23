package api

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

func TestContainsRawStringFormatVerb(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		format string
		want   bool
	}{
		{name: "detects direct string verb", format: "value=%s", want: true},
		{name: "detects indexed string verb", format: "value=%[2]s", want: true},
		{name: "ignores quoted verb", format: "value=%q", want: false},
		{name: "ignores escaped percent", format: "literal=%%s", want: false},
		{name: "ignores non-string verb", format: "count=%d", want: false},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := containsRawStringFormatVerb(tc.format); got != tc.want {
				t.Fatalf("containsRawStringFormatVerb(%q) = %v, want %v", tc.format, got, tc.want)
			}
		})
	}
}

func TestRawStringVerbLogViolationsDetectsLoggerCallsAndRejectsDynamicFormats(t *testing.T) {
	t.Parallel()

	const src = `package sample
import (
	f "fmt"
	"log"
	"log/slog"
)

func demo(input string, err error, logger *slog.Logger) {
	logger.Warn(f.Sprintf("unsafe=%s", input))
	logger.Warn(f.Sprintf("safe=%q", input))
	log.Printf("unsafe=%s", input)
	_ = f.Errorf("not a log %s", input)
	log.Printf("safe=%q", input)
	log.Printf("literal=%%s")
	log.Printf("wrapped=%[1]s", input)
	warn := log.Printf
	warn("aliased=%s", input)
	log.Printf("count=%d", 2)
	log.Printf(dynamicFormat(input), input)
	_ = err
}

func dynamicFormat(_ string) string { return "dynamic=%s" }
`

	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, "sample.go", src, 0)
	if err != nil {
		t.Fatalf("parser.ParseFile: %v", err)
	}

	violations := rawStringVerbLogViolations("sample.go", fileAST, fset, collectStringConsts(fileAST))
	if len(violations) != 5 {
		t.Fatalf("expected 5 violations, got %d (%v)", len(violations), violations)
	}

	rawVerbViolations := 0
	dynamicViolations := 0
	for _, v := range violations {
		switch {
		case strings.Contains(v, "raw %s verb is disallowed"):
			rawVerbViolations++
		case strings.Contains(v, "non-constant format string is disallowed"):
			dynamicViolations++
		default:
			t.Fatalf("unexpected violation text: %q", v)
		}
	}
	if rawVerbViolations != 4 {
		t.Fatalf("expected 4 raw %%s violations, got %d (%v)", rawVerbViolations, violations)
	}
	if dynamicViolations != 1 {
		t.Fatalf("expected 1 non-constant format violation, got %d (%v)", dynamicViolations, violations)
	}
}

func TestRawStringVerbLogViolationsDoesNotTreatArbitraryFmtIdentifierAsStdlibFmt(t *testing.T) {
	t.Parallel()

	const src = `package sample

type fmt struct{}

func (fmt) Errorf(_ string, _ ...any) {}

func demo(input string) {
	var logger fmt
	logger.Errorf("unsafe=%s", input)
}
`

	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, "sample.go", src, 0)
	if err != nil {
		t.Fatalf("parser.ParseFile: %v", err)
	}

	violations := rawStringVerbLogViolations("sample.go", fileAST, fset, collectStringConsts(fileAST))
	if len(violations) != 1 {
		t.Fatalf("expected 1 violation, got %d (%v)", len(violations), violations)
	}
	if !strings.Contains(violations[0], "raw %s verb is disallowed") {
		t.Fatalf("unexpected violation text: %q", violations[0])
	}
}
