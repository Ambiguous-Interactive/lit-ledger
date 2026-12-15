package services

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/calibre"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
)

// CalibreCopySplitProposal shows which catalog attachments a source repair would move.
type CalibreCopySplitProposal struct {
	Token     string                          `json:"token"`
	MappingID int64                           `json:"mappingId"`
	Editions  []CalibreCopySplitEditionEffect `json:"editions"`
}

// CalibreCopySplitEditionEffect shows which downloads would move or stay for an edition.
type CalibreCopySplitEditionEffect struct {
	EditionID       int64    `json:"editionId"`
	MovedFormats    []string `json:"movedFormats"`
	RetainedFormats []string `json:"retainedFormats"`
}

// GetCalibreCopySplitProposalForPrincipal previews a selected source's catalog repair.
func (s *CalibreSyncService) GetCalibreCopySplitProposalForPrincipal(ctx context.Context, principal *AuthPrincipal, bookID, mappingID int64) (CalibreCopyRepairPreview, error) {
	book, err := s.getCalibreRepairBookForPrincipal(ctx, principal, bookID)
	if err != nil {
		return CalibreCopyRepairPreview{}, err
	}
	preview, snapshot, err := s.proposeCalibreCopySplit(ctx, book, mappingID)
	if err != nil {
		return preview, err
	}
	return preview, s.validateLiveCopySplit(ctx, snapshot, preview.Copies)
}

func (s *CalibreSyncService) proposeCalibreCopySplit(ctx context.Context, book *models.Book, mappingID int64) (CalibreCopyRepairPreview, db.CalibreCopySplitSnapshot, error) {
	preview, err := s.inspectCalibreRepair(ctx, book)
	if err != nil {
		return preview, db.CalibreCopySplitSnapshot{}, err
	}
	copyIndex := slices.IndexFunc(preview.Copies, func(copy CalibreCopyEvidence) bool { return copy.MappingID == mappingID })
	if copyIndex < 0 || preview.Copies[copyIndex].EditionEvidence != "distinct" {
		return preview, db.CalibreCopySplitSnapshot{}, db.ErrCalibreCopySplitChanged
	}
	snapshot, err := s.calibreRepo.GetCopySplitSnapshot(ctx, book.LibraryID, book.ID, mappingID)
	if err != nil {
		return preview, snapshot, err
	}

	isbn, _ := calibreImportISBNs(preview.Copies[copyIndex].ISBNs)
	if isbn != "" && slices.Contains(snapshot.ISBNAnchors, isbn) {
		return preview, snapshot, db.ErrCalibreCopySplitISBN
	}
	proposal := CalibreCopySplitProposal{MappingID: mappingID, Editions: copySplitEditionEffects(snapshot)}

	evidence, err := json.Marshal(struct {
		Snapshot db.CalibreCopySplitSnapshot
		Copies   []CalibreCopyEvidence
	}{Snapshot: snapshot, Copies: preview.Copies})
	if err != nil {
		return preview, snapshot, fmt.Errorf("encoding Calibre copy proposal: %w", err)
	}
	proposal.Token = fmt.Sprintf("%x", sha256.Sum256(evidence))
	preview.Proposal = &proposal
	return preview, snapshot, nil
}

func copySplitEditionEffects(snapshot db.CalibreCopySplitSnapshot) []CalibreCopySplitEditionEffect {
	byEdition := make(map[int64]*CalibreCopySplitEditionEffect)
	for _, asset := range snapshot.Assets {
		effect := byEdition[asset.EditionID]
		if effect == nil {
			effect = &CalibreCopySplitEditionEffect{
				EditionID: asset.EditionID, MovedFormats: []string{}, RetainedFormats: []string{},
			}
			byEdition[asset.EditionID] = effect
		}
		if asset.Available {
			effect.MovedFormats = append(effect.MovedFormats, asset.Format)
		}
	}
	for _, peer := range snapshot.Peers {
		for _, asset := range peer.Assets {
			if effect := byEdition[asset.EditionID]; effect != nil && asset.Available {
				effect.RetainedFormats = append(effect.RetainedFormats, asset.Format)
			}
		}
	}
	effects := make([]CalibreCopySplitEditionEffect, 0, len(byEdition))
	for _, id := range slices.Sorted(maps.Keys(byEdition)) {
		effect := byEdition[id]
		slices.Sort(effect.MovedFormats)
		slices.Sort(effect.RetainedFormats)
		effect.MovedFormats = slices.Compact(effect.MovedFormats)
		effect.RetainedFormats = slices.Compact(effect.RetainedFormats)
		effects = append(effects, *effect)
	}
	return effects
}

