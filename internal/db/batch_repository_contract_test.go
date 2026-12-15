package db

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestBatchRepositoryReadsCrossQueryParameterChunks(t *testing.T) {
	runRepositoryContract(t, "batch", func(t *testing.T, database *DB) {
		cleanBatchRepositoryContractTables(t, database)
		t.Cleanup(func() {
			cleanBatchRepositoryContractTables(t, database)
		})

		ctx := context.Background()
		authors := NewAuthorRepository(database)
		books := NewBookRepository(database)
		tags := NewTagRepository(database)
		categories := NewCategoryRepository(database)
		metadata := NewMetadataRepository(database)
		libraries := NewLibraryRepository(database)
		sourceConfigs := NewSourceConfigRepository(database)

		totalRows := maxBatchQueryParams + 3
		authorIDs := make([]int64, 0, totalRows)
		bookIDs := make([]int64, 0, totalRows)
		tagIDs := make([]int64, 0, totalRows)
		categoryIDs := make([]int64, 0, totalRows)
		libraryIDs := make([]int64, 0, totalRows)
		for i := 0; i < totalRows; i++ {
			author := &models.Author{Name: fmt.Sprintf("Batch Contract Author %03d", i)}
			authorID, err := authors.Create(ctx, author)
			if err != nil {
				t.Fatalf("Create(author %d) returned error: %v", i, err)
			}
			authorIDs = append(authorIDs, authorID)

			book := &models.Book{Title: fmt.Sprintf("Batch Contract Book %03d", i), Source: "manual"}
			bookID, err := books.Create(ctx, book)
			if err != nil {
				t.Fatalf("Create(book %d) returned error: %v", i, err)
			}
			bookIDs = append(bookIDs, bookID)

			tag := &models.Tag{Name: fmt.Sprintf("Batch Contract Tag %03d", i)}
			tagID, err := tags.Create(ctx, tag)
			if err != nil {
				t.Fatalf("Create(tag %d) returned error: %v", i, err)
			}
			tagIDs = append(tagIDs, tagID)

			category := &models.Category{Name: fmt.Sprintf("Batch Contract Category %03d", i), Slug: fmt.Sprintf("batch-contract-category-%03d", i)}
			categoryID, err := categories.Create(ctx, category)
			if err != nil {
				t.Fatalf("Create(category %d) returned error: %v", i, err)
			}
			categoryIDs = append(categoryIDs, categoryID)

			library := &models.Library{Name: fmt.Sprintf("Batch Contract Library %03d", i)}
			if _, err := libraries.Create(ctx, library); err != nil {
				t.Fatalf("Create(library %d) returned error: %v", i, err)
			}
			libraryIDs = append(libraryIDs, library.ID)
		}
		firstConfig := &models.SourceConfig{
			LibraryID: libraryIDs[0],
			SourceID:  "batch.contract.source",
			Label:     "Zulu",
		}
		if err := sourceConfigs.Create(ctx, firstConfig); err != nil {
			t.Fatalf("Create(source config first) returned error: %v", err)
		}
		lastConfig := &models.SourceConfig{
			LibraryID: libraryIDs[len(libraryIDs)-1],
			SourceID:  firstConfig.SourceID,
			Label:     "Alpha",
		}
		if err := sourceConfigs.Create(ctx, lastConfig); err != nil {
			t.Fatalf("Create(source config last) returned error: %v", err)
		}
		if err := books.SetBookAuthors(ctx, bookIDs[0], []int64{authorIDs[0]}); err != nil {
			t.Fatalf("SetBookAuthors(first) returned error: %v", err)
		}
		if err := books.SetBookAuthors(ctx, bookIDs[len(bookIDs)-1], []int64{authorIDs[len(authorIDs)-1]}); err != nil {
			t.Fatalf("SetBookAuthors(last) returned error: %v", err)
		}
		if err := books.SetBookTags(ctx, bookIDs[0], []int64{tagIDs[0]}); err != nil {
			t.Fatalf("SetBookTags(first) returned error: %v", err)
		}
		if err := books.SetBookTags(ctx, bookIDs[len(bookIDs)-1], []int64{tagIDs[len(tagIDs)-1]}); err != nil {
			t.Fatalf("SetBookTags(last) returned error: %v", err)
		}
		if err := books.SetBookCategories(ctx, bookIDs[0], []int64{categoryIDs[0]}); err != nil {
			t.Fatalf("SetBookCategories(first) returned error: %v", err)
		}
		if err := books.SetBookCategories(ctx, bookIDs[len(bookIDs)-1], []int64{categoryIDs[len(categoryIDs)-1]}); err != nil {
			t.Fatalf("SetBookCategories(last) returned error: %v", err)
		}
		firstIdent := &models.Identifier{BookID: bookIDs[0], Type: "custom", Value: "batch-contract-first"}
		if _, err := metadata.CreateIdentifier(ctx, firstIdent); err != nil {
			t.Fatalf("CreateIdentifier(first) returned error: %v", err)
		}
		lastIdent := &models.Identifier{BookID: bookIDs[len(bookIDs)-1], Type: "custom", Value: "batch-contract-last"}
		if _, err := metadata.CreateIdentifier(ctx, lastIdent); err != nil {
			t.Fatalf("CreateIdentifier(last) returned error: %v", err)
		}

		queriedAuthors, err := authors.ListByIDs(ctx, append([]int64{authorIDs[len(authorIDs)-1]}, authorIDs...))
		if err != nil {
			t.Fatalf("ListByIDs(cross-chunk authors) returned error: %v", err)
		}
		if len(queriedAuthors) != totalRows {
			t.Fatalf("ListByIDs(cross-chunk authors) len = %d, want %d", len(queriedAuthors), totalRows)
		}
		if queriedAuthors[0].ID != authorIDs[0] || queriedAuthors[len(queriedAuthors)-1].ID != authorIDs[len(authorIDs)-1] {
			t.Fatalf("ListByIDs(cross-chunk authors) boundary ids = [%d, %d], want [%d, %d]",
				queriedAuthors[0].ID, queriedAuthors[len(queriedAuthors)-1].ID, authorIDs[0], authorIDs[len(authorIDs)-1])
		}

		queriedTags, err := tags.ListByIDs(ctx, append([]int64{tagIDs[len(tagIDs)-1]}, tagIDs...))
		if err != nil {
			t.Fatalf("ListByIDs(cross-chunk tags) returned error: %v", err)
		}
		if len(queriedTags) != totalRows {
			t.Fatalf("ListByIDs(cross-chunk tags) len = %d, want %d", len(queriedTags), totalRows)
		}
		if queriedTags[0].ID != tagIDs[0] || queriedTags[len(queriedTags)-1].ID != tagIDs[len(tagIDs)-1] {
			t.Fatalf("ListByIDs(cross-chunk tags) boundary ids = [%d, %d], want [%d, %d]",
				queriedTags[0].ID, queriedTags[len(queriedTags)-1].ID, tagIDs[0], tagIDs[len(tagIDs)-1])
		}

		queriedCategories, err := categories.ListByIDs(ctx, append([]int64{categoryIDs[len(categoryIDs)-1]}, categoryIDs...))
		if err != nil {
			t.Fatalf("ListByIDs(cross-chunk categories) returned error: %v", err)
		}
		if len(queriedCategories) != totalRows {
			t.Fatalf("ListByIDs(cross-chunk categories) len = %d, want %d", len(queriedCategories), totalRows)
		}
		if queriedCategories[0].ID != categoryIDs[0] || queriedCategories[len(queriedCategories)-1].ID != categoryIDs[len(categoryIDs)-1] {
			t.Fatalf("ListByIDs(cross-chunk categories) boundary ids = [%d, %d], want [%d, %d]",
				queriedCategories[0].ID, queriedCategories[len(queriedCategories)-1].ID, categoryIDs[0], categoryIDs[len(categoryIDs)-1])
		}

		authorsByBook, err := books.GetBookAuthorsByBookIDs(ctx, append([]int64{bookIDs[len(bookIDs)-1]}, bookIDs...))
		if err != nil {
			t.Fatalf("GetBookAuthorsByBookIDs(cross-chunk books) returned error: %v", err)
		}
		if len(authorsByBook) != totalRows {
			t.Fatalf("GetBookAuthorsByBookIDs(cross-chunk books) map len = %d, want %d", len(authorsByBook), totalRows)
		}
		if got := authorsByBook[bookIDs[0]]; len(got) != 1 || got[0].AuthorID != authorIDs[0] {
			t.Fatalf("GetBookAuthorsByBookIDs(first) = %v, want author %d", got, authorIDs[0])
		}
		if got := authorsByBook[bookIDs[len(bookIDs)-1]]; len(got) != 1 || got[0].AuthorID != authorIDs[len(authorIDs)-1] {
			t.Fatalf("GetBookAuthorsByBookIDs(last) = %v, want author %d", got, authorIDs[len(authorIDs)-1])
		}
		if got := authorsByBook[bookIDs[1]]; len(got) != 0 {
			t.Fatalf("GetBookAuthorsByBookIDs(unlinked middle) = %v, want empty", got)
		}

		tagsByBook, err := books.GetBookTagsByBookIDs(ctx, append([]int64{bookIDs[len(bookIDs)-1]}, bookIDs...))
		if err != nil {
			t.Fatalf("GetBookTagsByBookIDs(cross-chunk books) returned error: %v", err)
		}
		if len(tagsByBook) != totalRows {
			t.Fatalf("GetBookTagsByBookIDs(cross-chunk books) map len = %d, want %d", len(tagsByBook), totalRows)
		}
		if got := tagsByBook[bookIDs[0]]; len(got) != 1 || got[0] != tagIDs[0] {
			t.Fatalf("GetBookTagsByBookIDs(first) = %v, want [%d]", got, tagIDs[0])
		}
		if got := tagsByBook[bookIDs[len(bookIDs)-1]]; len(got) != 1 || got[0] != tagIDs[len(tagIDs)-1] {
			t.Fatalf("GetBookTagsByBookIDs(last) = %v, want [%d]", got, tagIDs[len(tagIDs)-1])
		}
		if got := tagsByBook[bookIDs[1]]; len(got) != 0 {
			t.Fatalf("GetBookTagsByBookIDs(unlinked middle) = %v, want empty", got)
		}

		categoriesByBook, err := books.GetBookCategoriesByBookIDs(ctx, append([]int64{bookIDs[len(bookIDs)-1]}, bookIDs...))
		if err != nil {
			t.Fatalf("GetBookCategoriesByBookIDs(cross-chunk books) returned error: %v", err)
		}
		if len(categoriesByBook) != totalRows {
			t.Fatalf("GetBookCategoriesByBookIDs(cross-chunk books) map len = %d, want %d", len(categoriesByBook), totalRows)
		}
		if got := categoriesByBook[bookIDs[0]]; len(got) != 1 || got[0] != categoryIDs[0] {
			t.Fatalf("GetBookCategoriesByBookIDs(first) = %v, want [%d]", got, categoryIDs[0])
		}
		if got := categoriesByBook[bookIDs[len(bookIDs)-1]]; len(got) != 1 || got[0] != categoryIDs[len(categoryIDs)-1] {
			t.Fatalf("GetBookCategoriesByBookIDs(last) = %v, want [%d]", got, categoryIDs[len(categoryIDs)-1])
		}
		if got := categoriesByBook[bookIDs[1]]; len(got) != 0 {
			t.Fatalf("GetBookCategoriesByBookIDs(unlinked middle) = %v, want empty", got)
		}

		identifiersByBook, err := metadata.GetIdentifiersByBookIDs(ctx, append([]int64{bookIDs[len(bookIDs)-1]}, bookIDs...))
		if err != nil {
			t.Fatalf("GetIdentifiersByBookIDs(cross-chunk books) returned error: %v", err)
		}
		if len(identifiersByBook) != totalRows {
			t.Fatalf("GetIdentifiersByBookIDs(cross-chunk books) map len = %d, want %d", len(identifiersByBook), totalRows)
		}
		if got := identifiersByBook[bookIDs[0]]; len(got) != 1 || got[0].ID != firstIdent.ID {
			t.Fatalf("GetIdentifiersByBookIDs(first) = %v, want identifier %d", got, firstIdent.ID)
		}
		if got := identifiersByBook[bookIDs[len(bookIDs)-1]]; len(got) != 1 || got[0].ID != lastIdent.ID {
			t.Fatalf("GetIdentifiersByBookIDs(last) = %v, want identifier %d", got, lastIdent.ID)
		}
		if got := identifiersByBook[bookIDs[1]]; len(got) != 0 {
			t.Fatalf("GetIdentifiersByBookIDs(unlinked middle) = %v, want empty", got)
		}

		queriedSourceConfigs, err := sourceConfigs.ListByLibraryIDs(ctx, append([]int64{libraryIDs[len(libraryIDs)-1]}, libraryIDs...))
		if err != nil {
			t.Fatalf("ListByLibraryIDs(cross-chunk libraries) returned error: %v", err)
		}
		if len(queriedSourceConfigs) != 2 {
			t.Fatalf("ListByLibraryIDs(cross-chunk libraries) len = %d, want 2 (rows=%+v)", len(queriedSourceConfigs), queriedSourceConfigs)
		}
		if queriedSourceConfigs[0].ID != lastConfig.ID || queriedSourceConfigs[1].ID != firstConfig.ID {
			t.Fatalf("ListByLibraryIDs(cross-chunk libraries) ids = [%d, %d], want [%d, %d] sorted by source_id, label, library_id, id",
				queriedSourceConfigs[0].ID, queriedSourceConfigs[1].ID, lastConfig.ID, firstConfig.ID)
		}

		enrichmentIDs, err := books.ListBookIDsForEnrichmentFilter(ctx, models.EnrichmentFilter{
			BookIDs: append([]int64{bookIDs[len(bookIDs)-1]}, bookIDs...),
		}, models.DefaultLibraryID)
		if err != nil {
			t.Fatalf("ListBookIDsForEnrichmentFilter(cross-chunk explicit ids) returned error: %v", err)
		}
		if len(enrichmentIDs) != totalRows {
			t.Fatalf("ListBookIDsForEnrichmentFilter(cross-chunk explicit ids) len = %d, want %d", len(enrichmentIDs), totalRows)
		}
		if enrichmentIDs[0] != bookIDs[0] || enrichmentIDs[len(enrichmentIDs)-1] != bookIDs[len(bookIDs)-1] {
			t.Fatalf("ListBookIDsForEnrichmentFilter(cross-chunk explicit ids) boundary ids = [%d, %d], want [%d, %d]",
				enrichmentIDs[0], enrichmentIDs[len(enrichmentIDs)-1], bookIDs[0], bookIDs[len(bookIDs)-1])
		}
	})
}

