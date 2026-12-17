package eventbus_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// TestEveryKnownTopicHasProductionPublisher walks every Go file under
// the repository's production trees (internal/, cmd/) and asserts that
// each member of [eventbus.KnownTopics] appears as the topic argument to
// [eventbus.NewEvent], [eventbus.MustNewEvent], or [eventbus.Bus.Publish]
// at least once. The check uses go/parser + AST inspection per project
// rule 17; lexical regex scans are explicitly forbidden because the
// quoted forms ("books", `books`) and aliased imports
// (`evbus "…/eventbus"`) bypass naive string matching.
//
// New topics added to KnownTopics MUST be paired with a producer in
// production code. Pure observational topics (none today) would need a
// matching exception list here; absent that, the contract treats the
// missing publisher as a regression.
func TestEveryKnownTopicHasProductionPublisher(t *testing.T) {
	t.Parallel()

	roots := []string{
		// repoRoot is two levels above this package directory; let
		// WalkGoSourceFiles resolve the absolute paths.
		filepath.Join("..", "..", "..", "internal"),
		filepath.Join("..", "..", "..", "cmd"),
	}

	// The eventbus definition package is excluded naturally by the per-file
	// import check below (its files do not import themselves), so no directory
	// skip is needed here.
	files := testutil.WalkGoSourceFiles(t, roots, testutil.WalkOptions{IncludeTests: false})

	// publishedTopics accumulates every string literal observed as the
	// FIRST argument to a NewEvent / MustNewEvent / Bus.Publish call.
	// Bus.Publish receives an Event value whose Topic field carries the
	// topic; for that branch we look at the composite literal or call
	// chain inside the second argument. To keep the AST simple we treat
	// any matching call's eventbus.Topic* identifier or string literal
	// argument as a publish target.
	published := map[string]struct{}{}

	fset := token.NewFileSet()
	const (
		eventbusPath = "github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
	)

	// topicConstByIdent maps the package-local identifier of every
	// TopicXxx constant declared in topics.go to the constant value, so
	// AST inspection of `eventbus.TopicBooks` resolves to "books"
	// without re-parsing the constants on every file.
	topicConstByIdent := map[string]string{
		"TopicBooks":            eventbus.TopicBooks,
		"TopicLoans":            eventbus.TopicLoans,
		"TopicContacts":         eventbus.TopicContacts,
		"TopicJobs":             eventbus.TopicJobs,
		"TopicDeps":             eventbus.TopicDeps,
		"TopicSystem":           eventbus.TopicSystem,
		"TopicNotifications":    eventbus.TopicNotifications,
		"TopicConfig":           eventbus.TopicConfig,
		"TopicSchedules":        eventbus.TopicSchedules,
		"TopicCalibreLibraries": eventbus.TopicCalibreLibraries,
		"TopicEbookSync":        eventbus.TopicEbookSync,
		"TopicOTEL":             eventbus.TopicOTEL,
	}

	for _, path := range files {
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}

		// A file that does not import the eventbus package cannot name a
		// qualified eventbus.TopicXxx producer, so it is skipped. This also
		// excludes the eventbus package's own definition files (which reference
		// the constants unqualified and never import themselves) WITHOUT a
		// hard-coded directory skip — so a future eventbus SUB-package that does
		// import eventbus and legitimately produces a topic still counts.
		localNames, _, imported := testutil.ImportLocalNames(file, eventbusPath)
		if !imported {
			continue
		}

		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			ident, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}

			// Two patterns to match:
			//   1) eventbus.NewEvent(topic, …) / eventbus.MustNewEvent(topic, …)
			//   2) someBus.Publish(ctx, eventbus.MustNewEvent(topic, …))
			//      — the inner call is already covered by (1) because
			//      Inspect descends into nested call expressions.
			if _, isEventbusLocal := localNames[ident.Name]; isEventbusLocal {
				if sel.Sel.Name == "NewEvent" || sel.Sel.Name == "MustNewEvent" {
					if topic, ok := resolveTopicArg(call.Args[0], localNames, topicConstByIdent); ok {
						published[topic] = struct{}{}
					}
				}
			}
			return true
		})
	}

	missing := make([]string, 0, len(eventbus.KnownTopics))
	for _, topic := range eventbus.KnownTopics {
		if _, ok := published[topic]; !ok {
			missing = append(missing, topic)
		}
	}
	sort.Strings(missing)

	if len(missing) > 0 {
		t.Fatalf("topics in eventbus.KnownTopics with no production publisher (NewEvent/MustNewEvent call observed):\n  %s\nAdd a producer under internal/ or cmd/ for each missing topic, or remove the topic from KnownTopics if it is truly observational.", strings.Join(missing, ", "))
	}
}

// resolveTopicArg returns the topic string carried by expr when expr is
// either a string literal ("books") or a selector expression resolving
// to one of the known TopicXxx constants imported from the eventbus
// package (eventbus.TopicBooks). Returns ("", false) for shapes the
// contract test cannot statically prove.
func resolveTopicArg(expr ast.Expr, localNames map[string]struct{}, topicConsts map[string]string) (string, bool) {
	switch v := expr.(type) {
	case *ast.BasicLit:
		if v.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(v.Value)
		if err != nil {
			return "", false
		}
		return s, true
	case *ast.SelectorExpr:
		ident, ok := v.X.(*ast.Ident)
		if !ok {
			return "", false
		}
		if _, ok := localNames[ident.Name]; !ok {
			return "", false
		}
		if topic, ok := topicConsts[v.Sel.Name]; ok {
			return topic, true
		}
		return "", false
	default:
		return "", false
	}
}
