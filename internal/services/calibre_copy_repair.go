package services

import (
	"context"
	"os"
	"slices"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/calibre"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/metadata"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// CalibreCopyRepairPreview lists the source evidence for a book's Calibre copies.
type CalibreCopyRepairPreview struct {
	BookID   int64                     `json:"bookId"`
	Copies   []CalibreCopyEvidence     `json:"copies"`
	Proposal *CalibreCopySplitProposal `json:"proposal,omitempty"`
}

// CalibreCopyEvidence describes one registered Calibre copy without exposing paths.
type CalibreCopyEvidence struct {
	MappingID        int64    `json:"mappingId"`
	CalibreLibraryID int64    `json:"calibreLibraryId"`
	CalibreBookID    int64    `json:"calibreBookId"`
	LibraryName      string   `json:"libraryName"`
	SourceUUID       string   `json:"sourceUuid"`
	Title            string   `json:"title"`
	PublicationDate  string   `json:"publicationDate"`
	ISBNs            []string `json:"isbns"`
	Formats          []string `json:"formats"`
	EvidenceStatus   string   `json:"evidenceStatus"`
	EditionEvidence  string   `json:"editionEvidence"`
}

const (
	calibreEvidenceVerified = "verified"
	calibreEvidenceMissing  = "missing"
	calibreEvidenceChanged  = "changed"
)

// GetCopyRepairPreviewForPrincipal reads live Calibre evidence for an administrator of the book's owning library.
func (s *CalibreSyncService) GetCopyRepairPreviewForPrincipal(ctx context.Context, principal *AuthPrincipal, bookID int64) (CalibreCopyRepairPreview, error) {
	book, err := s.getCalibreRepairBookForPrincipal(ctx, principal, bookID)
	if err != nil {
		return CalibreCopyRepairPreview{}, err
	}
	return s.inspectCalibreRepair(ctx, book)
}

func (s *CalibreSyncService) getCalibreRepairBookForPrincipal(ctx context.Context, principal *AuthPrincipal, bookID int64) (*models.Book, error) {
	userID, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return nil, err
	}
	load := s.bookRepo.GetByID
	if !unrestricted {
		load = func(ctx context.Context, bookID int64) (*models.Book, error) {
			return s.bookRepo.GetByIDVisibleToUser(ctx, bookID, userID)
		}
	}
	book, err := load(ctx, bookID)
	if err != nil {
		return nil, err
	}
	if !principal.IsLibraryAdminOf(book.LibraryID) {
		return nil, ErrForbidden
	}
	return book, nil
}

func (s *CalibreSyncService) inspectCalibreRepair(ctx context.Context, book *models.Book) (CalibreCopyRepairPreview, error) {
	sources, err := s.calibreRepo.ListCopyRepairSources(ctx, book.LibraryID, book.ID)
	if err != nil {
		return CalibreCopyRepairPreview{}, err
	}
	preview := CalibreCopyRepairPreview{BookID: book.ID, Copies: make([]CalibreCopyEvidence, 0, len(sources))}
	for _, source := range sources {
		if err := ctx.Err(); err != nil {
			return CalibreCopyRepairPreview{}, err
		}
		preview.Copies = append(preview.Copies, s.inspectCalibreCopy(ctx, source))
	}
	for i := range preview.Copies {
		preview.Copies[i].EditionEvidence = calibreCopyEditionEvidence(preview.Copies, i)
	}
	return preview, ctx.Err()
}

