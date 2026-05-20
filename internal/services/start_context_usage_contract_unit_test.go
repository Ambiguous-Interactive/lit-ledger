package services

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// TestStartContextUsageContract_Synthetic parses an in-memory Go source with
// the four representative shapes and confirms the contract flags only the
// Start(ctx) method that ignores its context parameter. The main contract test
// runs against the live services tree; this keeps the matcher honest if the
// package is ever fully clean.
func TestStartContextUsageContract_Synthetic(t *testing.T) {
	t.Parallel()

	src := `package services

import "context"

type svc struct{}

// (i) Start(ctx) that uses ctx -> not flagged.
func (s *svc) Start(ctx context.Context) error {
	_ = ctx.Err()
	return nil
}

type ignorer struct{}

// (ii) Start(ctx) that ignores ctx -> flagged.
func (s *ignorer) Start(ctx context.Context) error {
	return nil
}

type underscore struct{}

// (iii) Start(_ context.Context) -> not flagged (explicit opt-out).
func (s *underscore) Start(_ context.Context) error {
	return nil
}

type other struct{}

// (iv) non-Start method ignoring ctx -> ignored by the contract.
func (s *other) Run(ctx context.Context) error {
	return nil
}
`

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "synth.go", src, parser.AllErrors)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}

	ctxNames := contextLocalNames(file)

	type result struct {
		isStart bool
		flagged bool
	}
	results := map[string]result{}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || fn.Name == nil {
			continue
		}
		recv := receiverTypeName(fn.Recv)
		isStart := isStartMethodWithContext(fn, ctxNames)
		flagged := false
		if isStart {
			params := startContextParamNames(fn, ctxNames)
			flagged = !startMethodUsesContext(fn, params)
		}
		results[recv] = result{isStart: isStart, flagged: flagged}
	}

	// (i) uses ctx.
	if r := results["svc"]; !r.isStart || r.flagged {
		t.Fatalf("svc.Start: isStart=%v flagged=%v, want isStart=true flagged=false", r.isStart, r.flagged)
	}
	// (ii) ignores ctx.
	if r := results["ignorer"]; !r.isStart || !r.flagged {
		t.Fatalf("ignorer.Start: isStart=%v flagged=%v, want isStart=true flagged=true", r.isStart, r.flagged)
	}
	// (iii) underscore opt-out.
	if r := results["underscore"]; !r.isStart || r.flagged {
		t.Fatalf("underscore.Start: isStart=%v flagged=%v, want isStart=true flagged=false", r.isStart, r.flagged)
	}
	// (iv) non-Start method is not considered.
	if r := results["other"]; r.isStart {
		t.Fatalf("other.Run: isStart=%v, want false (not a Start method)", r.isStart)
	}
}

// TestStartContextUsageContract_DotImport confirms the matcher honors a
// dot-imported "context" package, where context.Context surfaces as the bare
// identifier Context.
func TestStartContextUsageContract_DotImport(t *testing.T) {
	t.Parallel()

	src := `package services

import . "context"

type svc struct{}

func (s *svc) Start(ctx Context) error {
	_ = ctx
	return nil
}

type ignorer struct{}

func (s *ignorer) Start(ctx Context) error {
	return nil
}
`

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "synth_dot.go", src, parser.AllErrors)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}

	ctxNames := contextLocalNames(file)

	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil {
			continue
		}
		if !isStartMethodWithContext(fn, ctxNames) {
			t.Fatalf("%s.Start: dot-imported context.Context not recognized as a context param", receiverTypeName(fn.Recv))
		}
		params := startContextParamNames(fn, ctxNames)
		flagged := !startMethodUsesContext(fn, params)
		switch receiverTypeName(fn.Recv) {
		case "svc":
			if flagged {
				t.Fatalf("svc.Start (dot import) flagged, want not flagged")
			}
		case "ignorer":
			if !flagged {
				t.Fatalf("ignorer.Start (dot import) not flagged, want flagged")
			}
		}
	}
}
