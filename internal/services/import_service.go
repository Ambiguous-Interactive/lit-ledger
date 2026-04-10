package services

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
)

// ImportService handles import/export operations for library data.
type ImportService struct {
	importRepo   *db.ImportHistoryRepository
	bookRepo     *db.BookRepository
	authorRepo   *db.AuthorRepository
	tagRepo      *db.TagRepository
	categoryRepo *db.CategoryRepository
	metadataRepo *db.MetadataRepository
}

// NewImportService returns an ImportService backed by the given repositories.
func NewImportService(
	importRepo *db.ImportHistoryRepository,
	bookRepo *db.BookRepository,
	authorRepo *db.AuthorRepository,
	tagRepo *db.TagRepository,
	categoryRepo *db.CategoryRepository,
	metadataRepo *db.MetadataRepository,
) *ImportService {
	return &ImportService{
		importRepo:   importRepo,
		bookRepo:     bookRepo,
		authorRepo:   authorRepo,
		tagRepo:      tagRepo,
		categoryRepo: categoryRepo,
		metadataRepo: metadataRepo,
	}
}

// exportData is the JSON structure for full library exports.
type exportData struct {
	ExportedAt string            `json:"exportedAt"`
	Books      []exportBook      `json:"books"`
	Authors    []models.Author   `json:"authors"`
	Tags       []models.Tag      `json:"tags"`
	Categories []models.Category `json:"categories"`
}

// exportBook is a book with its relationship IDs and identifiers included for export.
type exportBook struct {
	models.Book
	AuthorIDs   []int64             `json:"authorIds,omitempty"`
	TagIDs      []int64             `json:"tagIds,omitempty"`
	CategoryIDs []int64             `json:"categoryIds,omitempty"`
	Identifiers []models.Identifier `json:"identifiers,omitempty"`
}

// ImportCSV imports books from a CSV file with the given column mapping.
func (s *ImportService) ImportCSV(ctx context.Context, filename string, reader io.Reader, columnMapping map[string]string) (*models.ImportHistory, error) {
	if columnMapping == nil {
		return nil, &ValidationError{Field: "mapping", Message: "column mapping is required"}
	}

	// Validate that the mapping includes a "title" column.
	hasTitle := false
	for _, field := range columnMapping {
		if field == "title" {
			hasTitle = true
			break
		}
	}
	if !hasTitle {
		return nil, &ValidationError{Field: "mapping", Message: "mapping must include a 'title' column"}
	}

	hist := s.newImportRecord("csv", filename)
	if _, err := s.importRepo.Create(ctx, hist); err != nil {
		return nil, fmt.Errorf("creating import history: %w", err)
	}

	csvReader := csv.NewReader(reader)
	csvReader.LazyQuotes = true
	csvReader.TrimLeadingSpace = true

	headers, err := csvReader.Read()
	if err != nil {
		return s.failImport(ctx, hist, fmt.Sprintf("reading CSV headers: %v", err))
	}

	// Build a map from column index to internal field name.
	colMap := make(map[int]string)
	for i, header := range headers {
		header = strings.TrimSpace(header)
		if field, ok := columnMapping[header]; ok {
			colMap[i] = field
		}
	}

	var importErrors []string
	var count int
	var rowNum int

	// Caches to avoid repeated DB lookups for authors and tags.
	authorCache := make(map[string]int64)
	tagCache := make(map[string]int64)

	for {
		row, err := csvReader.Read()
		if err == io.EOF {
			break
		}
		rowNum++
		if err != nil {
			importErrors = append(importErrors, fmt.Sprintf("row %d: %v", rowNum+1, err))
			continue
		}

		if rowErr := s.importCSVRow(ctx, row, colMap, authorCache, tagCache); rowErr != nil {
			importErrors = append(importErrors, fmt.Sprintf("row %d: %v", rowNum+1, rowErr))
		} else {
			count++
		}
	}

	return s.completeImport(ctx, hist, count, importErrors)
}