func TestBatchRepositoryMethodsUseSharedBatchHelper(t *testing.T) {
	t.Parallel()

	expectations := []struct {
		file         string
		receiverType string
		method       string
	}{
		{file: "authors.go", receiverType: "AuthorRepository", method: "ListByIDs"},
		{file: "tags.go", receiverType: "TagRepository", method: "ListByIDs"},
		{file: "categories.go", receiverType: "CategoryRepository", method: "ListByIDs"},
		{file: "books.go", receiverType: "BookRepository", method: "GetBookAuthorsByBookIDs"},
		{file: "books.go", receiverType: "BookRepository", method: "GetBookCategoriesByBookIDs"},
		{file: "books.go", receiverType: "BookRepository", method: "GetBookTagsByBookIDs"},
		{file: "books_enrichment_filter.go", receiverType: "BookRepository", method: "ListBookIDsForEnrichmentFilter"},
		{file: "metadata.go", receiverType: "MetadataRepository", method: "GetIdentifiersByBookIDs"},
		{file: "source_configs.go", receiverType: "SourceConfigRepository", method: "ListByLibraryIDs"},
	}

	fset := token.NewFileSet()
	parsed := make(map[string]*ast.File)
	var violations []string
	for _, expectation := range expectations {
		path := filepath.Join(dbRepositoryRoot(t), "internal", "db", expectation.file)
		file := parsed[path]
		if file == nil {
			parsedFile, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatalf("ParseFile(%q): %v", path, err)
			}
			file = parsedFile
			parsed[path] = file
		}
		fn := findRepositoryMethod(file, expectation.receiverType, expectation.method)
		if fn == nil {
			violations = append(violations, fmt.Sprintf("%s: missing %s.%s", expectation.file, expectation.receiverType, expectation.method))
			continue
		}
		if !functionUsesInt64BatchQuery(fn.Body) {
			pos := fset.Position(fn.Pos())
			violations = append(violations, fmt.Sprintf("%s: %s.%s must call forEachInt64Batch and use int64InClauseArgs(batch) placeholders/args in QueryContext", pos, expectation.receiverType, expectation.method))
		}
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf("batch repository methods must use the shared query-parameter chunking helper:\n%s", strings.Join(violations, "\n"))
	}
}

