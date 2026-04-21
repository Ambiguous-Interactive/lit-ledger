package api

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

func TestPointerFormatViolationsIgnoresNonConstantFormats(t *testing.T) {
	t.Parallel()

	const src = `package sample
import "fmt"

func demo(format string, value any) {
	fmt.Sprintf(format, value)
	fmt.Errorf(format, value)
}
`

	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, "sample.go", src, 0)
	if err != nil {
		t.Fatalf("parser.ParseFile: %v", err)
	}

	violations := pointerFormatViolations("sample.go", fileAST, fset, collectStringConsts(fileAST))
	if len(violations) != 0 {
		t.Fatalf("expected no violations for non-constant format strings, got %v", violations)
	}
}

func TestPointerFormatViolationsDetectsPointerVerbInConstants(t *testing.T) {
	t.Parallel()

	const src = `package sample
import "fmt"

const pointerFmt = "pointer value: %p"

func demo(value any) {
	fmt.Sprintf(pointerFmt, value)
}
`

	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, "sample.go", src, 0)
	if err != nil {
		t.Fatalf("parser.ParseFile: %v", err)
	}

	violations := pointerFormatViolations("sample.go", fileAST, fset, collectStringConsts(fileAST))
	if len(violations) != 1 {
		t.Fatalf("expected exactly one violation, got %d (%v)", len(violations), violations)
	}
	if !strings.Contains(violations[0], "pointer verb %p is disallowed") {
		t.Fatalf("expected pointer-verb diagnostic, got %q", violations[0])
	}
}

func TestPointerFormatViolationsDetectsPointerVerbInConstantExpressions(t *testing.T) {
	t.Parallel()

	const src = `package sample
import "fmt"

const prefix = "pointer value: "
const pointerFmt = prefix + "%p"

func demo(value any) {
	fmt.Errorf(pointerFmt, value)
}
`

	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, "sample.go", src, 0)
	if err != nil {
		t.Fatalf("parser.ParseFile: %v", err)
	}

	violations := pointerFormatViolations("sample.go", fileAST, fset, collectStringConsts(fileAST))
	if len(violations) != 1 {
		t.Fatalf("expected exactly one violation, got %d (%v)", len(violations), violations)
	}
	if !strings.Contains(violations[0], "pointer verb %p is disallowed") {
		t.Fatalf("expected pointer-verb diagnostic, got %q", violations[0])
	}
}

func TestPointerFormatViolationsIgnoresEscapedPercentPointerSequence(t *testing.T) {
	t.Parallel()

	const src = `package sample
import "fmt"

const escapedPointerText = "literal pointer token: %%p"

func demo(value any) {
	fmt.Sprintf(escapedPointerText, value)
}
`

	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, "sample.go", src, 0)
	if err != nil {
		t.Fatalf("parser.ParseFile: %v", err)
	}

	violations := pointerFormatViolations("sample.go", fileAST, fset, collectStringConsts(fileAST))
	if len(violations) != 0 {
		t.Fatalf("expected no violations for escaped %%p sequence, got %v", violations)
	}
}

func TestPointerFormatViolationsDetectsIndexedPointerVerb(t *testing.T) {
	t.Parallel()

	const src = `package sample
import "fmt"

const indexedPointerFmt = "pointer value: %[1]p"

func demo(value any) {
	fmt.Sprintf(indexedPointerFmt, value)
}
`

	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, "sample.go", src, 0)
	if err != nil {
		t.Fatalf("parser.ParseFile: %v", err)
	}

	violations := pointerFormatViolations("sample.go", fileAST, fset, collectStringConsts(fileAST))
	if len(violations) != 1 {
		t.Fatalf("expected exactly one violation, got %d (%v)", len(violations), violations)
	}
	if !strings.Contains(violations[0], "pointer verb %p is disallowed") {
		t.Fatalf("expected pointer-verb diagnostic, got %q", violations[0])
	}
}