// ImportLibraryThingTSV imports books from a LibraryThing TSV export.
func (s *ImportService) ImportLibraryThingTSV(ctx context.Context, filename string, reader io.Reader) (*models.ImportHistory, error) {
	hist := s.newImportRecord("librarything", filename)
	if _, err := s.importRepo.Create(ctx, hist); err != nil {
		return nil, fmt.Errorf("creating import history: %w", err)
	}

	tsvReader := csv.NewReader(reader)
	tsvReader.Comma = '\t'
	tsvReader.LazyQuotes = true
	tsvReader.TrimLeadingSpace = true
	tsvReader.FieldsPerRecord = -1 // LibraryThing exports may have variable field counts.

	headers, err := tsvReader.Read()
	if err != nil {
		return s.failImport(ctx, hist, fmt.Sprintf("reading TSV headers: %v", err))
	}

	// Build a header index map.
	headerIdx := make(map[string]int)
	for i, h := range headers {
		headerIdx[strings.TrimSpace(h)] = i
	}

	var importErrors []string
	var count int
	var rowNum int

	// Caches to avoid repeated DB lookups for authors and tags.
	authorCache := make(map[string]int64)
	tagCache := make(map[string]int64)

	for {
		row, err := tsvReader.Read()
		if err == io.EOF {
			break
		}
		rowNum++
		if err != nil {
			importErrors = append(importErrors, fmt.Sprintf("row %d: %v", rowNum+1, err))
			continue
		}

		if rowErr := s.importLibraryThingRow(ctx, row, headerIdx, authorCache, tagCache); rowErr != nil {
			importErrors = append(importErrors, fmt.Sprintf("row %d: %v", rowNum+1, rowErr))
		} else {
			count++
		}
	}

	return s.completeImport(ctx, hist, count, importErrors)
}

// ImportJSON imports library data from the native JSON export format.
func (s *ImportService) ImportJSON(ctx context.Context, filename string, reader io.Reader) (*models.ImportHistory, error) {
	hist := s.newImportRecord("json", filename)
	if _, err := s.importRepo.Create(ctx, hist); err != nil {
		return nil, fmt.Errorf("creating import history: %w", err)
	}

	// Limit decoded data size to 100 MiB + 1 byte to detect overflow.
	limitedReader := io.LimitReader(reader, 100*1024*1024+1)

	var data exportData
	if err := json.NewDecoder(limitedReader).Decode(&data); err != nil {
		return s.failImport(ctx, hist, fmt.Sprintf("decoding JSON: %v", err))
	}

	var importErrors []string
	var count int

	// Build ID maps for remapping relationships.
	authorIDMap := make(map[int64]int64) // old ID -> new ID
	tagIDMap := make(map[int64]int64)
	categoryIDMap := make(map[int64]int64)

	// Import authors.
	for _, author := range data.Authors {
		oldID := author.ID
		author.ID = 0
		newID, err := s.authorRepo.Create(ctx, &author)
		if err != nil {
			importErrors = append(importErrors, fmt.Sprintf("author %q: %v", author.Name, err))
			continue
		}
		authorIDMap[oldID] = newID
	}

	// Import tags.
	for _, tag := range data.Tags {
		oldID := tag.ID
		tag.ID = 0
		newID, err := s.tagRepo.Create(ctx, &tag)
		if err != nil {
			importErrors = append(importErrors, fmt.Sprintf("tag %q: %v", tag.Name, err))
			continue
		}
		tagIDMap[oldID] = newID
	}

	// Import categories in two passes: first create all with nil ParentID,
	// then remap parent IDs for categories that had one.
	type categoryParent struct {
		oldID       int64
		oldParentID int64
	}
	parentRemaps := make([]categoryParent, 0, len(data.Categories))

	for _, category := range data.Categories {
		oldID := category.ID
		origParentID := category.ParentID
		category.ID = 0
		category.ParentID = nil
		newID, err := s.categoryRepo.Create(ctx, &category)
		if err != nil {
			importErrors = append(importErrors, fmt.Sprintf("category %q: %v", category.Name, err))
			continue
		}
		categoryIDMap[oldID] = newID
		if origParentID != nil {
			parentRemaps = append(parentRemaps, categoryParent{oldID: oldID, oldParentID: *origParentID})
		}
	}

	// Second pass: remap category parent IDs.
	for _, remap := range parentRemaps {
		newParentID, ok := categoryIDMap[remap.oldParentID]
		if !ok {
			importErrors = append(importErrors, fmt.Sprintf("category (old ID %d): parent ID %d not found in map", remap.oldID, remap.oldParentID))
			continue
		}
		newCatID, ok := categoryIDMap[remap.oldID]
		if !ok {
			continue
		}
		if err := s.categoryRepo.UpdateParentID(ctx, newCatID, &newParentID); err != nil {
			importErrors = append(importErrors, fmt.Sprintf("category (new ID %d): updating parent: %v", newCatID, err))
		}
	}

	// Import books with relationships.
	for _, eb := range data.Books {
		book := eb.Book
		book.ID = 0
		bookID, err := s.bookRepo.Create(ctx, &book)
		if err != nil {
			importErrors = append(importErrors, fmt.Sprintf("book %q: %v", book.Title, err))
			continue
		}

		// Remap and set author relationships.
		authorIDs := make([]int64, 0, len(eb.AuthorIDs))
		for _, oldID := range eb.AuthorIDs {
			if newID, ok := authorIDMap[oldID]; ok {
				authorIDs = append(authorIDs, newID)
			}
		}
		if len(authorIDs) > 0 {
			if err := s.bookRepo.SetBookAuthors(ctx, bookID, authorIDs); err != nil {
				importErrors = append(importErrors, fmt.Sprintf("book %q authors: %v", book.Title, err))
			}
		}

		// Remap and set tag relationships.
		tagIDs := make([]int64, 0, len(eb.TagIDs))
		for _, oldID := range eb.TagIDs {
			if newID, ok := tagIDMap[oldID]; ok {
				tagIDs = append(tagIDs, newID)
			}
		}
		if len(tagIDs) > 0 {
			if err := s.bookRepo.SetBookTags(ctx, bookID, tagIDs); err != nil {
				importErrors = append(importErrors, fmt.Sprintf("book %q tags: %v", book.Title, err))
			}
		}

		// Remap and set category relationships.
		categoryIDs := make([]int64, 0, len(eb.CategoryIDs))
		for _, oldID := range eb.CategoryIDs {
			if newID, ok := categoryIDMap[oldID]; ok {
				categoryIDs = append(categoryIDs, newID)
			}
		}
		if len(categoryIDs) > 0 {
			if err := s.bookRepo.SetBookCategories(ctx, bookID, categoryIDs); err != nil {
				importErrors = append(importErrors, fmt.Sprintf("book %q categories: %v", book.Title, err))
			}
		}

		// Re-create identifiers with remapped book ID.
		for _, ident := range eb.Identifiers {
			ident.ID = 0
			ident.BookID = bookID
			if _, err := s.metadataRepo.CreateIdentifier(ctx, &ident); err != nil {
				importErrors = append(importErrors, fmt.Sprintf("book %q identifier %s: %v", book.Title, ident.Value, err))
			}
		}

		count++
	}

	return s.completeImport(ctx, hist, count, importErrors)
}

