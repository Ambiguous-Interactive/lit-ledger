package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	// MaxContentReportReasonChars mirrors the content_reports.reason CHECK
	// constraint, which counts characters via SQL length() in both dialects.
	MaxContentReportReasonChars = 2000
	// MaxContentReportDismissalNoteChars mirrors the dismissal_note CHECK
	// constraint; an empty note stores SQL NULL instead of an empty string.
	MaxContentReportDismissalNoteChars = 2000
)

// ReportService handles member-filed book and member reports and the
// library-admin queue that reviews them.
type ReportService struct {
	reportRepo     *db.ContentReportRepository
	bookRepo       *db.BookRepository
	libraryRepo    *db.LibraryRepository
	membershipRepo *db.LibraryMembershipRepository
}

// NewReportService returns a ReportService backed by the given repositories.
func NewReportService(
	reportRepo *db.ContentReportRepository,
	bookRepo *db.BookRepository,
	libraryRepo *db.LibraryRepository,
	membershipRepo *db.LibraryMembershipRepository,
) *ReportService {
	return &ReportService{
		reportRepo:     reportRepo,
		bookRepo:       bookRepo,
		libraryRepo:    libraryRepo,
		membershipRepo: membershipRepo,
	}
}

// validateContentReportReason bounds the reporter's free-text reason the same
// way the content_reports CHECK constraint does: 1..2000 characters counted
// as runes (SQL length() counts characters in both dialects), with embedded
// NULs rejected before the write because PostgreSQL refuses NUL in TEXT and
// SQLite's length() stops at one.
func validateContentReportReason(reason string) error {
	if strings.ContainsRune(reason, '\x00') {
		return &ValidationError{Field: "reason", Message: "must not contain NUL characters"}
	}
	if utf8.RuneCountInString(reason) < 1 {
		return &ValidationError{Field: "reason", Message: "is required"}
	}
	if utf8.RuneCountInString(reason) > MaxContentReportReasonChars {
		return &ValidationError{Field: "reason", Message: "must be between 1 and 2000 characters"}
	}
	return nil
}

// validateContentReportDismissalNote bounds the optional admin note the same
// way the dismissal_note CHECK constraint does. An empty (or whitespace-only
// trimmed) note is allowed and stored as NULL by the repository.
func validateContentReportDismissalNote(note string) error {
	if strings.ContainsRune(note, '\x00') {
		return &ValidationError{Field: "note", Message: "must not contain NUL characters"}
	}
	if utf8.RuneCountInString(note) > MaxContentReportDismissalNoteChars {
		return &ValidationError{Field: "note", Message: "must be at most 2000 characters"}
	}
	return nil
}

// requireActiveLibraryMember fails closed: an instance admin passes without a
// repository read, and a nil membership repository (optional auth wiring not
// wired) answers ErrForbidden BEFORE any repository lookup. Any active role —
// reader, contributor, or library_admin — may report to their library admins.
func (s *ReportService) requireActiveLibraryMember(ctx context.Context, principal *AuthPrincipal, libraryID int64) error {
	userID, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return err
	}
	if unrestricted {
		return nil
	}
	if s.membershipRepo == nil {
		return ErrForbidden
	}
	membership, err := s.membershipRepo.Get(ctx, libraryID, userID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return ErrForbidden
		}
		return err
	}
	if membership.RevokedAt != nil {
		return ErrForbidden
	}
	return nil
}

// requireLibraryMembershipWiring fails closed BEFORE any repository or
// parent lookup when the optional membership wiring is nil: a principal
// without membership wiring must never reach a membership-gated repository
// read, and a nil grant must answer ErrForbidden, not a nil-pointer panic.
func (s *ReportService) requireLibraryMembershipWiring(principal *AuthPrincipal) error {
	_, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return err
	}
	if unrestricted {
		return nil
	}
	if s.membershipRepo == nil {
		return ErrForbidden
	}
	return nil
}

// CreateBookReportForPrincipal files a report against a book for review by
// the book library's admins. The caller must be an active member of the
// book's library (a non-member is 403), and a missing book is a 404.
func (s *ReportService) CreateBookReportForPrincipal(ctx context.Context, principal *AuthPrincipal, bookID int64, reason string) (*models.ContentReport, error) {
	if err := validateContentReportReason(reason); err != nil {
		return nil, err
	}
	userID, _, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return nil, err
	}
	if err := s.requireLibraryMembershipWiring(principal); err != nil {
		return nil, err
	}
	book, err := s.bookRepo.GetByID(ctx, bookID)
	if err != nil {
		return nil, err
	}
	if err := s.requireActiveLibraryMember(ctx, principal, book.LibraryID); err != nil {
		return nil, err
	}
	report, err := s.reportRepo.Create(ctx, &models.ContentReport{
		LibraryID:      book.LibraryID,
		BookID:         &book.ID,
		ReporterUserID: userID,
		Reason:         reason,
	})
	if err != nil {
		return nil, fmt.Errorf("creating book report: %w", err)
	}
	return report, nil
}