func TestBatchRepositoryBatchHelperASTRequiresQueryContextPlaceholdersAndArgs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		body string
		want bool
	}{
		{
			name: "uses returned placeholders and args",
			body: `
				_ = forEachInt64Batch(ids, func(batch []int64) error {
					placeholders, args := int64InClauseArgs(batch)
					query := "SELECT id FROM books WHERE id IN (" + placeholders + ")"
					rows, err := reader.QueryContext(ctx, query, args...)
					_, _ = rows, err
					return nil
				})
			`,
			want: true,
		},
		{
			name: "dead placeholders do not satisfy query use",
			body: `
				_ = forEachInt64Batch(ids, func(batch []int64) error {
					placeholders, args := int64InClauseArgs(batch)
					_ = placeholders
					query := "SELECT id FROM books"
					rows, err := reader.QueryContext(ctx, query, args...)
					_, _ = rows, err
					return nil
				})
			`,
			want: false,
		},
		{
			name: "dead args do not satisfy variadic use",
			body: `
				_ = forEachInt64Batch(ids, func(batch []int64) error {
					placeholders, args := int64InClauseArgs(batch)
					_ = args
					query := "SELECT id FROM books WHERE id IN (" + placeholders + ")"
					otherArgs := []any{}
					rows, err := reader.QueryContext(ctx, query, otherArgs...)
					_, _ = rows, err
					return nil
				})
			`,
			want: false,
		},
		{
			name: "reassigned query does not satisfy query use",
			body: `
				_ = forEachInt64Batch(ids, func(batch []int64) error {
					placeholders, args := int64InClauseArgs(batch)
					query := "SELECT id FROM books WHERE id IN (" + placeholders + ")"
					query = "SELECT id FROM books"
					rows, err := reader.QueryContext(ctx, query, args...)
					_, _ = rows, err
					return nil
				})
			`,
			want: false,
		},
		{
			name: "reassigned args do not satisfy variadic use",
			body: `
				_ = forEachInt64Batch(ids, func(batch []int64) error {
					placeholders, args := int64InClauseArgs(batch)
					query := "SELECT id FROM books WHERE id IN (" + placeholders + ")"
					args = []any{}
					rows, err := reader.QueryContext(ctx, query, args...)
					_, _ = rows, err
					return nil
				})
			`,
			want: false,
		},
		{
			name: "nested query shadow does not satisfy query use",
			body: `
				_ = forEachInt64Batch(ids, func(batch []int64) error {
					placeholders, args := int64InClauseArgs(batch)
					query := "SELECT id FROM books WHERE id IN (" + placeholders + ")"
					if true {
						query := "SELECT id FROM books"
						rows, err := reader.QueryContext(ctx, query, args...)
						_, _ = rows, err
					}
					return nil
				})
			`,
			want: false,
		},
		{
			name: "nested args shadow does not satisfy variadic use",
			body: `
				_ = forEachInt64Batch(ids, func(batch []int64) error {
					placeholders, args := int64InClauseArgs(batch)
					query := "SELECT id FROM books WHERE id IN (" + placeholders + ")"
					if true {
						args := []any{}
						rows, err := reader.QueryContext(ctx, query, args...)
						_, _ = rows, err
					}
					return nil
				})
			`,
			want: false,
		},
		{
			name: "mutated args do not satisfy variadic use",
			body: `
				_ = forEachInt64Batch(ids, func(batch []int64) error {
					placeholders, args := int64InClauseArgs(batch)
					query := "SELECT id FROM books WHERE id IN (" + placeholders + ")"
					args[0] = 1
					rows, err := reader.QueryContext(ctx, query, args...)
					_, _ = rows, err
					return nil
				})
			`,
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			body := parseBatchHelperASTSnippet(t, tt.body)
			if got := functionUsesInt64BatchQuery(body); got != tt.want {
				t.Fatalf("functionUsesInt64BatchQuery() = %v, want %v", got, tt.want)
			}
		})
	}
}