// ExportJSON exports the full library as JSON to the given writer.
func (s *ImportService) ExportJSON(ctx context.Context, writer io.Writer) error {
	data := exportData{
		ExportedAt: models.Now().Time.Format("2006-01-02T15:04:05Z07:00"),
	}

	// Fetch all books (paginate through all).
	offset := 0
	const pageSize = 500
	for {
		books, total, err := s.bookRepo.List(ctx, pageSize, offset, db.BookFilter{})
		if err != nil {
			return fmt.Errorf("listing books: %w", err)
		}
		for _, book := range books {
			eb := exportBook{Book: book}

			// Fetch author relationships.
			bookAuthors, err := s.bookRepo.GetBookAuthors(ctx, book.ID)
			if err != nil {
				return fmt.Errorf("fetching authors for book %d: %w", book.ID, err)
			}
			for _, ba := range bookAuthors {
				eb.AuthorIDs = append(eb.AuthorIDs, ba.AuthorID)
			}

			// Fetch tag relationships.
			tagIDs, err := s.bookRepo.GetBookTags(ctx, book.ID)
			if err != nil {
				return fmt.Errorf("fetching tags for book %d: %w", book.ID, err)
			}
			eb.TagIDs = tagIDs

			// Fetch category relationships.
			categoryIDs, err := s.bookRepo.GetBookCategories(ctx, book.ID)
			if err != nil {
				return fmt.Errorf("fetching categories for book %d: %w", book.ID, err)
			}
			eb.CategoryIDs = categoryIDs

			// Fetch identifiers.
			identifiers, err := s.metadataRepo.GetIdentifiersByBookID(ctx, book.ID)
			if err != nil {
				return fmt.Errorf("fetching identifiers for book %d: %w", book.ID, err)
			}
			eb.Identifiers = identifiers

			data.Books = append(data.Books, eb)
		}
		offset += pageSize
		if offset >= total {
			break
		}
	}

	// Fetch all authors.
	authOffset := 0
	for {
		authors, total, err := s.authorRepo.List(ctx, pageSize, authOffset)
		if err != nil {
			return fmt.Errorf("listing authors: %w", err)
		}
		data.Authors = append(data.Authors, authors...)
		authOffset += pageSize
		if authOffset >= total {
			break
		}
	}

	// Fetch all tags.
	tags, err := s.tagRepo.List(ctx)
	if err != nil {
		return fmt.Errorf("listing tags: %w", err)
	}
	data.Tags = tags

	// Fetch all categories.
	categories, err := s.categoryRepo.List(ctx)
	if err != nil {
		return fmt.Errorf("listing categories: %w", err)
	}
	data.Categories = categories

	// Ensure non-nil slices for clean JSON output.
	if data.Books == nil {
		data.Books = []exportBook{}
	}
	if data.Authors == nil {
		data.Authors = []models.Author{}
	}
	if data.Tags == nil {
		data.Tags = []models.Tag{}
	}
	if data.Categories == nil {
		data.Categories = []models.Category{}
	}

	encoder := json.NewEncoder(writer)
	encoder.SetIndent("", "  ")
	return encoder.Encode(data)
}