// CreateMemberReportForPrincipal files a report against another member of a
// library. The library and the target user's active membership in it are
// existence-hidden (404); the caller must themselves be an active member of
// that library (403 otherwise).
func (s *ReportService) CreateMemberReportForPrincipal(ctx context.Context, principal *AuthPrincipal, libraryID, reportedUserID int64, reason string) (*models.ContentReport, error) {
	if err := validateContentReportReason(reason); err != nil {
		return nil, err
	}
	if libraryID <= 0 {
		return nil, &ValidationError{Field: "libraryId", Message: "must be a positive integer"}
	}
	if reportedUserID <= 0 {
		return nil, &ValidationError{Field: "userId", Message: "must be a positive integer"}
	}
	userID, _, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return nil, err
	}
	// The target's membership is always read through the optional
	// membership wiring — even for an instance admin, whose own reporter
	// check passes without it — so a nil repository fails closed here
	// rather than dereferencing at the lookup below.
	if s.membershipRepo == nil {
		return nil, ErrForbidden
	}
	if err := s.requireLibraryMembershipWiring(principal); err != nil {
		return nil, err
	}
	if _, err := s.libraryRepo.GetByID(ctx, libraryID); err != nil {
		return nil, err
	}
	if err := s.requireActiveLibraryMember(ctx, principal, libraryID); err != nil {
		return nil, err
	}
	membership, err := s.membershipRepo.Get(ctx, libraryID, reportedUserID)
	if err != nil {
		return nil, err
	}
	if membership.RevokedAt != nil {
		return nil, db.ErrNotFound
	}
	report, err := s.reportRepo.Create(ctx, &models.ContentReport{
		LibraryID:      libraryID,
		ReportedUserID: &reportedUserID,
		ReporterUserID: userID,
		Reason:         reason,
	})
	if err != nil {
		return nil, fmt.Errorf("creating member report: %w", err)
	}
	return report, nil
}

// ListReportsForLibrary returns the library's OPEN report queue, paginated,
// for a principal who administers that library — an instance admin or an
// active library_admin of exactly that library. Any other principal is 403.
func (s *ReportService) ListReportsForLibrary(ctx context.Context, principal *AuthPrincipal, libraryID int64, limit, offset int) ([]models.ContentReportView, int, error) {
	if libraryID <= 0 {
		return nil, 0, &ValidationError{Field: "libraryId", Message: "must be a positive integer"}
	}
	if _, _, err := catalogScopeForPrincipal(principal); err != nil {
		return nil, 0, err
	}
	if !principal.IsLibraryAdminOf(libraryID) {
		return nil, 0, ErrForbidden
	}
	reports, err := s.reportRepo.ListByLibrary(ctx, libraryID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing reports for library %d: %w", libraryID, err)
	}
	total, err := s.reportRepo.CountByLibrary(ctx, libraryID)
	if err != nil {
		return nil, 0, fmt.Errorf("counting reports for library %d: %w", libraryID, err)
	}
	return reports, total, nil
}

// DismissReportForPrincipal closes a report. A report outside the caller's
// admin scope is indistinguishable from a missing one (404) so a
// library_admin cannot enumerate which report ids exist in libraries they do
// not administer. The returned transitioned flag is false when the report
// was already dismissed (a racing admin won), so callers write the
// dismissed audit row only for real transitions.
func (s *ReportService) DismissReportForPrincipal(ctx context.Context, principal *AuthPrincipal, reportID int64, note string) (*models.ContentReport, bool, error) {
	if err := validateContentReportDismissalNote(note); err != nil {
		return nil, false, err
	}
	if _, _, err := catalogScopeForPrincipal(principal); err != nil {
		return nil, false, err
	}
	report, err := s.reportRepo.GetByID(ctx, reportID)
	if err != nil {
		return nil, false, err
	}
	if !principal.IsLibraryAdminOf(report.LibraryID) {
		return nil, false, db.ErrNotFound
	}
	stored, transitioned, err := s.reportRepo.Dismiss(ctx, reportID, principal.User.ID, note)
	if err != nil {
		return nil, false, fmt.Errorf("dismissing report %d: %w", reportID, err)
	}
	return stored, transitioned, nil
}

// GetReport retrieves a report by ID without an authorization decision: the
// dismiss handler fetches it to authorize the report's own library through
// the handler-level existence-hiding check before the principal-aware
// dismissal.
func (s *ReportService) GetReport(ctx context.Context, reportID int64) (*models.ContentReport, error) {
	return s.reportRepo.GetByID(ctx, reportID)
}