func parseBatchHelperASTSnippet(t *testing.T, body string) *ast.BlockStmt {
	t.Helper()

	file, err := parser.ParseFile(token.NewFileSet(), "batch_helper_snippet.go", "package db\nfunc sample() {\n"+body+"\n}", 0)
	if err != nil {
		t.Fatalf("ParseFile(batch helper snippet): %v", err)
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if ok && fn.Name.Name == "sample" {
			return fn.Body
		}
	}
	t.Fatal("sample function not found in batch helper snippet")
	return nil
}

func functionUsesInt64BatchQuery(body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(node ast.Node) bool {
		if found {
			return false
		}
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		ident, ok := call.Fun.(*ast.Ident)
		if !ok || ident.Name != "forEachInt64Batch" || len(call.Args) < 2 {
			return true
		}
		callback, ok := call.Args[1].(*ast.FuncLit)
		if !ok || callback.Type.Params == nil || len(callback.Type.Params.List) == 0 || len(callback.Type.Params.List[0].Names) == 0 {
			return true
		}
		batchParam := callback.Type.Params.List[0].Names[0].Name
		found = callbackUsesInt64BatchQuery(callback.Body, batchParam)
		return !found
	})
	return found
}

func callbackUsesInt64BatchQuery(body *ast.BlockStmt, batchParam string) bool {
	var (
		placeholderName  string
		argsName         string
		helperSeen       bool
		placeholdersLive bool
		argsLive         bool
		queryNames       = map[string]bool{}
	)

	for _, stmt := range body.List {
		if helperSeen && statementHasValidBatchQueryContext(stmt, placeholderName, placeholdersLive, queryNames, argsName, argsLive) {
			return true
		}
		assign, ok := stmt.(*ast.AssignStmt)
		if !ok {
			continue
		}
		if nextPlaceholderName, nextArgsName, ok := int64InClauseArgsOutputNames(assign, batchParam); ok {
			placeholderName = nextPlaceholderName
			argsName = nextArgsName
			helperSeen = true
			placeholdersLive = true
			argsLive = true
			continue
		}
		if !helperSeen {
			continue
		}
		updateBatchQueryAssignmentState(assign, placeholderName, &placeholdersLive, queryNames, argsName, &argsLive)
	}
	return false
}