// ExportCSV exports books as CSV to the given writer.
func (s *ImportService) ExportCSV(ctx context.Context, writer io.Writer) error {
	csvWriter := csv.NewWriter(writer)

	// Write header.
	if err := csvWriter.Write([]string{
		"Title", "Author", "ISBN", "Description", "Language",
		"Publication Date", "Page Count", "Tags", "Categories",
	}); err != nil {
		return fmt.Errorf("writing CSV header: %w", err)
	}

	// Paginate through all books.
	offset := 0
	const pageSize = 500
	for {
		books, total, err := s.bookRepo.List(ctx, pageSize, offset, db.BookFilter{})
		if err != nil {
			return fmt.Errorf("listing books: %w", err)
		}

		for _, book := range books {
			// Gather authors.
			bookAuthors, err := s.bookRepo.GetBookAuthors(ctx, book.ID)
			if err != nil {
				return fmt.Errorf("fetching authors for book %d: %w", book.ID, err)
			}
			authorNames := make([]string, 0, len(bookAuthors))
			for _, ba := range bookAuthors {
				author, err := s.authorRepo.GetByID(ctx, ba.AuthorID)
				if err != nil {
					return fmt.Errorf("fetching author %d: %w", ba.AuthorID, err)
				}
				authorNames = append(authorNames, author.Name)
			}

			// Gather ISBN.
			var isbn string
			identifiers, err := s.metadataRepo.GetIdentifiersByBookID(ctx, book.ID)
			if err != nil {
				return fmt.Errorf("fetching identifiers for book %d: %w", book.ID, err)
			}
			for _, ident := range identifiers {
				if ident.Type == "isbn13" || ident.Type == "isbn10" {
					isbn = ident.Value
					break
				}
			}

			// Gather tags.
			tagIDs, err := s.bookRepo.GetBookTags(ctx, book.ID)
			if err != nil {
				return fmt.Errorf("fetching tags for book %d: %w", book.ID, err)
			}
			tagNames := make([]string, 0, len(tagIDs))
			for _, tagID := range tagIDs {
				tag, err := s.tagRepo.GetByID(ctx, tagID)
				if err != nil {
					return fmt.Errorf("fetching tag %d: %w", tagID, err)
				}
				tagNames = append(tagNames, tag.Name)
			}

			// Gather categories.
			categoryIDs, err := s.bookRepo.GetBookCategories(ctx, book.ID)
			if err != nil {
				return fmt.Errorf("fetching categories for book %d: %w", book.ID, err)
			}
			categoryNames := make([]string, 0, len(categoryIDs))
			for _, catID := range categoryIDs {
				cat, err := s.categoryRepo.GetByID(ctx, catID)
				if err != nil {
					return fmt.Errorf("fetching category %d: %w", catID, err)
				}
				categoryNames = append(categoryNames, cat.Name)
			}

			pageCount := ""
			if book.PageCount > 0 {
				pageCount = strconv.Itoa(book.PageCount)
			}

			if err := csvWriter.Write([]string{
				book.Title,
				strings.Join(authorNames, "; "),
				isbn,
				book.Description,
				book.Language,
				book.PublicationDate,
				pageCount,
				strings.Join(tagNames, ", "),
				strings.Join(categoryNames, ", "),
			}); err != nil {
				return fmt.Errorf("writing CSV row: %w", err)
			}
		}

		offset += pageSize
		if offset >= total {
			break
		}
	}

	csvWriter.Flush()
	return csvWriter.Error()
}