func TestPointerFormatViolationsDetectsPointerVerbWithModifiers(t *testing.T) {
	t.Parallel()

	const src = `package sample
import "fmt"

const leftAlignedPointerFmt = "pointer value: %-5p"
const precisionPointerFmt = "pointer value: %.5p"
const dynamicWidthPointerFmt = "pointer value: %*p"

func demo(value any) {
	fmt.Sprintf(leftAlignedPointerFmt, value)
	fmt.Sprintf(precisionPointerFmt, value)
	fmt.Sprintf(dynamicWidthPointerFmt, 4, value)
}
`

	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, "sample.go", src, 0)
	if err != nil {
		t.Fatalf("parser.ParseFile: %v", err)
	}

	violations := pointerFormatViolations("sample.go", fileAST, fset, collectStringConsts(fileAST))
	if len(violations) != 3 {
		t.Fatalf("expected exactly three violations, got %d (%v)", len(violations), violations)
	}
}

func TestPointerFormatViolationsDetectsPointerAfterEscapedPercent(t *testing.T) {
	t.Parallel()

	const src = `package sample
import "fmt"

const mixedEscapedAndPointerFmt = "literal percent then pointer: %%%p"

func demo(value any) {
	fmt.Sprintf(mixedEscapedAndPointerFmt, value)
}
`

	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, "sample.go", src, 0)
	if err != nil {
		t.Fatalf("parser.ParseFile: %v", err)
	}

	violations := pointerFormatViolations("sample.go", fileAST, fset, collectStringConsts(fileAST))
	if len(violations) != 1 {
		t.Fatalf("expected exactly one violation, got %d (%v)", len(violations), violations)
	}
}

func TestPointerFormatViolationsDetectsAliasedFmtImport(t *testing.T) {
	t.Parallel()

	const src = `package sample
import f "fmt"

const pointerFmt = "pointer value: %p"

func demo(value any) {
	f.Sprintf(pointerFmt, value)
}
`

	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, "sample.go", src, 0)
	if err != nil {
		t.Fatalf("parser.ParseFile: %v", err)
	}

	violations := pointerFormatViolations("sample.go", fileAST, fset, collectStringConsts(fileAST))
	if len(violations) != 1 {
		t.Fatalf("expected exactly one violation for aliased fmt import, got %d (%v)", len(violations), violations)
	}
}

func TestPointerFormatViolationsDetectsDotFmtImport(t *testing.T) {
	t.Parallel()

	const src = `package sample
import . "fmt"

const pointerFmt = "pointer value: %p"

func demo(value any) {
	Sprintf(pointerFmt, value)
}
`

	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, "sample.go", src, 0)
	if err != nil {
		t.Fatalf("parser.ParseFile: %v", err)
	}

	violations := pointerFormatViolations("sample.go", fileAST, fset, collectStringConsts(fileAST))
	if len(violations) != 1 {
		t.Fatalf("expected exactly one violation for dot fmt import, got %d (%v)", len(violations), violations)
	}
}

func TestPointerFormatViolationsIgnoresUserDefinedSprintfMethod(t *testing.T) {
	t.Parallel()

	// A user-defined type with a Sprintf method must not be confused
	// with fmt.Sprintf. Without an "fmt" import in scope, the selector
	// x.Sprintf cannot resolve to fmt.
	const src = `package sample

type formatter struct{}

const pointerFmt = "pointer value: %p"

func (formatter) Sprintf(format string, args ...any) string { return format }

func demo(value any) {
	var x formatter
	x.Sprintf(pointerFmt, value)
}
`

	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, "sample.go", src, 0)
	if err != nil {
		t.Fatalf("parser.ParseFile: %v", err)
	}

	violations := pointerFormatViolations("sample.go", fileAST, fset, collectStringConsts(fileAST))
	if len(violations) != 0 {
		t.Fatalf("expected no violations for user-defined Sprintf method, got %v", violations)
	}
}