func int64InClauseArgsOutputNames(assign *ast.AssignStmt, batchParam string) (string, string, bool) {
	if len(assign.Lhs) < 2 || len(assign.Rhs) != 1 {
		return "", "", false
	}
	call, ok := assign.Rhs[0].(*ast.CallExpr)
	if !ok || !callIdentWithIdentArg(call, "int64InClauseArgs", batchParam) {
		return "", "", false
	}
	placeholderIdent, ok := assign.Lhs[0].(*ast.Ident)
	if !ok || placeholderIdent.Name == "_" {
		return "", "", false
	}
	argsIdent, ok := assign.Lhs[1].(*ast.Ident)
	if !ok || argsIdent.Name == "_" {
		return "", "", false
	}
	return placeholderIdent.Name, argsIdent.Name, true
}

func updateBatchQueryAssignmentState(assign *ast.AssignStmt, placeholderName string, placeholdersLive *bool, queryNames map[string]bool, argsName string, argsLive *bool) {
	for i, lhs := range assign.Lhs {
		lhsIdent, ok := lhs.(*ast.Ident)
		if !ok {
			if exprContainsIdent(lhs, placeholderName) {
				*placeholdersLive = false
			}
			if exprContainsIdent(lhs, argsName) {
				*argsLive = false
			}
			continue
		}
		if lhsIdent.Name == "_" {
			continue
		}
		if lhsIdent.Name == placeholderName {
			*placeholdersLive = false
		}
		if lhsIdent.Name == argsName {
			*argsLive = false
		}
		validQuery := false
		if i < len(assign.Rhs) {
			validQuery = exprUsesLiveBatchPlaceholders(assign.Rhs[i], placeholderName, *placeholdersLive, queryNames)
		} else if len(assign.Rhs) == 1 {
			validQuery = exprUsesLiveBatchPlaceholders(assign.Rhs[0], placeholderName, *placeholdersLive, queryNames)
		}
		queryNames[lhsIdent.Name] = validQuery
	}
}