// GetImportHistory retrieves an import history record by ID.
func (s *ImportService) GetImportHistory(ctx context.Context, id int64) (*models.ImportHistory, error) {
	return s.importRepo.GetByID(ctx, id)
}

// ListImportHistory retrieves import history records with pagination.
func (s *ImportService) ListImportHistory(ctx context.Context, limit, offset int) ([]models.ImportHistory, int, error) {
	return s.importRepo.List(ctx, limit, offset)
}

// DeleteImportHistory removes an import history record by ID.
func (s *ImportService) DeleteImportHistory(ctx context.Context, id int64) error {
	return s.importRepo.Delete(ctx, id)
}

// findOrCreateAuthor finds an author by name or creates one if not found.
// If cache is non-nil, it is checked first and populated on creation.
func (s *ImportService) findOrCreateAuthor(ctx context.Context, name string, cache map[string]int64) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, &ValidationError{Field: "author", Message: "name must not be empty"}
	}

	cacheKey := strings.ToLower(name)
	if cache != nil {
		if id, ok := cache[cacheKey]; ok {
			return id, nil
		}
	}

	author, err := s.authorRepo.GetByName(ctx, name)
	if err == nil {
		if cache != nil {
			cache[cacheKey] = author.ID
		}
		return author.ID, nil
	}
	if !errors.Is(err, db.ErrNotFound) {
		return 0, fmt.Errorf("looking up author %q: %w", name, err)
	}

	newAuthor := &models.Author{Name: name}
	id, err := s.authorRepo.Create(ctx, newAuthor)
	if err != nil {
		return 0, fmt.Errorf("creating author %q: %w", name, err)
	}
	if cache != nil {
		cache[cacheKey] = id
	}
	return id, nil
}

// findOrCreateTag finds a tag by name or creates one if not found.
// If cache is non-nil, it is checked first and populated on creation/lookup.
func (s *ImportService) findOrCreateTag(ctx context.Context, name string, cache map[string]int64) (int64, error) {
	key := strings.ToLower(strings.TrimSpace(name))
	if key == "" {
		return 0, &ValidationError{Field: "tag", Message: "name must not be empty"}
	}

	if id, ok := cache[key]; ok {
		return id, nil
	}

	existing, err := s.tagRepo.GetByName(ctx, strings.TrimSpace(name))
	if err == nil {
		cache[key] = existing.ID
		return existing.ID, nil
	}
	if !errors.Is(err, db.ErrNotFound) {
		return 0, fmt.Errorf("looking up tag %q: %w", name, err)
	}

	tag := &models.Tag{Name: strings.TrimSpace(name)}
	id, createErr := s.tagRepo.Create(ctx, tag)
	if createErr != nil {
		return 0, fmt.Errorf("creating tag %q: %w", name, createErr)
	}
	cache[key] = id
	return id, nil
}

// findOrCreateCategory finds a category by name or creates one if not found.
func (s *ImportService) findOrCreateCategory(ctx context.Context, name string) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, &ValidationError{Field: "category", Message: "name must not be empty"}
	}

	slug := strings.ToLower(strings.ReplaceAll(name, " ", "-"))

	cat, err := s.categoryRepo.GetBySlug(ctx, slug)
	if err == nil {
		return cat.ID, nil
	}
	if !errors.Is(err, db.ErrNotFound) {
		return 0, fmt.Errorf("looking up category %q: %w", name, err)
	}

	newCat := &models.Category{Name: name, Slug: slug}
	id, err := s.categoryRepo.Create(ctx, newCat)
	if err != nil {
		return 0, fmt.Errorf("creating category %q: %w", name, err)
	}
	return id, nil
}