func (s *CalibreSyncService) inspectCalibreCopy(ctx context.Context, source db.CalibreCopyRepairSource) CalibreCopyEvidence {
	evidence := CalibreCopyEvidence{
		MappingID: source.MappingID, CalibreLibraryID: source.CalibreLibraryID, CalibreBookID: source.CalibreBookID,
		LibraryName: source.LibraryName, SourceUUID: source.SourceUUID,
		ISBNs: []string{}, Formats: []string{}, EvidenceStatus: calibreEvidenceMissing,
	}
	if !source.Active || source.SourceUUID == "" {
		return evidence
	}
	reader, err := s.readerOpener(source.LibraryPath)
	if err != nil {
		s.logger.Warn("opening Calibre copy inspection source", "mappingID", source.MappingID, "error", err)
		return evidence
	}
	defer reader.Close()

	copy, err := reader.GetBookForSync(ctx, source.CalibreBookID)
	if err != nil {
		s.logger.Warn("reading Calibre copy inspection source", "mappingID", source.MappingID, "error", err)
		return evidence
	}
	if copy.UUID != source.SourceUUID {
		evidence.EvidenceStatus = calibreEvidenceChanged
		return evidence
	}

	evidence.EvidenceStatus = calibreEvidenceVerified
	evidence.Title = copy.Title
	evidence.PublicationDate = copyRepairPublicationDate(copy.PubDate)
	evidence.ISBNs = append(evidence.ISBNs, copy.ISBNs...)
	slices.Sort(evidence.ISBNs)
	evidence.ISBNs = slices.Compact(evidence.ISBNs)
	dir, ok := calibre.SafeRelativeLibraryPath(copy.Path)
	if !ok || len(copy.Formats) == 0 {
		return evidence
	}
	root, err := os.OpenRoot(source.LibraryPath)
	if err != nil {
		s.logger.Warn("opening Calibre copy inspection library", "mappingID", source.MappingID, "error", err)
		return evidence
	}
	defer func() { _ = root.Close() }()
	for i := range copy.Formats {
		extension, path, err := calibreFormatPath(dir, &copy.Formats[i])
		if err != nil || path == "" {
			continue
		}
		file, err := calibre.OpenLibraryFile(root, path)
		if err != nil {
			continue
		}
		info, statErr := file.Stat()
		_ = file.Close()
		if statErr == nil && info.Mode().IsRegular() && info.Size() > 0 {
			evidence.Formats = append(evidence.Formats, extension)
		}
	}
	slices.Sort(evidence.Formats)
	evidence.Formats = slices.Compact(evidence.Formats)
	return evidence
}

func copyRepairPublicationDate(pubDate time.Time) string {
	if !pubDate.IsZero() {
		date := pubDate.Format(time.DateOnly)
		if calibreImportPublicationYear(date) > 0 {
			return date
		}
	}
	return ""
}

func calibreCopyEditionEvidence(copies []CalibreCopyEvidence, index int) string {
	candidate := copies[index]
	if len(copies) == 1 {
		return "single"
	}
	if candidate.EvidenceStatus != calibreEvidenceVerified || len(candidate.Formats) == 0 {
		return "ambiguous"
	}
	isbn, consistent := comparableRepairISBN(candidate.ISBNs)
	if !consistent {
		return "ambiguous"
	}
	year := calibreImportPublicationYear(candidate.PublicationDate)
	status := ""
	for i, peer := range copies {
		if i == index {
			continue
		}
		otherISBN, consistent := comparableRepairISBN(peer.ISBNs)
		if peer.EvidenceStatus != calibreEvidenceVerified || len(peer.Formats) == 0 || !consistent {
			return "ambiguous"
		}
		otherYear := calibreImportPublicationYear(peer.PublicationDate)
		differentYear := year != 0 && otherYear != 0 && year != otherYear
		conflictingISBN := isbn != "" && otherISBN != "" && isbn != otherISBN
		var pair string
		switch {
		case candidate.SourceUUID == peer.SourceUUID && (differentYear || conflictingISBN):
			return "ambiguous"
		case isbn != "" && isbn == otherISBN && !differentYear:
			pair = "sameEdition"
		case conflictingISBN:
			pair = "distinct"
		case differentYear && (isbn == "" || otherISBN == ""):
			pair = "distinct"
		default:
			return "ambiguous"
		}
		if status != "" && status != pair {
			return "ambiguous"
		}
		status = pair
	}
	return status
}

func comparableRepairISBN(values []string) (string, bool) {
	canonical, _ := calibreImportISBNs(values)
	if canonical != "" {
		return canonical, true
	}
	for _, value := range values {
		if metadata.CanonicalISBN13(value) != "" {
			return "", false
		}
	}
	return "", true
}