// UpdateCalibreCopyForPrincipal moves a verified source copy after its preview is confirmed.
func (s *CalibreSyncService) UpdateCalibreCopyForPrincipal(ctx context.Context, principal *AuthPrincipal, bookID, mappingID int64, token string) (int64, error) {
	book, err := s.getCalibreRepairBookForPrincipal(ctx, principal, bookID)
	if err != nil {
		return 0, err
	}
	return s.applyCalibreCopySplit(ctx, book, mappingID, token)
}

func (s *CalibreSyncService) applyCalibreCopySplit(ctx context.Context, book *models.Book, mappingID int64, token string) (int64, error) {
	bookID := book.ID
	release, err := s.calibreRepo.LockFileMatching(ctx, book.LibraryID)
	if err != nil {
		return 0, err
	}
	defer release()

	newBookID, err := s.calibreRepo.GetCompletedCopySplit(ctx, book.LibraryID, bookID, mappingID, token)
	if !errors.Is(err, db.ErrNotFound) {
		return newBookID, err
	}
	preview, snapshot, err := s.proposeCalibreCopySplit(ctx, book, mappingID)
	if err != nil {
		return 0, err
	}
	if token != preview.Proposal.Token {
		return 0, db.ErrCalibreCopySplitChanged
	}

	unlockSources, err := s.lockCopySplitSources(snapshot)
	if err != nil {
		return 0, err
	}
	defer unlockSources()

	selected := slices.IndexFunc(preview.Copies, func(copy CalibreCopyEvidence) bool { return copy.MappingID == mappingID })
	split, err := s.prepareCalibreCopySplit(ctx, snapshot, preview.Copies[selected], token)
	if err != nil {
		return 0, err
	}
	if err := s.validateLiveCopySplit(ctx, snapshot, preview.Copies); err != nil {
		return 0, err
	}
	newBookID, err = s.calibreRepo.SplitTrackedCopy(ctx, split)
	if err == nil && s.bus != nil {
		// Catalog invalidation has no resource identifiers because the SSE
		// topic is shared by readers of different libraries.
		s.bus.Publish(ctx, eventbus.MustNewEvent(eventbus.TopicBooks, eventbus.ActionUpdated,
			eventbus.WithInvalidate([]string{"books"})))
	}
	return newBookID, err
}