// newImportRecord creates a new ImportHistory record with running status.
func (s *ImportService) newImportRecord(source, filename string) *models.ImportHistory {
	return &models.ImportHistory{
		Source:     source,
		Filename:   filename,
		ImportedAt: models.Now(),
		Status:     "running",
	}
}

// failImport marks an import as failed and returns the history record.
func (s *ImportService) failImport(ctx context.Context, hist *models.ImportHistory, errMsg string) (*models.ImportHistory, error) {
	hist.Status = "failed"
	errJSON, _ := json.Marshal([]string{errMsg})
	hist.Errors = string(errJSON)
	if updateErr := s.importRepo.Update(ctx, hist); updateErr != nil {
		return nil, fmt.Errorf("updating failed import record: %w (original error: %s)", updateErr, errMsg)
	}
	return hist, nil
}

// completeImport marks an import as completed (or failed if there were errors) and returns the history record.
func (s *ImportService) completeImport(ctx context.Context, hist *models.ImportHistory, count int, importErrors []string) (*models.ImportHistory, error) {
	hist.RecordCount = count
	if count == 0 && len(importErrors) > 0 {
		hist.Status = "failed"
	} else {
		hist.Status = "completed"
	}
	if len(importErrors) > 0 {
		errJSON, _ := json.Marshal(importErrors)
		hist.Errors = string(errJSON)
	}
	if err := s.importRepo.Update(ctx, hist); err != nil {
		return nil, fmt.Errorf("updating import record: %w", err)
	}
	return hist, nil
}

// importCSVRow imports a single CSV row using the column mapping.
func (s *ImportService) importCSVRow(ctx context.Context, row []string, colMap map[int]string, authorCache map[string]int64, tagCache map[string]int64) error {
	book := &models.Book{}
	var authorName, isbn, tagsStr, categoriesStr string

	for i, val := range row {
		field, ok := colMap[i]
		if !ok {
			continue
		}
		val = strings.TrimSpace(val)
		if val == "" {
			continue
		}
		switch field {
		case "title":
			book.Title = val
		case "description":
			book.Description = val
		case "language":
			book.Language = val
		case "publicationDate":
			book.PublicationDate = val
		case "pageCount":
			if n, err := strconv.Atoi(val); err == nil {
				book.PageCount = n
			}
		case "author":
			authorName = val
		case "isbn":
			isbn = val
		case "tags":
			tagsStr = val
		case "categories":
			categoriesStr = val
		}
	}

	if book.Title == "" {
		return fmt.Errorf("missing title")
	}

	bookID, err := s.bookRepo.Create(ctx, book)
	if err != nil {
		return fmt.Errorf("creating book %q: %w", book.Title, err)
	}

	// Link author.
	if authorName != "" {
		authorID, err := s.findOrCreateAuthor(ctx, authorName, authorCache)
		if err != nil {
			return fmt.Errorf("finding/creating author %q: %w", authorName, err)
		}
		if err := s.bookRepo.SetBookAuthors(ctx, bookID, []int64{authorID}); err != nil {
			return fmt.Errorf("setting authors: %w", err)
		}
	}

	// Create ISBN identifier.
	if isbn != "" {
		isbn = strings.ReplaceAll(isbn, "-", "")
		isbn = strings.ReplaceAll(isbn, " ", "")
		isbn = strings.TrimSpace(isbn)
		var identType string
		switch len(isbn) {
		case 10:
			identType = "isbn10"
		case 13:
			identType = "isbn13"
		}
		if identType != "" {
			ident := &models.Identifier{BookID: bookID, Type: identType, Value: isbn}
			if _, err := s.metadataRepo.CreateIdentifier(ctx, ident); err != nil {
				return fmt.Errorf("creating identifier: %w", err)
			}
		}
	}

	// Link tags.
	if tagsStr != "" {
		var tagIDs []int64
		for _, name := range strings.Split(tagsStr, ",") {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			tagID, err := s.findOrCreateTag(ctx, name, tagCache)
			if err != nil {
				return fmt.Errorf("finding/creating tag %q: %w", name, err)
			}
			tagIDs = append(tagIDs, tagID)
		}
		if len(tagIDs) > 0 {
			if err := s.bookRepo.SetBookTags(ctx, bookID, tagIDs); err != nil {
				return fmt.Errorf("setting tags: %w", err)
			}
		}
	}

	// Link categories.
	if categoriesStr != "" {
		var catIDs []int64
		for _, name := range strings.Split(categoriesStr, ",") {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			catID, err := s.findOrCreateCategory(ctx, name)
			if err != nil {
				return fmt.Errorf("finding/creating category %q: %w", name, err)
			}
			catIDs = append(catIDs, catID)
		}
		if len(catIDs) > 0 {
			if err := s.bookRepo.SetBookCategories(ctx, bookID, catIDs); err != nil {
				return fmt.Errorf("setting categories: %w", err)
			}
		}
	}

	return nil
}