func callIdentWithIdentArg(call *ast.CallExpr, name, argName string) bool {
	ident, ok := call.Fun.(*ast.Ident)
	if !ok || ident.Name != name || len(call.Args) == 0 {
		return false
	}
	arg, ok := call.Args[0].(*ast.Ident)
	return ok && arg.Name == argName
}

func statementHasValidBatchQueryContext(stmt ast.Stmt, placeholderName string, placeholdersLive bool, queryNames map[string]bool, argsName string, argsLive bool) bool {
	call, ok := topLevelQueryContextCall(stmt)
	if !ok {
		return false
	}
	if len(call.Args) < 2 || !exprUsesLiveBatchPlaceholders(call.Args[1], placeholderName, placeholdersLive, queryNames) {
		return false
	}
	if !argsLive || !call.Ellipsis.IsValid() || len(call.Args) == 0 {
		return false
	}
	ident, ok := call.Args[len(call.Args)-1].(*ast.Ident)
	return ok && ident.Name == argsName
}

func topLevelQueryContextCall(stmt ast.Stmt) (*ast.CallExpr, bool) {
	switch stmt := stmt.(type) {
	case *ast.AssignStmt:
		for _, rhs := range stmt.Rhs {
			call, ok := rhs.(*ast.CallExpr)
			if ok && isQueryContextCall(call) {
				return call, true
			}
		}
	case *ast.ExprStmt:
		call, ok := stmt.X.(*ast.CallExpr)
		if ok && isQueryContextCall(call) {
			return call, true
		}
	}
	return nil, false
}

