package db

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/google/uuid"
)

func TestOPDSRepositoryContract(t *testing.T) {
	runRepositoryContract(t, "opds", func(t *testing.T, database *DB) {
		ctx := t.Context()
		users := NewUserRepository(database)
		owner, err := users.Create(ctx, &models.User{DisplayName: "OPDS reader"})
		if err != nil {
			t.Fatal(err)
		}
		peer, err := users.Create(ctx, &models.User{DisplayName: "Other OPDS reader"})
		if err != nil {
			t.Fatal(err)
		}
		credentials := NewOPDSRepository(database)
		libraryID, err := NewLibraryRepository(database).Create(ctx, &models.Library{Name: "OPDS contract library"})
		if err != nil {
			t.Fatal(err)
		}
		item := models.OPDSCredential{ID: uuid.NewString(), Label: "My device", LibraryID: libraryID, CreatedAt: models.Now()}
		hash, err := models.HashOPDSCredential("fixture-only-password")
		if err != nil {
			t.Fatal(err)
		}
		koReaderHash, err := models.HashOPDSCredential("fixture-only-koreader-key")
		if err != nil {
			t.Fatal(err)
		}
		if err := credentials.Issue(ctx, item, owner, 0, hash, koReaderHash); !errors.Is(err, ErrNotFound) {
			t.Fatalf("issuing outside the owner's scope returned %v, want not found", err)
		}
		membership := &models.LibraryMembership{LibraryID: libraryID, UserID: owner, Role: models.InvitationRoleReader}
		memberships := NewLibraryMembershipRepository(database)
		if err := memberships.Upsert(ctx, membership); err != nil {
			t.Fatal(err)
		}
		if err := credentials.Issue(ctx, item, owner, 0, hash, koReaderHash); err != nil {
			t.Fatal(err)
		}
		access, err := credentials.Authenticate(ctx, hash)
		if err != nil || access.LibraryID != libraryID || access.UserID != owner || access.CredentialID != item.ID {
			t.Fatalf("unexpected OPDS scope %+v: %v", access, err)
		}
		if page, err := credentials.ListEPUBs(ctx, access, OPDSAcquisitionFilter{}, 51, 0); err != nil || page.Entries == nil || len(page.Entries) != 0 {
			t.Fatalf("authorized empty catalog returned %v, %v", page.Entries, err)
		}
		const titleQuery = "100%_!"
		copies := make(map[string]string)
		collections := NewCollectionRepository(database)
		starterID, err := collections.Create(ctx, &models.Collection{LibraryID: libraryID, Name: "00 Starter shelf"})
		if err != nil {
			t.Fatal(err)
		}
		baseline, err := credentials.ListCollections(ctx, access, 51, 0)
		if err != nil || len(baseline.Collections) != 1 || baseline.Collections[0].ID != starterID {
			t.Fatalf("collection baseline = %+v, want starter ID %d: %v", baseline, starterID, err)
		}
		collectionID, err := collections.Create(ctx, &models.Collection{LibraryID: libraryID, Name: "OPDS shelf"})
		if err != nil {
			t.Fatal(err)
		}
		archivedID, err := collections.Create(ctx, &models.Collection{LibraryID: libraryID, Name: "archived shelf"})
		if err != nil {
			t.Fatal(err)
		}
		const assetSHA256 = "2d711642b726b04401627ca9fbac32f5c8530fb1903cc4db02258717921a4881"
		const coveredTitle = "Guide to 100%_! Books"
		const lowercaseTitle = "guide to 100 copies_!"
		const otherTitle = "Guide to 100%x!"
		seedOPDSContractAuthor := func(bookID int64, name, sortName, role string) {
			t.Helper()
			authorID, err := NewAuthorRepository(database).Create(ctx, &models.Author{Name: name, SortName: sortName})
			if err != nil {
				t.Fatal(err)
			}
			query := database.Dialect().RewritePlaceholders(`INSERT INTO book_authors (book_id, author_id, role) VALUES (?, ?, ?)`)
			//#nosec G701 -- fixed fixture SQL with bound book, author, and role values
			if _, err := database.Writer().ExecContext(ctx, query, bookID, authorID, role); err != nil {
				t.Fatal(err)
			}
		}
		for _, fixture := range []struct {
			title       string
			description string
			publishedAt int64
			coverPath   string
			authors     []struct {
				name, sortName, role string
			}
		}{
			{
				coveredTitle, "A curated description for the covered copy.", 1700000000000, "Images/Front Cover.png",
				[]struct {
					name, sortName, role string
				}{
					{"Ursula K. Le Guin", "Le Guin, Ursula K.", "author"},
					{"Iain Banks", "Banks, Iain", "author"},
					{"Skip Me", "Skip Me", "editor"},
				},
			},
			{lowercaseTitle, "", 1700000001000, "", nil},
			{otherTitle, "", 1700000001000, "", nil},
		} {
			title := fixture.title
			bookID, err := NewBookRepository(database).Create(ctx, &models.Book{Title: title, Description: fixture.description, Source: "manual", LibraryID: libraryID})
			if err != nil {
				t.Fatal(err)
			}
			// Pin the book's edit time to its publication so the feed
			// timestamp assertions below are deterministic.
			pinQuery := database.Dialect().RewritePlaceholders(`UPDATE books SET updated_at = ? WHERE id = ?`)
			//#nosec G701 -- fixed fixture SQL with a bound edit time and book ID
			if _, err := database.Writer().ExecContext(ctx, pinQuery, models.FromUnixMilli(fixture.publishedAt), bookID); err != nil {
				t.Fatal(err)
			}
			for _, author := range fixture.authors {
				seedOPDSContractAuthor(bookID, author.name, author.sortName, author.role)
			}
			assetID := uuid.NewString()
			editionID, err := NewEditionsRepository(database).Create(ctx, &models.Edition{BookID: bookID, Format: "epub", SourceID: assetID})
			if err != nil {
				t.Fatal(err)
			}
			now := models.Now()
			query := database.Dialect().RewritePlaceholders(`
				INSERT INTO storage_assets (id, library_id, edition_id, storage_key, provider, format,
					content_type, size_bytes, sha256, original_filename, scan_status, created_at, published_at, epub_cover_path)
				VALUES (?, ?, ?, ?, 'local', 'epub', 'application/epub+zip', 1, ?, '', 'clean', ?, ?, ?)`)
			//#nosec G701 -- fixed fixture SQL with bound asset, book scope, and timestamp values
			if _, err := database.Writer().ExecContext(ctx, query, assetID, libraryID, editionID, assetID+".epub",
				assetSHA256, now, models.FromUnixMilli(fixture.publishedAt), fixture.coverPath); err != nil {
				t.Fatal(err)
			}
			if title == coveredTitle {
				if err := collections.AddBook(ctx, collectionID, bookID, nil); err != nil {
					t.Fatal(err)
				}
			}
			copies[title] = assetID
		}
		if page, err := credentials.ListEPUBs(ctx, access, OPDSAcquisitionFilter{TextQuery: titleQuery}, 51, 0); err != nil ||
			len(page.Entries) != 1 || page.Entries[0].AssetID != copies[coveredTitle] || !page.Entries[0].HasCover {
			t.Fatalf("literal title search returned %v, %v", page.Entries, err)
		}
		for _, order := range []struct {
			recent bool
			titles []string
		}{
			{false, []string{lowercaseTitle, coveredTitle, otherTitle}},
			{true, []string{lowercaseTitle, otherTitle, coveredTitle}},
		} {
			filter := OPDSAcquisitionFilter{RecentlyAdded: order.recent}
			page, err := credentials.ListEPUBs(ctx, access, filter, 2, 0)
			if err != nil || len(page.Entries) != 2 || page.Entries[0].AssetID != copies[order.titles[0]] || page.Entries[1].AssetID != copies[order.titles[1]] {
				t.Errorf("first page (recent=%t) = %+v, want %q: %v", order.recent, page.Entries, order.titles[:2], err)
			}
			page, err = credentials.ListEPUBs(ctx, access, filter, 2, 2)
			if err != nil || len(page.Entries) != 1 || page.Entries[0].AssetID != copies[order.titles[2]] || page.Entries[0].HasCover != (order.titles[2] == coveredTitle) {
				t.Errorf("second page (recent=%t) = %+v, want %q: %v", order.recent, page.Entries, order.titles[2], err)
			}
		}
		fullPage, err := credentials.ListEPUBs(ctx, access, OPDSAcquisitionFilter{}, 51, 0)
		if err != nil {
			t.Fatal(err)
		}
		byAsset := make(map[string]OPDSEntry, len(fullPage.Entries))
		for _, entry := range fullPage.Entries {
			byAsset[entry.AssetID] = entry
		}
		// Author-role rows only, ordered by sort name then author ID; the
		// editor row must stay out of the catalog.
		if got := byAsset[copies[coveredTitle]].Authors; !slices.Equal(got, []string{"Iain Banks", "Ursula K. Le Guin"}) {
			t.Errorf("covered copy authors = %v, want author-role rows ordered by sort name", got)
		}
		if got := byAsset[copies[lowercaseTitle]].Authors; len(got) != 0 {
			t.Errorf("authorless copy authors = %v, want none", got)
		}
		// The query matches titles and author-role names (display or sort
		// spelling, any case) but never other roles or foreign libraries.
		if got := byAsset[copies[coveredTitle]].Description; got != "A curated description for the covered copy." {
			t.Errorf("covered copy description = %q, want the curated text", got)
		}
		if got := byAsset[copies[lowercaseTitle]].Description; got != "" {
			t.Errorf("descriptionless copy description = %q, want empty", got)
		}
		for _, tc := range []struct {
			query     string
			wantAsset string
		}{
			{"le guin", copies[coveredTitle]},
			{"BANKS, IAIN", copies[coveredTitle]},
			{"ursula k. le guin", copies[coveredTitle]},
			{lowercaseTitle, copies[lowercaseTitle]},
			// Curated descriptions match, any ASCII case; a description
			// word never matches a copy with no curated description.
			{"curated description", copies[coveredTitle]},
			{"CURATED", copies[coveredTitle]},
			{"covered copy.", copies[coveredTitle]},
			{"Skip Me", ""},
		} {
			t.Run("search "+tc.query, func(t *testing.T) {
				// The repository receives the query text the API handler
				// already trimmed; the padded-query trimming contract is
				// pinned end-to-end by the API search cases.
				page, err := credentials.ListEPUBs(ctx, access, OPDSAcquisitionFilter{TextQuery: tc.query}, 51, 0)
				if err != nil || (tc.wantAsset == "" && len(page.Entries) != 0) ||
					(tc.wantAsset != "" && (len(page.Entries) != 1 || page.Entries[0].AssetID != tc.wantAsset)) {
					t.Errorf("search %q returned %+v, %v, want %q", tc.query, page.Entries, err, tc.wantAsset)
				}
			})
		}
		// The feed timestamp covers the whole filtered catalog, not the page,
		// and it also moves when a book record is edited (description,
		// title, cover) without a new publication. The fixtures pin every
		// book's updated_at below so both terms are deterministic.
		if page, err := credentials.ListEPUBs(ctx, access, OPDSAcquisitionFilter{TextQuery: "no such work anywhere"}, 51, 0); err != nil ||
			len(page.Entries) != 0 || !page.FeedUpdated.Time.IsZero() {
			t.Errorf("empty filtered page returned %+v feed time %v: %v", page.Entries, page.FeedUpdated.Time, err)
		}
		const editedBookUpdatedAt = int64(1700200000000)
		// The lowercase-titled book is "edited" long after every fixture
		// publication, so the feed timestamp must follow the edit.
		editQuery := database.Dialect().RewritePlaceholders(`UPDATE books SET updated_at = ? WHERE title = ?`)
		//#nosec G701 -- fixed fixture SQL with a bound edit time and title
		if _, err := database.Writer().ExecContext(ctx, editQuery, models.FromUnixMilli(editedBookUpdatedAt), lowercaseTitle); err != nil {
			t.Fatal(err)
		}
		if page, err := credentials.ListEPUBs(ctx, access, OPDSAcquisitionFilter{CollectionID: collectionID}, 51, 0); err != nil ||
			page.FeedUpdated.Time.UnixMilli() != 1700000000000 {
			t.Errorf("collection feed updated = %v, want the collection's newest publication: %v", page.FeedUpdated.Time, err)
		}
		if page, err := credentials.ListEPUBs(ctx, access, OPDSAcquisitionFilter{}, 2, 0); err != nil ||
			page.FeedUpdated.Time.UnixMilli() != editedBookUpdatedAt {
			t.Errorf("catalog feed updated = %v, want the edited book's update time %d: %v", page.FeedUpdated.Time, editedBookUpdatedAt, err)
		}
		// An out-of-range page still carries the catalog-wide timestamp.
		if page, err := credentials.ListEPUBs(ctx, access, OPDSAcquisitionFilter{}, 2, 500); err != nil ||
			len(page.Entries) != 0 || page.FeedUpdated.Time.UnixMilli() != editedBookUpdatedAt {
			t.Errorf("out-of-range page returned %d entries and feed time %v, want the catalog timestamp %d: %v",
				len(page.Entries), page.FeedUpdated.Time, editedBookUpdatedAt, err)
		}
		// One book backing more entries than one query batch (500
		// placeholders) must read its authors once: the copies straddle
		// batches, and a per-batch read would append the names twice.
		const batchBookTitle = "One book, many copies"
		batchBookID, err := NewBookRepository(database).Create(ctx, &models.Book{Title: batchBookTitle, Source: "manual", LibraryID: libraryID})
		if err != nil {
			t.Fatal(err)
		}
		seedOPDSContractAuthor(batchBookID, "Batch Author", "Batch Author", "author")
		// Keep the batch book's edit time below the edited book's so the
		// catalog-wide assertions below stay deterministic.
		batchEditQuery := database.Dialect().RewritePlaceholders(`UPDATE books SET updated_at = ? WHERE id = ?`)
		//#nosec G701 -- fixed fixture SQL with a bound edit time and book ID
		if _, err := database.Writer().ExecContext(ctx, batchEditQuery, models.FromUnixMilli(1700100000000), batchBookID); err != nil {
			t.Fatal(err)
		}
		batchEditionRepo := NewEditionsRepository(database)
		for i := range maxBatchQueryParams + 20 {
			editionID, err := batchEditionRepo.Create(ctx, &models.Edition{BookID: batchBookID, Format: "epub", SourceID: fmt.Sprintf("batch-%04d", i)})
			if err != nil {
				t.Fatal(err)
			}
			assetID := uuid.NewString()
			now := models.Now()
			query := database.Dialect().RewritePlaceholders(`
				INSERT INTO storage_assets (id, library_id, edition_id, storage_key, provider, format,
					content_type, size_bytes, sha256, original_filename, scan_status, created_at, published_at,
					epub_cover_path, epub_cover_checked)
				VALUES (?, ?, ?, ?, 'local', 'epub', 'application/epub+zip', 1, ?, '', 'clean', ?, ?, ?, 1)`)
			//#nosec G701 -- fixed fixture SQL with bound asset, book scope, and timestamp values
			if _, err := database.Writer().ExecContext(ctx, query, assetID, libraryID, editionID, assetID+".epub",
				fmt.Sprintf("%x", sha256.Sum256([]byte(assetID))), now, models.FromUnixMilli(int64(1700100000000+i)), "Images/batch.png"); err != nil {
				t.Fatal(err)
			}
			// A koreader_documents row keeps the fixture copies out of the
			// unindexed-index queue the later assertions page through.
			indexed := database.Dialect().RewritePlaceholders(`INSERT INTO koreader_documents (library_id, document, asset_id) VALUES (?, ?, ?)`)
			//#nosec G701 -- fixed fixture SQL with bound library, document, and asset values
			if _, err := database.Writer().ExecContext(ctx, indexed, libraryID, fmt.Sprintf("%032x", i+1), assetID); err != nil {
				t.Fatal(err)
			}
		}
		batchPage, err := credentials.ListEPUBs(ctx, access, OPDSAcquisitionFilter{TextQuery: batchBookTitle}, maxBatchQueryParams+50, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(batchPage.Entries) != maxBatchQueryParams+20 {
			t.Fatalf("batch-straddle page returned %d entries, want %d", len(batchPage.Entries), maxBatchQueryParams+20)
		}
		// The newest batch copy is on a later page of the unfiltered catalog,
		// yet the filtered page, a two-copy page, and an out-of-range page
		// each carry their own catalog-wide timestamp, never a page-local
		// one.
		newestBatch := int64(1700100000000 + maxBatchQueryParams + 19)
		if batchPage.FeedUpdated.Time.UnixMilli() != newestBatch {
			t.Errorf("filtered feed updated = %v, want the batch's newest publication %d", batchPage.FeedUpdated.Time, newestBatch)
		}
		if tinyPage, err := credentials.ListEPUBs(ctx, access, OPDSAcquisitionFilter{}, 2, 0); err != nil ||
			tinyPage.FeedUpdated.Time.UnixMilli() != editedBookUpdatedAt {
			t.Errorf("two-copy page feed updated = %v, want the catalog-wide timestamp %d: %v", tinyPage.FeedUpdated.Time, editedBookUpdatedAt, err)
		}
		allCollections, err := credentials.ListCollections(ctx, access, 51, 0)
		if err != nil {
			t.Fatal(err)
		}
		var newestCollection models.UnixTime
		for _, collection := range allCollections.Collections {
			if collection.UpdatedAt.Time.After(newestCollection.Time) {
				newestCollection = collection.UpdatedAt
			}
		}
		if !allCollections.FeedUpdated.Time.Equal(newestCollection.Time) {
			t.Errorf("navigation feed updated = %v, want the newest collection edit %v", allCollections.FeedUpdated.Time, newestCollection.Time)
		}
		if firstCollectionPage, err := credentials.ListCollections(ctx, access, 1, 0); err != nil ||
			!firstCollectionPage.FeedUpdated.Time.Equal(newestCollection.Time) {
			t.Errorf("one-collection navigation page feed updated = %v, want %v: %v", firstCollectionPage.FeedUpdated.Time, newestCollection.Time, err)
		}
		if emptyNavigationPage, err := credentials.ListCollections(ctx, access, 1, 500); err != nil ||
			len(emptyNavigationPage.Collections) != 0 || !emptyNavigationPage.FeedUpdated.Time.Equal(newestCollection.Time) {
			t.Errorf("out-of-range navigation page returned %d collections and feed updated %v, want the newest collection edit %v: %v",
				len(emptyNavigationPage.Collections), emptyNavigationPage.FeedUpdated.Time, newestCollection.Time, err)
		}
		for _, entry := range batchPage.Entries {
			if !slices.Equal(entry.Authors, []string{"Batch Author"}) {
				t.Fatalf("straddled batch authors = %v for %s, want the single name exactly once", entry.Authors, entry.AssetID)
			}
		}
		for offset, id := range []int64{archivedID, collectionID} {
			pageOffset := len(baseline.Collections) + offset
			if rows, err := credentials.ListCollections(ctx, access, 1, pageOffset); err != nil ||
				len(rows.Collections) != 1 || rows.Collections[0].ID != id {
				t.Errorf("collection at offset %d = %+v, want ID %d: %v", pageOffset, rows, id, err)
			}
		}
		if page, err := credentials.ListEPUBs(ctx, access, OPDSAcquisitionFilter{CollectionID: collectionID}, 51, 0); err != nil ||
			page.CollectionName != "OPDS shelf" || len(page.Entries) != 1 || page.Entries[0].AssetID != copies[coveredTitle] ||
			page.Entries[0].Authors[0] != "Iain Banks" || !page.Entries[0].HasCover {
			t.Fatalf("collection acquisition page returned %+v: %v", page, err)
		}
		const document = "0dc9e426fac6aba8c4606eb84a247311"
		koReader, err := credentials.AuthenticateKOReader(ctx, koReaderHash)
		if err != nil || koReader != access || !koReader.ProgressSync {
			t.Fatalf("unexpected KOReader scope %+v: %v", koReader, err)
		}
		assetID := copies[coveredTitle]
		uploads := NewUploadSessionRepository(database)
		if media, err := uploads.GetOPDSPublishedEPUBMedia(ctx, assetID, access); err != nil || media.Title != coveredTitle {
			t.Fatalf("media lookup with the current credential returned %+v: %v", media, err)
		}
		testLegacyOPDSCoverQueue(t, uploads, access, copies[lowercaseTitle], copies[otherTitle])
		pending, err := uploads.UnindexedKOReaderEPUBIDs(ctx, "")
		if err != nil || !slices.Contains(pending, assetID) {
			t.Fatalf("legacy index queue omitted an unindexed copy: %v, %v", pending, err)
		}
		media, err := uploads.GetUnindexedKOReaderEPUB(ctx, assetID)
		if err != nil || media.SHA256 != assetSHA256 || media.LibraryID != libraryID {
			t.Fatalf("legacy index snapshot = %+v: %v", media, err)
		}
		changed := media
		changed.SHA256 = strings.Repeat("f", 64)
		if err := uploads.IndexKOReaderEPUB(ctx, assetID, changed, document); err != nil {
			t.Fatal(err)
		}
		if _, err := uploads.GetUnindexedKOReaderEPUB(ctx, assetID); err != nil {
			t.Fatalf("an outdated hash claimed the published version: %v", err)
		}
		if err := uploads.IndexKOReaderEPUB(ctx, assetID, media, document); err != nil {
			t.Fatal(err)
		}
		if _, err := uploads.GetUnindexedKOReaderEPUB(ctx, assetID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("verified published copy remains unindexed: %v", err)
		}
		if _, err := credentials.GetKOReaderPosition(ctx, koReader, document); !errors.Is(err, ErrKOReaderIndexPending) {
			t.Fatalf("partially indexed library returned %v, want indexing pending", err)
		}
		for title, checksum := range map[string]string{
			coveredTitle:   document,
			lowercaseTitle: "11111111111111111111111111111111",
			otherTitle:     "22222222222222222222222222222222",
		} {
			if err := credentials.RegisterKOReaderDocument(ctx, access, copies[title], assetSHA256, checksum); err != nil {
				t.Fatal(err)
			}
		}
		position := models.KOReaderPosition{Locator: "/body/DocFragment[1]/body/p[2].1", Percentage: 0.5, Device: "First", DeviceID: "first"}
		initial, err := credentials.SaveKOReaderPosition(ctx, koReader, document, "first-update", "first-content", position)
		if err != nil || initial.Time.IsZero() {
			t.Fatalf("saving the initial position returned %v: %v", initial, err)
		}
		backward := models.KOReaderPosition{Locator: "/body/DocFragment[1]/body/p[1].0", Percentage: 0.2, Device: "Second", DeviceID: "second"}
		if _, err := credentials.SaveKOReaderPosition(ctx, koReader, document, "second-update", "second-content", backward); err != nil {
			t.Fatal(err)
		}
		replayed, err := credentials.SaveKOReaderPosition(ctx, koReader, document, "first-update", "first-content", position)
		if err != nil || !replayed.Time.Equal(initial.Time) {
			t.Fatalf("replay timestamp = %v, want %v: %v", replayed, initial, err)
		}
		if _, err := credentials.SaveKOReaderPosition(ctx, koReader, document, "first-update", "different-content", backward); !errors.Is(err, ErrKOReaderUpdateConflict) {
			t.Fatalf("reused update key returned %v, want conflict", err)
		}
		if actual, err := credentials.GetKOReaderPosition(ctx, koReader, document); err != nil ||
			actual.Locator != backward.Locator || actual.Percentage != backward.Percentage || actual.DeviceID != backward.DeviceID {
			t.Fatalf("position after replay %+v, want %+v: %v", actual, backward, err)
		}
		testKOReaderReceiptBudget(t, database, koReader, document, assetID, backward)
		readingStatus := NewReadingStatusRepository(database)
		owned, err := readingStatus.ExportKOReaderPositions(ctx, owner)
		if err != nil || len(owned) != 1 || owned[0].AssetID != assetID || owned[0].Locator != backward.Locator {
			t.Fatalf("owner's progress export = %+v: %v", owned, err)
		}
		if other, err := readingStatus.ExportKOReaderPositions(ctx, peer); err != nil || len(other) != 0 {
			t.Fatalf("peer's progress export = %+v: %v", other, err)
		}

		revoked := *membership
		revoked.Role = models.InvitationRoleRevoked
		if err := memberships.Upsert(ctx, &revoked); err != nil {
			t.Fatal(err)
		}
		if page, err := credentials.ListEPUBs(ctx, access, OPDSAcquisitionFilter{TextQuery: titleQuery}, 51, 0); !errors.Is(err, ErrNotFound) || len(page.Entries) != 0 {
			t.Errorf("catalog with a stale library grant returned %v, %v, want not found", page.Entries, err)
		}
		if rows, err := credentials.ListCollections(ctx, access, 51, 0); !errors.Is(err, ErrNotFound) || len(rows.Collections) != 0 {
			t.Errorf("collections with a stale library grant returned %+v, %v, want not found", rows, err)
		}
		if _, err := uploads.GetOPDSPublishedEPUBMedia(ctx, assetID, access); !errors.Is(err, ErrNotFound) {
			t.Errorf("media lookup with a stale library grant returned %v, want not found", err)
		}
		if _, err := credentials.GetKOReaderPosition(ctx, koReader, document); !errors.Is(err, ErrNotFound) {
			t.Fatalf("reading progress with a stale library grant returned %v, want not found", err)
		}
		if err := memberships.Upsert(ctx, membership); err != nil {
			t.Fatal(err)
		}
		if items, total, err := credentials.ListForUser(ctx, owner, 20, 0); err != nil || total != 1 || len(items) != 1 || items[0].ID != item.ID {
			t.Fatalf("listing the owner's credential returned %+v, total %d: %v", items, total, err)
		}
		if err := credentials.Revoke(ctx, item.ID, peer, 0); !errors.Is(err, ErrNotFound) {
			t.Fatalf("another user revoked the credential: %v", err)
		}
		if err := credentials.Revoke(ctx, item.ID, owner, 0); err != nil {
			t.Fatal(err)
		}
		if _, err := credentials.Authenticate(ctx, hash); !errors.Is(err, ErrNotFound) {
			t.Fatalf("revoked credential remained active: %v", err)
		}
		if _, err := credentials.SaveKOReaderPosition(ctx, koReader, document, "stale-update", "stale-content", position); !errors.Is(err, ErrNotFound) {
			t.Fatalf("updating progress with a revoked credential returned %v, want not found", err)
		}
		if page, err := credentials.ListEPUBs(ctx, access, OPDSAcquisitionFilter{TextQuery: titleQuery}, 51, 0); !errors.Is(err, ErrNotFound) || len(page.Entries) != 0 {
			t.Errorf("catalog with a stale credential returned %v, %v, want not found", page.Entries, err)
		}
		for _, eventType := range []string{models.AuditEventOPDSCredentialIssued, models.AuditEventOPDSCredentialRevoked} {
			events, total, err := NewAuditEventRepository(database).List(ctx, AuditEventListFilter{
				EventType: eventType, ActorUserID: owner, LibraryID: libraryID,
			})
			if err != nil || total != 1 || len(events) != 1 || events[0].TargetID != item.ID || events[0].TargetType != models.AuditTargetOPDSCredential ||
				events[0].Metadata["progressSync"] != "true" {
				t.Fatalf("unexpected %s audit result %+v, total %d: %v", eventType, events, total, err)
			}
		}

		item.ID = "00000000-0000-4000-8000-000000000003"
		if err := credentials.Issue(ctx, item, owner, 0, hash, ""); err != nil {
			t.Fatal(err)
		}
		newerAt := models.UnixTime{Time: item.CreatedAt.Time.Add(time.Second)}
		higher := models.OPDSCredential{ID: "00000000-0000-4000-8000-000000000002", Label: item.Label, LibraryID: libraryID, CreatedAt: newerAt}
		lower := models.OPDSCredential{ID: "00000000-0000-4000-8000-000000000001", Label: item.Label, LibraryID: libraryID, CreatedAt: newerAt}
		for _, duplicate := range []models.OPDSCredential{lower, higher} {
			duplicateHash, err := models.HashOPDSCredential("fixture-" + duplicate.ID)
			if err != nil {
				t.Fatal(err)
			}
			if err := credentials.Issue(ctx, duplicate, owner, 0, duplicateHash, ""); err != nil {
				t.Fatal(err)
			}
		}
		for offset, expected := range []string{higher.ID, lower.ID, item.ID} {
			items, total, err := credentials.ListForUser(ctx, owner, 1, offset)
			if err != nil || total != 3 || len(items) != 1 || items[0].ID != expected {
				t.Fatalf("credential offset %d returned %+v, total %d, want %s: %v", offset, items, total, expected, err)
			}
		}
		if _, err := uploads.GetOPDSPublishedEPUBMedia(ctx, assetID, access); !errors.Is(err, ErrNotFound) {
			t.Errorf("media lookup with a revoked credential and other active devices returned %v, want not found", err)
		}
		if media, err := uploads.GetPublishedEPUBMedia(ctx, assetID, owner); err != nil || media.Title != coveredTitle {
			t.Fatalf("web media lookup after device revocation returned %+v: %v", media, err)
		}
		replacementAccess, err := credentials.Authenticate(ctx, hash)
		if err != nil || replacementAccess.CredentialID == access.CredentialID {
			t.Fatalf("authenticating the replacement device returned %+v: %v", replacementAccess, err)
		}
		if media, err := uploads.GetOPDSPublishedEPUBMedia(ctx, assetID, replacementAccess); err != nil || media.Title != coveredTitle {
			t.Fatalf("media lookup with a replacement credential returned %+v: %v", media, err)
		}
		if result, err := users.DeactivateAndRevokeSessionsGuardingLastActiveAdmin(ctx, owner, models.Now()); err != nil || !result.Deactivated {
			t.Fatalf("deactivating the credential owner: %+v, %v", result, err)
		}
		if items, total, err := credentials.ListForUser(ctx, owner, 20, 0); err != nil || total != 0 || len(items) != 0 {
			t.Fatalf("deactivation left credentials behind: %+v, %d, %v", items, total, err)
		}
		// An older cleanup worker can remove the source row without knowing about derived covers.
		orphan := copies[otherTitle]
		remove := database.Dialect().RewritePlaceholders(`DELETE FROM storage_assets WHERE id = ?`)
		//#nosec G701 -- fixed fixture SQL with a bound asset ID
		if _, err := database.Writer().ExecContext(ctx, remove, orphan); err != nil {
			t.Fatal(err)
		}
		if got, err := uploads.OrphanedGeneratedEPUBCoverIDs(ctx, ""); err != nil || !slices.Contains(got, orphan) {
			t.Fatalf("older cleanup lost the generated cover's ownership record: %v, %v", got, err)
		}
	})
}

func testLegacyOPDSCoverQueue(t *testing.T, uploads *UploadSessionRepository, access OPDSAccess, covered, coverless string) {
	t.Helper()
	ctx := t.Context()
	database := uploads.db
	d := database.Dialect()
	assertPending := func(want ...string) {
		t.Helper()
		slices.Sort(want)
		got, err := uploads.PendingEPUBCoverIDs(ctx, "")
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("pending legacy covers = %v, want %v: %v", got, want, err)
		}
	}
	// Simulate an older reader finishing its check on an EPUB with a newer raster cover.
	if _, err := database.Writer().ExecContext(ctx, d.RewritePlaceholders(
		`UPDATE storage_assets SET epub_cover_checked = 1 WHERE id = ?`), covered); err != nil {
		t.Fatal(err)
	}
	assertPending(covered, coverless)
	media, err := uploads.GetPendingEPUBCover(ctx, covered)
	if err != nil {
		t.Fatal(err)
	}
	stale := media
	stale.SHA256 = strings.Repeat("f", 64)
	paths := EPUBCoverPaths{Extended: "legacy cover.webp"}
	if err := uploads.FinishEPUBCoverIndex(ctx, covered, stale, paths, ""); err != nil {
		t.Fatal(err)
	}
	assertPending(covered, coverless)
	if err := uploads.FinishEPUBCoverIndex(ctx, covered, media, paths, "fedcba0123456789fedcba0123456789fedcba0123456789fedcba0123456789"); err != nil {
		t.Fatal(err)
	}
	if err := uploads.FinishEPUBCoverIndex(ctx, covered, media, EPUBCoverPaths{Legacy: "stale result.jpg"}, ""); err != nil {
		t.Fatal(err)
	}
	assertPending(coverless)
	if _, err := uploads.GetPendingEPUBCover(ctx, covered); !errors.Is(err, ErrNotFound) {
		t.Fatalf("completed cover was available for reprocessing: %v", err)
	}
	var legacyPath string
	var legacyChecked int
	if err := database.Reader().QueryRowContext(ctx, d.RewritePlaceholders(
		`SELECT epub_cover_path, epub_cover_checked FROM storage_assets WHERE id = ?`), covered).
		Scan(&legacyPath, &legacyChecked); err != nil || legacyPath != "" || legacyChecked != 1 {
		t.Fatalf("old reader's cover result = %q, checked=%d: %v", legacyPath, legacyChecked, err)
	}
	if got, err := uploads.GetOPDSPublishedEPUBMedia(ctx, covered, access); err != nil || got.CoverPath != paths.Extended {
		t.Fatalf("new reader's cover result = %q, want %q: %v", got.CoverPath, paths.Extended, err)
	}
	page, err := NewOPDSRepository(database).ListEPUBs(ctx, access, OPDSAcquisitionFilter{}, 51, 0)
	if err != nil || !slices.ContainsFunc(page.Entries, func(item OPDSEntry) bool {
		return item.AssetID == covered && item.HasCover
	}) {
		t.Fatalf("new reader's catalog omitted the raster cover: %+v, %v", page.Entries, err)
	}
	media, err = uploads.GetPendingEPUBCover(ctx, coverless)
	if err != nil {
		t.Fatal(err)
	}
	if err := uploads.FinishEPUBCoverIndex(ctx, coverless, media, EPUBCoverPaths{}, ""); err != nil {
		t.Fatal(err)
	}
	assertPending()
	media, err = uploads.ReserveGeneratedEPUBCover(ctx, coverless)
	if err != nil || media.Title == "" {
		t.Fatalf("reserving generated cover returned %+v: %v", media, err)
	}
	if _, err := uploads.ReserveGeneratedEPUBCover(ctx, covered); !errors.Is(err, ErrNotFound) {
		t.Fatalf("embedded cover available for generation: %v", err)
	}
	stale = media
	stale.SHA256 = strings.Repeat("f", 64)
	coverSHA256 := strings.Repeat("a", 64)
	if err := uploads.FinishGeneratedEPUBCover(ctx, coverless, stale, coverSHA256); err != nil {
		t.Fatal(err)
	}
	if got, err := uploads.GetOPDSPublishedEPUBMedia(ctx, coverless, access); err != nil || got.GeneratedCoverSHA256 != "" {
		t.Fatalf("an outdated hash exposed generated cover: %+v, %v", got, err)
	}
	if err := uploads.FinishGeneratedEPUBCover(ctx, coverless, media, coverSHA256); err != nil {
		t.Fatal(err)
	}
	if got, err := uploads.GetOPDSPublishedEPUBMedia(ctx, coverless, access); err != nil || got.GeneratedCoverSHA256 != coverSHA256 {
		t.Fatalf("finished generated cover absent: %+v, %v", got, err)
	}
	if got, err := uploads.PendingGeneratedEPUBCoverIDs(ctx, ""); err != nil || slices.Contains(got, coverless) {
		t.Fatalf("finished generated cover remains queued: %v, %v", got, err)
	}
}