// importLibraryThingRow imports a single LibraryThing TSV row.
func (s *ImportService) importLibraryThingRow(ctx context.Context, row []string, headerIdx map[string]int, authorCache map[string]int64, tagCache map[string]int64) error {
	getField := func(name string) string {
		idx, ok := headerIdx[name]
		if !ok || idx >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[idx])
	}

	title := getField("Title")
	if title == "" {
		return fmt.Errorf("missing title")
	}

	book := &models.Book{
		Title:       title,
		Description: getField("Summary"),
		Language:    getField("Language"),
	}

	// Parse publication date from "Publication" field.
	pubField := getField("Publication")
	if pubField != "" {
		book.PublicationDate = pubField
	}

	bookID, err := s.bookRepo.Create(ctx, book)
	if err != nil {
		return fmt.Errorf("creating book %q: %w", title, err)
	}

	// Link author. Prefer "Author (First, Last)" format.
	authorName := getField("Author (First, Last)")
	if authorName == "" {
		authorName = getField("Author (Last, First)")
	}
	if authorName != "" {
		authorID, err := s.findOrCreateAuthor(ctx, authorName, authorCache)
		if err != nil {
			return fmt.Errorf("finding/creating author %q: %w", authorName, err)
		}
		if err := s.bookRepo.SetBookAuthors(ctx, bookID, []int64{authorID}); err != nil {
			return fmt.Errorf("setting authors: %w", err)
		}
	}

	// Parse ISBNs. LibraryThing may use formats like "[isbn1, isbn2]" or comma-separated.
	isbnsField := getField("ISBNs")
	if isbnsField != "" {
		isbnsField = strings.TrimPrefix(isbnsField, "[")
		isbnsField = strings.TrimSuffix(isbnsField, "]")
		for _, isbn := range strings.Split(isbnsField, ",") {
			isbn = strings.TrimSpace(isbn)
			if isbn == "" {
				continue
			}
			isbn = strings.ReplaceAll(isbn, "-", "")
			isbn = strings.ReplaceAll(isbn, " ", "")
			isbn = strings.TrimSpace(isbn)
			var identType string
			switch len(isbn) {
			case 10:
				identType = "isbn10"
			case 13:
				identType = "isbn13"
			default:
				continue // skip invalid ISBN
			}
			ident := &models.Identifier{BookID: bookID, Type: identType, Value: isbn}
			if _, err := s.metadataRepo.CreateIdentifier(ctx, ident); err != nil {
				return fmt.Errorf("creating identifier: %w", err)
			}
		}
	}

	// Link tags.
	tagsField := getField("Tags")
	if tagsField != "" {
		var tagIDs []int64
		for _, name := range strings.Split(tagsField, ",") {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			tagID, err := s.findOrCreateTag(ctx, name, tagCache)
			if err != nil {
				return fmt.Errorf("finding/creating tag %q: %w", name, err)
			}
			tagIDs = append(tagIDs, tagID)
		}
		if len(tagIDs) > 0 {
			if err := s.bookRepo.SetBookTags(ctx, bookID, tagIDs); err != nil {
				return fmt.Errorf("setting tags: %w", err)
			}
		}
	}

	// Store rating as custom metadata via direct SQL if present.
	// Note: We don't have a custom metadata repository yet, so we skip this
	// to avoid adding new dependencies. The rating data from LibraryThing
	// is a nice-to-have that can be added when custom metadata support is built.

	return nil
}
