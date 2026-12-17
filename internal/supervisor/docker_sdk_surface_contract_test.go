package supervisor

import (
	"fmt"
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

var forbiddenDockerSDKSurfaceMethods = map[string]string{
	"ContainerArchive":             "Docker archive/cp advisories require archive API reachability",
	"ContainerArchiveInfo":         "Docker archive/cp advisories require archive API reachability",
	"ContainerArchivePath":         "Docker archive/cp advisories require archive API reachability",
	"ContainerAttach":              "the supervisor should not expose generic container attachment",
	"ContainerCommit":              "the supervisor should not persist arbitrary container filesystem state",
	"ContainerExecAttach":          "the supervisor should not expose generic exec APIs",
	"ContainerExecCreate":          "the supervisor should not expose generic exec APIs",
	"ContainerExecInspect":         "the supervisor should not expose generic exec APIs",
	"ContainerExecResize":          "the supervisor should not expose generic exec APIs",
	"ContainerExecStart":           "the supervisor should not expose generic exec APIs",
	"ContainerExport":              "the supervisor should not expose generic container export APIs",
	"CopyFromContainer":            "Docker archive/cp advisories require copy API reachability",
	"CopyToContainer":              "Docker archive/cp advisories require copy API reachability",
	"PluginCreate":                 "the supervisor does not manage Docker plugins",
	"PluginDisable":                "the supervisor does not manage Docker plugins",
	"PluginEnable":                 "the supervisor does not manage Docker plugins",
	"PluginInstall":                "the supervisor does not manage Docker plugins",
	"PluginInspectWithRaw":         "the supervisor does not manage Docker plugins",
	"PluginList":                   "the supervisor does not manage Docker plugins",
	"PluginPush":                   "the supervisor does not manage Docker plugins",
	"PluginRemove":                 "the supervisor does not manage Docker plugins",
	"PluginSet":                    "the supervisor does not manage Docker plugins",
	"PluginUpgrade":                "the supervisor does not manage Docker plugins",
	"PutContainerArchive":          "Docker archive/cp advisories require archive API reachability",
	"ContainerStatPath":            "Docker archive/cp advisories require archive API reachability",
	"ContainerExtractToDir":        "Docker archive/cp advisories require archive API reachability",
	"ContainerArchiveWithContext":  "Docker archive/cp advisories require archive API reachability",
	"PutContainerArchiveWithOpts":  "Docker archive/cp advisories require archive API reachability",
	"CopyToContainerWithContext":   "Docker archive/cp advisories require copy API reachability",
	"CopyFromContainerWithContext": "Docker archive/cp advisories require copy API reachability",
}

func TestSupervisorDockerSDKSurfaceOmitsArchiveCopyExecAndPluginAPIs(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller(0) failed")
	}
	dir := filepath.Dir(thisFile)
	violations := append(
		dockerSurfaceViolations(t, filepath.Join(dir, "dockerdriver.go")),
		dockerSurfaceViolations(t, filepath.Join(dir, "sdkadapter.go"))...,
	)
	violations = append(violations, dockerForbiddenSelectorViolations(t, dir)...)
	if len(violations) == 0 {
		return
	}
	sort.Strings(violations)
	t.Fatalf(
		"supervisor Docker SDK surface exposes methods covered by Docker archive/copy/plugin advisories; revisit govulncheck suppressions before widening it:\n%s",
		strings.Join(violations, "\n"),
	)
}

func dockerSurfaceViolations(t *testing.T, path string) []string {
	t.Helper()

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, parser.AllErrors)
	if err != nil {
		t.Fatalf("ParseFile(%q) returned error: %v", path, err)
	}

	var violations []string
	for _, decl := range file.Decls {
		switch node := decl.(type) {
		case *ast.GenDecl:
			for _, spec := range node.Specs {
				typeSpec, ok := spec.(*ast.TypeSpec)
				if !ok || typeSpec.Name == nil || typeSpec.Name.Name != "dockerAPI" {
					continue
				}
				iface, ok := typeSpec.Type.(*ast.InterfaceType)
				if !ok {
					continue
				}
				for _, method := range iface.Methods.List {
					for _, name := range method.Names {
						if reason, forbidden := forbiddenDockerSDKSurfaceMethods[name.Name]; forbidden {
							violations = append(violations, fmt.Sprintf("%s: dockerAPI.%s: %s", fset.Position(name.Pos()), name.Name, reason))
						}
					}
				}
			}
		case *ast.FuncDecl:
			if node.Recv == nil || node.Name == nil {
				continue
			}
			if !functionHasReceiver(node, "sdkAdapter") {
				continue
			}
			if reason, forbidden := forbiddenDockerSDKSurfaceMethods[node.Name.Name]; forbidden {
				violations = append(violations, fmt.Sprintf("%s: sdkAdapter.%s: %s", fset.Position(node.Name.Pos()), node.Name.Name, reason))
			}
		}
	}
	return violations
}

func dockerForbiddenSelectorViolations(t *testing.T, dir string) []string {
	t.Helper()

	files := testutil.WalkGoSourceFiles(t, []string{dir}, testutil.WalkOptions{})
	if len(files) == 0 {
		t.Fatalf("WalkGoSourceFiles(%q) returned no production Go files", dir)
	}

	fset := token.NewFileSet()
	var violations []string
	for _, path := range files {
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("ParseFile(%q) returned error: %v", path, err)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || selector.Sel == nil {
				return true
			}
			if reason, forbidden := forbiddenDockerSDKSurfaceMethods[selector.Sel.Name]; forbidden {
				violations = append(violations, fmt.Sprintf("%s: forbidden Docker SDK selector %s: %s", fset.Position(selector.Sel.Pos()), selector.Sel.Name, reason))
			}
			return true
		})
	}
	return violations
}

func functionHasReceiver(fn *ast.FuncDecl, receiverType string) bool {
	if fn == nil || fn.Recv == nil {
		return false
	}
	for _, field := range fn.Recv.List {
		switch expr := field.Type.(type) {
		case *ast.Ident:
			if expr.Name == receiverType {
				return true
			}
		case *ast.StarExpr:
			ident, ok := expr.X.(*ast.Ident)
			if ok && ident.Name == receiverType {
				return true
			}
		}
	}
	return false
}
