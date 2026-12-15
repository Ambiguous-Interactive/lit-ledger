package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// TestOTELInitOrderingContract enforces the boot-time invariants for
// cmd/server/main.go that Phase 2 established:
//
//  1. observability.Init MUST be called somewhere in the file. Init is
//     the only sanctioned entry point for the OpenTelemetry trace /
//     meter / logger pipeline; bypassing it leaks the global slog
//     default into production logs and disables the OTEL ring buffer
//     that powers /api/otel/events.
//
//  2. observability.Init MUST be invoked BEFORE api.RegisterRoutes in
//     the same enclosing function. RegisterRoutes wires every handler
//     and dependency that expects an OTEL-bridged logger; constructing
//     them before Init means the early-boot logs are silently dropped
//     on the floor and traces lack a parent span.
//
//  3. middleware.RequestLoggerWithConfig MUST NOT appear anywhere in
//     the file. The legacy Echo log.Printf middleware was replaced by
//     echootel.NewMiddlewareWithConfig; reintroducing it produces double logging
//     and breaks the canonical http.server.request.duration histogram
//     emitted by echootel.
//
//  4. slog.Default MUST NOT appear anywhere in the file. The bootstrap
//     logger (slog.New(...)) is created explicitly before Init returns
//     the OTEL-bridged logger; reaching for slog.Default reintroduces
//     the global mutable handler this package was designed to avoid.
//
// Detection uses go/parser + AST per project rule 17 and resolves
// import-local names via testutil.ImportLocalNames per rule 19, so
// aliased imports (`obs "…/observability"`) and dot imports cannot
// silently bypass the contract.
func TestOTELInitOrderingContract(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	mainPath := filepath.Join(filepath.Dir(thisFile), "main.go")

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, mainPath, nil, 0)
	if err != nil {
		t.Fatalf("parser.ParseFile(%q): %v", mainPath, err)
	}

	const (
		observabilityPath  = "github.com/Ambiguous-Interactive/lit-ledger/internal/observability"
		apiPath            = "github.com/Ambiguous-Interactive/lit-ledger/internal/api"
		echoMiddlewarePath = "github.com/labstack/echo/v5/middleware"
		stdlibSlogPath     = "log/slog"
	)

	obsNames, obsDot, obsImported := testutil.ImportLocalNames(file, observabilityPath)
	apiNames, apiDot, apiImported := testutil.ImportLocalNames(file, apiPath)
	mwNames, mwDot, mwImported := testutil.ImportLocalNames(file, echoMiddlewarePath)
	slogNames, slogDot, slogImported := testutil.ImportLocalNames(file, stdlibSlogPath)

	type initSite struct {
		fnName string
		pos    token.Pos
	}
	var (
		initCalls          []initSite
		registerCalls      []initSite
		requestLoggerCalls []token.Position
		slogDefaultCalls   []token.Position
	)

	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		fnName := ""
		if fn.Name != nil {
			fnName = fn.Name.Name
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if obsImported && isQualifiedCall(call, obsNames, obsDot, "Init") {
				initCalls = append(initCalls, initSite{fnName: fnName, pos: call.Pos()})
			}
			if apiImported && isQualifiedCall(call, apiNames, apiDot, "RegisterRoutes") {
				registerCalls = append(registerCalls, initSite{fnName: fnName, pos: call.Pos()})
			}
			if mwImported && isQualifiedCall(call, mwNames, mwDot, "RequestLoggerWithConfig") {
				requestLoggerCalls = append(requestLoggerCalls, fset.Position(call.Pos()))
			}
			if slogImported && isQualifiedCall(call, slogNames, slogDot, "Default") {
				slogDefaultCalls = append(slogDefaultCalls, fset.Position(call.Pos()))
			}
			return true
		})
	}

	var failures []string

	// Rule 1: observability.Init must be called.
	if len(initCalls) == 0 {
		failures = append(failures, "missing observability.Init call: the OTEL pipeline must be initialized before any handler / logger is constructed (otherwise logs/traces silently bypass the ring buffer and OTLP exporter)")
	}

	// Rule 2: every observability.Init call must precede every
	// api.RegisterRoutes call in the SAME enclosing function. We compare
	// per-function so a future split into helper functions does not
	// silently regress.
	for _, reg := range registerCalls {
		var precedingInit bool
		for _, init := range initCalls {
			if init.fnName == reg.fnName && init.pos < reg.pos {
				precedingInit = true
				break
			}
		}
		if !precedingInit {
			pos := fset.Position(reg.pos)
			failures = append(failures, pos.String()+
				": api.RegisterRoutes called without a preceding observability.Init in the same function — Init must wire the OTEL providers BEFORE RegisterRoutes constructs handlers that depend on the bridged logger")
		}
	}

	// Rule 3: RequestLoggerWithConfig is forbidden.
	for _, pos := range requestLoggerCalls {
		failures = append(failures, pos.String()+
			": middleware.RequestLoggerWithConfig is forbidden — echootel.NewMiddlewareWithConfig records the canonical http.server.request.duration histogram; running both double-counts every request")
	}

	// Rule 4: slog.Default is forbidden anywhere in the file.
	for _, pos := range slogDefaultCalls {
		failures = append(failures, pos.String()+
			": slog.Default is forbidden — the bootstrap path constructs an explicit slog.New(...) handler so the OTEL-bridged logger from observability.Init flows through the entire process; slog.Default reintroduces global mutable state")
	}

	if len(failures) > 0 {
		sort.Strings(failures)
		t.Fatalf("cmd/server/main.go OTEL init contract violations:\n  %s", strings.Join(failures, "\n  "))
	}
}

// isQualifiedCall reports whether call dispatches to <pkg>.<name> where
// <pkg> is one of the local names bound to the target import path (or
// the bare ident <name> when the package was dot-imported). Mirrors the
// helper used in walker_and_splitlist_contract_test.go.
func isQualifiedCall(call *ast.CallExpr, names map[string]struct{}, dotImported bool, name string) bool {
	switch fn := call.Fun.(type) {
	case *ast.SelectorExpr:
		pkg, ok := fn.X.(*ast.Ident)
		if !ok || fn.Sel == nil {
			return false
		}
		if _, bound := names[pkg.Name]; !bound {
			return false
		}
		return fn.Sel.Name == name
	case *ast.Ident:
		if !dotImported {
			return false
		}
		return fn.Name == name
	}
	return false
}