func exprUsesLiveBatchPlaceholders(expr ast.Expr, placeholderName string, placeholdersLive bool, queryNames map[string]bool) bool {
	if placeholdersLive && exprContainsIdent(expr, placeholderName) {
		return true
	}
	found := false
	ast.Inspect(expr, func(node ast.Node) bool {
		if found {
			return false
		}
		ident, ok := node.(*ast.Ident)
		found = ok && queryNames[ident.Name]
		return !found
	})
	return found
}

func exprContainsIdent(expr ast.Expr, name string) bool {
	found := false
	ast.Inspect(expr, func(node ast.Node) bool {
		if found {
			return false
		}
		ident, ok := node.(*ast.Ident)
		found = ok && ident.Name == name
		return !found
	})
	return found
}

func isQueryContextCall(call *ast.CallExpr) bool {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	return ok && selector.Sel.Name == "QueryContext"
}

func cleanBatchRepositoryContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, "batch", "")
	ctx := context.Background()
	for _, query := range []string{
		"DELETE FROM source_configs WHERE source_id = ?",
		"DELETE FROM book_tags WHERE book_id IN (SELECT id FROM books WHERE title LIKE ?)",
		"DELETE FROM book_categories WHERE book_id IN (SELECT id FROM books WHERE title LIKE ?)",
		"DELETE FROM book_authors WHERE book_id IN (SELECT id FROM books WHERE title LIKE ?)",
		"DELETE FROM identifiers WHERE book_id IN (SELECT id FROM books WHERE title LIKE ?)",
		"DELETE FROM books WHERE title LIKE ?",
		"DELETE FROM libraries WHERE name LIKE ?",
		"DELETE FROM categories WHERE name LIKE ?",
		"DELETE FROM tags WHERE name LIKE ?",
		"DELETE FROM authors WHERE name LIKE ?",
	} {
		rewrite := database.Dialect().RewritePlaceholders(query)
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; contract patterns are still bound as parameters
		if _, err := database.Writer().ExecContext(ctx, rewrite, batchRepositoryCleanupArg(query)); err != nil {
			t.Fatalf("cleaning batch repository contract table with %q: %v", rewrite, err)
		}
	}
}

func batchRepositoryCleanupArg(query string) string {
	if strings.Contains(query, "source_configs") {
		return "batch.contract.source"
	}
	return "Batch Contract%"
}