// Lock in registration order so in-process syncs and registration edits
// cannot withdraw a retained download between verification and commit.
func (s *CalibreSyncService) lockCopySplitSources(snapshot db.CalibreCopySplitSnapshot) (func(), error) {
	ids := []int64{snapshot.Source.CalibreLibraryID}
	for _, peer := range snapshot.Peers {
		ids = append(ids, peer.Source.CalibreLibraryID)
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	registrations := make([]*calibreRegistration, 0, len(ids))
	release := func() {
		for i := len(registrations) - 1; i >= 0; i-- {
			registrations[i].mu.Unlock()
			s.releaseCalibreRegistration(ids[i], registrations[i])
		}
	}
	for _, id := range ids {
		registration := s.retainCalibreRegistration(id)
		registration.mu.Lock()
		registrations = append(registrations, registration)
		if registration.run != nil {
			release()
			return nil, ErrSyncAlreadyRunning
		}
	}
	return release, nil
}

func (s *CalibreSyncService) prepareCalibreCopySplit(ctx context.Context, snapshot db.CalibreCopySplitSnapshot, confirmed CalibreCopyEvidence, token string) (db.CalibreCopySplit, error) {
	result := db.CalibreCopySplit{Snapshot: snapshot, Token: token}
	source := snapshot.Source
	reader, err := s.readerOpener(source.LibraryPath)
	if err != nil {
		return result, fmt.Errorf("opening Calibre copy to split: %w", err)
	}
	defer func() { _ = reader.Close() }()
	record, err := reader.GetBookForSync(ctx, source.CalibreBookID)
	if err != nil {
		return result, fmt.Errorf("reading Calibre copy to split: %w", err)
	}
	currentISBNs := slices.Compact(slices.Sorted(slices.Values(record.ISBNs)))
	if record.UUID != source.SourceUUID || strings.TrimSpace(record.Title) == "" ||
		record.Title != confirmed.Title || copyRepairPublicationDate(record.PubDate) != confirmed.PublicationDate ||
		!slices.Equal(currentISBNs, confirmed.ISBNs) {
		return result, db.ErrCalibreCopySplitChanged
	}
	root, err := os.OpenRoot(source.LibraryPath)
	if err != nil {
		return result, fmt.Errorf("opening Calibre library to confirm repair: %w", err)
	}
	defer func() { _ = root.Close() }()
	authors, err := reader.GetBookAuthors(ctx, record.ID)
	if err != nil {
		return result, fmt.Errorf("reading authors for Calibre copy repair: %w", err)
	}
	tags, err := reader.GetBookTags(ctx, record.ID)
	if err != nil {
		return result, fmt.Errorf("reading tags for Calibre copy repair: %w", err)
	}
	for i := range authors {
		result.Authors = append(result.Authors, *calibre.MapAuthor(&authors[i]))
	}
	result.Tags = tags
	normalizedRoot, err := db.NormalizeCalibreSourceRoot(source.LibraryPath)
	if err != nil {
		return result, err
	}
	result.SourceKey = db.CalibreSourceKey(normalizedRoot, record.ID, record.UUID)
	result.ISBN13, _ = calibreImportISBNs(record.ISBNs)
	result.Book = *calibre.MapBook(record)
	result.Book.MediaType = models.MediaTypeDigital
	result.Book.CoverImagePath, _ = mappedAssetPaths(root, record, nil)
	return result, nil
}

// Verify both sides before offering or applying a split. The retained copy
// must still have downloadable bytes, and bytes shared with it cannot move.
func (s *CalibreSyncService) validateLiveCopySplit(ctx context.Context, snapshot db.CalibreCopySplitSnapshot, confirmed []CalibreCopyEvidence) error {
	sources := append([]db.CalibreCopySplitPeer{{Source: snapshot.Source, Assets: snapshot.Assets}}, snapshot.Peers...)
	if len(sources) != len(confirmed) {
		return db.ErrCalibreCopySplitChanged
	}
	var observations []calibreCopySplitObservation
	defer func() {
		for _, obs := range observations {
			obs.close()
		}
	}()
	selectedHashes := map[string]struct{}{}
	for i, source := range sources {
		match := slices.IndexFunc(confirmed, func(copy CalibreCopyEvidence) bool { return copy.MappingID == source.Source.MappingID })
		if match < 0 {
			return db.ErrCalibreCopySplitChanged
		}
		obs, err := s.observeCopySplit(ctx, source, confirmed[match])
		if err != nil {
			return err
		}
		observations = append(observations, obs)
		for _, file := range obs.hashes {
			if file.Info.Size() == 0 {
				continue
			}
			if i == 0 {
				selectedHashes[file.Hash] = struct{}{}
			} else if _, shared := selectedHashes[file.Hash]; shared {
				return db.ErrCalibreCopySplitChanged
			}
		}
	}
	for _, obs := range observations {
		if err := obs.recheckMetadata(ctx); err != nil {
			return err
		}
	}
	for _, obs := range observations {
		if !obs.filesUnchanged() {
			return db.ErrCalibreCopySplitChanged
		}
	}
	return nil
}

type calibreCopySplitObservation struct {
	libraryPath      string
	root             *os.Root
	metadataIdentity os.FileInfo
	reader           calibreReader
	record           *calibre.CalibreBook
	files            map[string]os.FileInfo
	hashes           map[string]calibreFormatRecord
}

func (s *CalibreSyncService) observeCopySplit(ctx context.Context, peer db.CalibreCopySplitPeer, confirmed CalibreCopyEvidence) (calibreCopySplitObservation, error) {
	source := peer.Source
	obs := calibreCopySplitObservation{libraryPath: source.LibraryPath}
	ok := false
	defer func() {
		if !ok {
			obs.close()
		}
	}()

	var err error
	if obs.root, err = os.OpenRoot(source.LibraryPath); err != nil {
		return obs, db.ErrCalibreCopySplitChanged
	}
	if obs.metadataIdentity, err = obs.root.Stat("metadata.db"); err != nil {
		return obs, db.ErrCalibreCopySplitChanged
	}
	if obs.reader, err = s.readerOpener(source.LibraryPath); err != nil {
		if ctx.Err() != nil {
			return obs, ctx.Err()
		}
		return obs, db.ErrCalibreCopySplitChanged
	}
	if obs.record, err = obs.reader.GetBookForSync(ctx, source.CalibreBookID); err != nil || obs.record == nil {
		if ctx.Err() != nil {
			return obs, ctx.Err()
		}
		return obs, db.ErrCalibreCopySplitChanged
	}
	record := obs.record
	if record.UUID != source.SourceUUID || record.Title != confirmed.Title ||
		copyRepairPublicationDate(record.PubDate) != confirmed.PublicationDate ||
		!slices.Equal(slices.Compact(slices.Sorted(slices.Values(record.ISBNs))), confirmed.ISBNs) {
		return obs, db.ErrCalibreCopySplitChanged
	}
	obs.files = sampleCalibreFormatFiles(obs.root, record.Path, record.Formats)
	obs.hashes, err = s.hashFormatsForBook(ctx, obs.root, record, record.Formats)
	if err != nil {
		return obs, err
	}

	liveFormats := make([]string, 0, len(peer.Assets))
	for _, asset := range peer.Assets {
		if !asset.Available {
			continue
		}
		file, found := obs.hashes[asset.Format]
		if !found || file.Info.Size() == 0 || file.Path != asset.Path || file.Size != asset.Size || file.Hash != asset.Hash {
			return obs, db.ErrCalibreCopySplitChanged
		}
		liveFormats = append(liveFormats, asset.Format)
	}
	slices.Sort(liveFormats)
	if len(liveFormats) == 0 || !slices.Equal(liveFormats, confirmed.Formats) {
		return obs, db.ErrCalibreCopySplitChanged
	}
	for format, file := range obs.hashes {
		if file.Info.Size() > 0 && !slices.Contains(liveFormats, format) {
			return obs, db.ErrCalibreCopySplitChanged
		}
	}
	ok = true
	return obs, nil
}

func (o calibreCopySplitObservation) recheckMetadata(ctx context.Context) error {
	current, err := o.reader.GetBookForSync(ctx, o.record.ID)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil || current == nil || current.UUID != o.record.UUID || current.Path != o.record.Path ||
		!sameCalibreImportMetadata(o.record, current) || !slices.Equal(o.record.Formats, current.Formats) {
		return db.ErrCalibreCopySplitChanged
	}
	return nil
}

func (o calibreCopySplitObservation) filesUnchanged() bool {
	metadata, err := o.root.Stat("metadata.db")
	if err != nil || !sameCalibreFile(o.metadataIdentity, metadata) {
		return false
	}
	pinned, err := o.root.Stat(".")
	if err != nil {
		return false
	}
	configured, err := os.Stat(o.libraryPath)
	return err == nil && os.SameFile(pinned, configured) && calibreFormatFilesUnchanged(o.root, o.files, o.hashes)
}

func (o calibreCopySplitObservation) close() {
	if o.reader != nil {
		_ = o.reader.Close()
	}
	if o.root != nil {
		_ = o.root.Close()
	}
}
