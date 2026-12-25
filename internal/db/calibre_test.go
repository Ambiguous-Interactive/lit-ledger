package db

import (
	"context"
	"errors"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestCalibreRepository_CreateLibrary(t *testing.T) {
	t.Parallel()

	t.Run("successful creation", func(t *testing.T) {
		t.Parallel()

		database := newTestDBWithMigrations(t)
		repo := NewCalibreRepository(database)
		ctx := context.Background()

		lib := &models.CalibreLibrary{
			Name:        "My Calibre Library",
			LibraryPath: "/home/user/Calibre Library",
			IsActive:    true,
		}

		id, err := repo.CreateLibrary(ctx, lib)
		if err != nil {
			t.Fatalf("CreateLibrary() returned unexpected error: %v", err)
		}
		if id <= 0 {
			t.Errorf("CreateLibrary() returned id = %d, want > 0", id)
		}
		if lib.ID != id {
			t.Errorf("lib.ID = %d, want %d", lib.ID, id)
		}
		if lib.CreatedAt.Time.IsZero() {
			t.Error("lib.CreatedAt is zero, want non-zero")
		}
		if lib.UpdatedAt.Time.IsZero() {
			t.Error("lib.UpdatedAt is zero, want non-zero")
		}
	})

	t.Run("duplicate path error", func(t *testing.T) {
		t.Parallel()

		database := newTestDBWithMigrations(t)
		repo := NewCalibreRepository(database)
		ctx := context.Background()

		lib := &models.CalibreLibrary{
			Name:        "Library A",
			LibraryPath: "/home/user/Calibre Library",
			IsActive:    true,
		}

		_, err := repo.CreateLibrary(ctx, lib)
		if err != nil {
			t.Fatalf("CreateLibrary() first call returned unexpected error: %v", err)
		}

		dup := &models.CalibreLibrary{
			Name:        "Library B",
			LibraryPath: "/home/user/Calibre Library",
			IsActive:    true,
		}

		_, err = repo.CreateLibrary(ctx, dup)
		if err == nil {
			t.Fatal("CreateLibrary() with duplicate path should return error")
		}
	})
}

func TestCalibreRepository_GetLibrary(t *testing.T) {
	t.Parallel()

	t.Run("found", func(t *testing.T) {
		t.Parallel()

		database := newTestDBWithMigrations(t)
		repo := NewCalibreRepository(database)
		ctx := context.Background()

		lib := &models.CalibreLibrary{
			Name:        "Test Library",
			LibraryPath: "/test/path",
			IsActive:    true,
		}

		id, err := repo.CreateLibrary(ctx, lib)
		if err != nil {
			t.Fatalf("CreateLibrary() returned unexpected error: %v", err)
		}

		got, err := repo.GetLibrary(ctx, id)
		if err != nil {
			t.Fatalf("GetLibrary() returned unexpected error: %v", err)
		}
		if got == nil {
			t.Fatal("GetLibrary() returned nil, want non-nil")
		}
		if got != nil && got.ID != id {
			t.Errorf("got.ID = %d, want %d", got.ID, id)
		}
		if got != nil && got.Name != "Test Library" {
			t.Errorf("got.Name = %q, want %q", got.Name, "Test Library")
		}
		if got != nil && got.LibraryPath != "/test/path" {
			t.Errorf("got.LibraryPath = %q, want %q", got.LibraryPath, "/test/path")
		}
		if got != nil && !got.IsActive {
			t.Error("got.IsActive = false, want true")
		}
	})

	t.Run("not found", func(t *testing.T) {
		t.Parallel()

		database := newTestDBWithMigrations(t)
		repo := NewCalibreRepository(database)
		ctx := context.Background()

		_, err := repo.GetLibrary(ctx, 99999)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("GetLibrary() error = %v, want ErrNotFound", err)
		}
	})
}

func TestCalibreRepository_GetLibraryByPath(t *testing.T) {
	t.Parallel()

	t.Run("found", func(t *testing.T) {
		t.Parallel()

		database := newTestDBWithMigrations(t)
		repo := NewCalibreRepository(database)
		ctx := context.Background()

		lib := &models.CalibreLibrary{
			Name:        "Path Lookup Library",
			LibraryPath: "/unique/test/path",
			IsActive:    true,
		}

		_, err := repo.CreateLibrary(ctx, lib)
		if err != nil {
			t.Fatalf("CreateLibrary() returned unexpected error: %v", err)
		}

		got, err := repo.GetLibraryByPath(ctx, "/unique/test/path")
		if err != nil {
			t.Fatalf("GetLibraryByPath() returned unexpected error: %v", err)
		}
		if got == nil {
			t.Fatal("GetLibraryByPath() returned nil, want non-nil")
		}
		if got != nil && got.Name != "Path Lookup Library" {
			t.Errorf("got.Name = %q, want %q", got.Name, "Path Lookup Library")
		}
	})

	t.Run("not found", func(t *testing.T) {
		t.Parallel()

		database := newTestDBWithMigrations(t)
		repo := NewCalibreRepository(database)
		ctx := context.Background()

		_, err := repo.GetLibraryByPath(ctx, "/nonexistent/path")
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("GetLibraryByPath() error = %v, want ErrNotFound", err)
		}
	})
}

func TestCalibreRepository_ListLibraries(t *testing.T) {
	t.Parallel()

	t.Run("empty", func(t *testing.T) {
		t.Parallel()

		database := newTestDBWithMigrations(t)
		repo := NewCalibreRepository(database)
		ctx := context.Background()

		libs, err := repo.ListLibraries(ctx)
		if err != nil {
			t.Fatalf("ListLibraries() returned unexpected error: %v", err)
		}
		if len(libs) != 0 {
			t.Errorf("ListLibraries() returned %d libraries, want 0", len(libs))
		}
	})

	t.Run("with entries", func(t *testing.T) {
		t.Parallel()

		database := newTestDBWithMigrations(t)
		repo := NewCalibreRepository(database)
		ctx := context.Background()

		for i, name := range []string{"Library A", "Library B", "Library C"} {
			lib := &models.CalibreLibrary{
				Name:        name,
				LibraryPath: "/test/path/" + string(rune('a'+i)),
				IsActive:    true,
			}
			if _, err := repo.CreateLibrary(ctx, lib); err != nil {
				t.Fatalf("CreateLibrary(%q) returned unexpected error: %v", name, err)
			}
		}

		libs, err := repo.ListLibraries(ctx)
		if err != nil {
			t.Fatalf("ListLibraries() returned unexpected error: %v", err)
		}
		if len(libs) != 3 {
			t.Errorf("ListLibraries() returned %d libraries, want 3", len(libs))
		}
	})
}

func TestCalibreRepository_UpdateLibrary(t *testing.T) {
	t.Parallel()

	t.Run("successful update", func(t *testing.T) {
		t.Parallel()

		database := newTestDBWithMigrations(t)
		repo := NewCalibreRepository(database)
		ctx := context.Background()

		lib := &models.CalibreLibrary{
			Name:        "Original Name",
			LibraryPath: "/original/path",
			IsActive:    true,
		}

		id, err := repo.CreateLibrary(ctx, lib)
		if err != nil {
			t.Fatalf("CreateLibrary() returned unexpected error: %v", err)
		}

		lib.Name = "Updated Name"
		lib.IsActive = false

		if err := repo.UpdateLibrary(ctx, lib); err != nil {
			t.Fatalf("UpdateLibrary() returned unexpected error: %v", err)
		}

		got, err := repo.GetLibrary(ctx, id)
		if err != nil {
			t.Fatalf("GetLibrary() returned unexpected error: %v", err)
		}
		if got.Name != "Updated Name" {
			t.Errorf("got.Name = %q, want %q", got.Name, "Updated Name")
		}
		if got.IsActive {
			t.Error("got.IsActive = true, want false")
		}
	})

	t.Run("not found", func(t *testing.T) {
		t.Parallel()

		database := newTestDBWithMigrations(t)
		repo := NewCalibreRepository(database)
		ctx := context.Background()

		lib := &models.CalibreLibrary{
			ID:          99999,
			Name:        "Nonexistent",
			LibraryPath: "/nonexistent",
		}

		err := repo.UpdateLibrary(ctx, lib)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("UpdateLibrary() error = %v, want ErrNotFound", err)
		}
	})
}

func TestCalibreRepositoryDeleteRollsBackSourceArchive(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		trigger string
	}{
		{
			name: "archive failure",
			trigger: `CREATE TRIGGER reject_calibre_archive BEFORE INSERT ON calibre_source_keys
				BEGIN SELECT RAISE(ABORT, 'injected source archive failure'); END`,
		},
		{
			name: "registration deletion failure",
			trigger: `CREATE TRIGGER reject_calibre_unregistration BEFORE DELETE ON calibre_libraries
				BEGIN SELECT RAISE(ABORT, 'injected registration deletion failure'); END`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			database := newTestDBWithMigrations(t)
			repo := NewCalibreRepository(database)
			books := NewBookRepository(database)
			library := &models.CalibreLibrary{Name: "Source", LibraryPath: t.TempDir(), IsActive: true}
			if _, err := repo.CreateLibrary(ctx, library); err != nil {
				t.Fatal(err)
			}
			const title, uuid = "Retained book", "retained-source-uuid"
			bookID, err := books.Create(ctx, &models.Book{Title: title, Source: "calibre", LibraryID: library.OwnerLibraryID})
			if err != nil {
				t.Fatal(err)
			}
			mapping := &models.CalibreBookMapping{
				LibraryID: library.ID, CalibreBookID: 1, BookID: bookID, SourceBookUUID: uuid,
			}
			if _, err := repo.CreateBookMapping(ctx, mapping); err != nil {
				t.Fatal(err)
			}
			if _, _, _, _, err := repo.RefreshMappedBook(ctx, mapping.ID, library.LibraryPath, title, uuid, "", nil, CalibreSourceFields{}); err != nil {
				t.Fatal(err)
			}
			//#nosec G701 -- DDL comes from the fixed test cases above
			if _, err := database.Writer().ExecContext(ctx, tc.trigger); err != nil {
				t.Fatal(err)
			}
			if err := repo.DeleteLibrary(ctx, library.ID); err == nil {
				t.Fatal("unregister succeeded despite the injected failure")
			}
			if _, err := repo.GetBookMappingByCalibreID(ctx, library.ID, mapping.CalibreBookID); err != nil {
				t.Fatalf("unregister removed the original mapping: %v", err)
			}
			root, err := NormalizeCalibreSourceRoot(library.LibraryPath)
			if err != nil {
				t.Fatal(err)
			}
			key := CalibreSourceKey(root, mapping.CalibreBookID, uuid)
			if _, err := books.FindByCalibreSourceKey(ctx, library.OwnerLibraryID, key); !errors.Is(err, ErrNotFound) {
				t.Fatalf("unregister retained a partial source binding: %v", err)
			}
		})
	}
}

func TestCalibreRepository_DeleteLibrary(t *testing.T) {
	t.Parallel()

	t.Run("successful delete", func(t *testing.T) {
		t.Parallel()

		database := newTestDBWithMigrations(t)
		repo := NewCalibreRepository(database)
		ctx := context.Background()

		lib := &models.CalibreLibrary{
			Name:        "To Delete",
			LibraryPath: "/to/delete",
			IsActive:    true,
		}

		id, err := repo.CreateLibrary(ctx, lib)
		if err != nil {
			t.Fatalf("CreateLibrary() returned unexpected error: %v", err)
		}

		if err := repo.DeleteLibrary(ctx, id); err != nil {
			t.Fatalf("DeleteLibrary() returned unexpected error: %v", err)
		}

		_, err = repo.GetLibrary(ctx, id)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("GetLibrary() after delete error = %v, want ErrNotFound", err)
		}
	})

	t.Run("not found", func(t *testing.T) {
		t.Parallel()

		database := newTestDBWithMigrations(t)
		repo := NewCalibreRepository(database)
		ctx := context.Background()

		err := repo.DeleteLibrary(ctx, 99999)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("DeleteLibrary() error = %v, want ErrNotFound", err)
		}
	})
}

func TestCalibreRepository_SyncLog(t *testing.T) {
	t.Parallel()

	t.Run("create", func(t *testing.T) {
		t.Parallel()

		database := newTestDBWithMigrations(t)
		repo := NewCalibreRepository(database)
		ctx := context.Background()

		lib := &models.CalibreLibrary{
			Name:        "Sync Log Test Library",
			LibraryPath: "/sync/log/test",
			IsActive:    true,
		}
		libID, err := repo.CreateLibrary(ctx, lib)
		if err != nil {
			t.Fatalf("CreateLibrary() returned unexpected error: %v", err)
		}

		syncLog := &models.CalibreSyncLog{
			LibraryID: libID,
			Status:    "running",
		}

		logID, err := repo.CreateSyncLog(ctx, syncLog)
		if err != nil {
			t.Fatalf("CreateSyncLog() returned unexpected error: %v", err)
		}
		if logID <= 0 {
			t.Errorf("CreateSyncLog() returned id = %d, want > 0", logID)
		}
		if syncLog.ID != logID {
			t.Errorf("syncLog.ID = %d, want %d", syncLog.ID, logID)
		}
		if syncLog.StartedAt.Time.IsZero() {
			t.Error("syncLog.StartedAt is zero, want non-zero")
		}
	})

	t.Run("update", func(t *testing.T) {
		t.Parallel()

		database := newTestDBWithMigrations(t)
		repo := NewCalibreRepository(database)
		ctx := context.Background()

		lib := &models.CalibreLibrary{
			Name:        "Sync Update Library",
			LibraryPath: "/sync/update",
			IsActive:    true,
		}
		libID, err := repo.CreateLibrary(ctx, lib)
		if err != nil {
			t.Fatalf("CreateLibrary() returned unexpected error: %v", err)
		}

		syncLog := &models.CalibreSyncLog{
			LibraryID: libID,
		}
		logID, err := repo.CreateSyncLog(ctx, syncLog)
		if err != nil {
			t.Fatalf("CreateSyncLog() returned unexpected error: %v", err)
		}

		completedAt := models.Now()
		syncLog.Status = "completed"
		syncLog.BooksAdded = 5
		syncLog.BooksUpdated = 3
		syncLog.BooksSkipped = 2
		syncLog.CompletedAt = &completedAt

		if err := repo.UpdateSyncLog(ctx, syncLog); err != nil {
			t.Fatalf("UpdateSyncLog() returned unexpected error: %v", err)
		}

		// Verify by listing.
		logs, total, err := repo.ListSyncLogs(ctx, libID, 10, 0)
		if err != nil {
			t.Fatalf("ListSyncLogs() returned unexpected error: %v", err)
		}
		if total != 1 {
			t.Fatalf("ListSyncLogs() total = %d, want 1", total)
		}
		if len(logs) != 1 {
			t.Fatalf("ListSyncLogs() returned %d logs, want 1", len(logs))
		}
		if logs[0].ID != logID {
			t.Errorf("logs[0].ID = %d, want %d", logs[0].ID, logID)
		}
		if logs[0].Status != "completed" {
			t.Errorf("logs[0].Status = %q, want %q", logs[0].Status, "completed")
		}
		if logs[0].BooksAdded != 5 {
			t.Errorf("logs[0].BooksAdded = %d, want 5", logs[0].BooksAdded)
		}
		if logs[0].BooksUpdated != 3 {
			t.Errorf("logs[0].BooksUpdated = %d, want 3", logs[0].BooksUpdated)
		}
		if logs[0].BooksSkipped != 2 {
			t.Errorf("logs[0].BooksSkipped = %d, want 2", logs[0].BooksSkipped)
		}
		if logs[0].CompletedAt == nil {
			t.Error("logs[0].CompletedAt is nil, want non-nil")
		}
	})

	t.Run("list with pagination", func(t *testing.T) {
		t.Parallel()

		database := newTestDBWithMigrations(t)
		repo := NewCalibreRepository(database)
		ctx := context.Background()

		lib := &models.CalibreLibrary{
			Name:        "Pagination Library",
			LibraryPath: "/pagination/test",
			IsActive:    true,
		}
		libID, err := repo.CreateLibrary(ctx, lib)
		if err != nil {
			t.Fatalf("CreateLibrary() returned unexpected error: %v", err)
		}

		for i := 0; i < 5; i++ {
			syncLog := &models.CalibreSyncLog{
				LibraryID: libID,
				Status:    "completed",
			}
			if _, err := repo.CreateSyncLog(ctx, syncLog); err != nil {
				t.Fatalf("CreateSyncLog() #%d returned unexpected error: %v", i, err)
			}
		}

		tests := []struct {
			name      string
			limit     int
			offset    int
			wantCount int
			wantTotal int
		}{
			{
				name:      "all logs",
				limit:     10,
				offset:    0,
				wantCount: 5,
				wantTotal: 5,
			},
			{
				name:      "first page",
				limit:     2,
				offset:    0,
				wantCount: 2,
				wantTotal: 5,
			},
			{
				name:      "second page",
				limit:     2,
				offset:    2,
				wantCount: 2,
				wantTotal: 5,
			},
			{
				name:      "last page",
				limit:     2,
				offset:    4,
				wantCount: 1,
				wantTotal: 5,
			},
			{
				name:      "beyond range",
				limit:     10,
				offset:    10,
				wantCount: 0,
				wantTotal: 5,
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				logs, total, err := repo.ListSyncLogs(ctx, libID, tc.limit, tc.offset)
				if err != nil {
					t.Fatalf("ListSyncLogs(%d, %d) returned unexpected error: %v", tc.limit, tc.offset, err)
				}
				if len(logs) != tc.wantCount {
					t.Errorf("ListSyncLogs(%d, %d) returned %d logs, want %d", tc.limit, tc.offset, len(logs), tc.wantCount)
				}
				if total != tc.wantTotal {
					t.Errorf("ListSyncLogs(%d, %d) total = %d, want %d", tc.limit, tc.offset, total, tc.wantTotal)
				}
			})
		}
	})
}

func TestCalibreRepository_BookMappings(t *testing.T) {
	t.Parallel()

	t.Run("create", func(t *testing.T) {
		t.Parallel()

		database := newTestDBWithMigrations(t)
		calibreRepo := NewCalibreRepository(database)
		bookRepo := NewBookRepository(database)
		ctx := context.Background()

		lib := &models.CalibreLibrary{
			Name:        "Mapping Test Library",
			LibraryPath: "/mapping/test",
			IsActive:    true,
		}
		libID, err := calibreRepo.CreateLibrary(ctx, lib)
		if err != nil {
			t.Fatalf("CreateLibrary() returned unexpected error: %v", err)
		}

		book := &models.Book{Title: "Test Book for Mapping"}
		bookID, err := bookRepo.Create(ctx, book)
		if err != nil {
			t.Fatalf("Create() book returned unexpected error: %v", err)
		}

		mapping := &models.CalibreBookMapping{
			LibraryID:     libID,
			CalibreBookID: 42,
			BookID:        bookID,
		}
		mappingID, err := calibreRepo.CreateBookMapping(ctx, mapping)
		if err != nil {
			t.Fatalf("CreateBookMapping() returned unexpected error: %v", err)
		}
		if mappingID <= 0 {
			t.Errorf("CreateBookMapping() returned id = %d, want > 0", mappingID)
		}
		if mapping.ID != mappingID {
			t.Errorf("mapping.ID = %d, want %d", mapping.ID, mappingID)
		}
		if mapping.LastSyncAt.Time.IsZero() {
			t.Error("mapping.LastSyncAt is zero, want non-zero")
		}
	})

	t.Run("get by calibre ID", func(t *testing.T) {
		t.Parallel()

		database := newTestDBWithMigrations(t)
		calibreRepo := NewCalibreRepository(database)
		bookRepo := NewBookRepository(database)
		ctx := context.Background()

		lib := &models.CalibreLibrary{
			Name:        "Get By Calibre ID Library",
			LibraryPath: "/get/calibre/id",
			IsActive:    true,
		}
		libID, err := calibreRepo.CreateLibrary(ctx, lib)
		if err != nil {
			t.Fatalf("CreateLibrary() returned unexpected error: %v", err)
		}

		book := &models.Book{Title: "Calibre ID Test Book"}
		bookID, err := bookRepo.Create(ctx, book)
		if err != nil {
			t.Fatalf("Create() book returned unexpected error: %v", err)
		}

		mapping := &models.CalibreBookMapping{
			LibraryID:     libID,
			CalibreBookID: 100,
			BookID:        bookID,
		}
		if _, err := calibreRepo.CreateBookMapping(ctx, mapping); err != nil {
			t.Fatalf("CreateBookMapping() returned unexpected error: %v", err)
		}

		got, err := calibreRepo.GetBookMappingByCalibreID(ctx, libID, 100)
		if err != nil {
			t.Fatalf("GetBookMappingByCalibreID() returned unexpected error: %v", err)
		}
		if got.BookID != bookID {
			t.Errorf("got.BookID = %d, want %d", got.BookID, bookID)
		}
		if got.CalibreBookID != 100 {
			t.Errorf("got.CalibreBookID = %d, want 100", got.CalibreBookID)
		}

		_, err = calibreRepo.GetBookMappingByCalibreID(ctx, libID, 99999)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("GetBookMappingByCalibreID() for missing = %v, want ErrNotFound", err)
		}
	})

	t.Run("get by book ID", func(t *testing.T) {
		t.Parallel()

		database := newTestDBWithMigrations(t)
		calibreRepo := NewCalibreRepository(database)
		bookRepo := NewBookRepository(database)
		ctx := context.Background()

		lib := &models.CalibreLibrary{
			Name:        "Get By Book ID Library",
			LibraryPath: "/get/book/id",
			IsActive:    true,
		}
		libID, err := calibreRepo.CreateLibrary(ctx, lib)
		if err != nil {
			t.Fatalf("CreateLibrary() returned unexpected error: %v", err)
		}

		book := &models.Book{Title: "Book ID Test Book"}
		bookID, err := bookRepo.Create(ctx, book)
		if err != nil {
			t.Fatalf("Create() book returned unexpected error: %v", err)
		}

		mapping := &models.CalibreBookMapping{
			LibraryID:     libID,
			CalibreBookID: 200,
			BookID:        bookID,
		}
		if _, err := calibreRepo.CreateBookMapping(ctx, mapping); err != nil {
			t.Fatalf("CreateBookMapping() returned unexpected error: %v", err)
		}

		got, err := calibreRepo.GetBookMappingByBookID(ctx, bookID)
		if err != nil {
			t.Fatalf("GetBookMappingByBookID() returned unexpected error: %v", err)
		}
		if got.CalibreBookID != 200 {
			t.Errorf("got.CalibreBookID = %d, want 200", got.CalibreBookID)
		}

		_, err = calibreRepo.GetBookMappingByBookID(ctx, 99999)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("GetBookMappingByBookID() for missing = %v, want ErrNotFound", err)
		}
	})

	t.Run("list", func(t *testing.T) {
		t.Parallel()

		database := newTestDBWithMigrations(t)
		calibreRepo := NewCalibreRepository(database)
		bookRepo := NewBookRepository(database)
		ctx := context.Background()

		lib := &models.CalibreLibrary{
			Name:        "List Mappings Library",
			LibraryPath: "/list/mappings",
			IsActive:    true,
		}
		libID, err := calibreRepo.CreateLibrary(ctx, lib)
		if err != nil {
			t.Fatalf("CreateLibrary() returned unexpected error: %v", err)
		}

		for i := int64(1); i <= 3; i++ {
			book := &models.Book{Title: "List Mapping Book"}
			bookID, err := bookRepo.Create(ctx, book)
			if err != nil {
				t.Fatalf("Create() book returned unexpected error: %v", err)
			}

			mapping := &models.CalibreBookMapping{
				LibraryID:     libID,
				CalibreBookID: i * 10,
				BookID:        bookID,
			}
			if _, err := calibreRepo.CreateBookMapping(ctx, mapping); err != nil {
				t.Fatalf("CreateBookMapping() returned unexpected error: %v", err)
			}
		}

		mappings, err := calibreRepo.ListBookMappings(ctx, libID)
		if err != nil {
			t.Fatalf("ListBookMappings() returned unexpected error: %v", err)
		}
		if len(mappings) != 3 {
			t.Errorf("ListBookMappings() returned %d mappings, want 3", len(mappings))
		}
	})

	t.Run("delete", func(t *testing.T) {
		t.Parallel()

		database := newTestDBWithMigrations(t)
		calibreRepo := NewCalibreRepository(database)
		bookRepo := NewBookRepository(database)
		ctx := context.Background()

		lib := &models.CalibreLibrary{
			Name:        "Delete Mapping Library",
			LibraryPath: "/delete/mapping",
			IsActive:    true,
		}
		libID, err := calibreRepo.CreateLibrary(ctx, lib)
		if err != nil {
			t.Fatalf("CreateLibrary() returned unexpected error: %v", err)
		}

		book := &models.Book{Title: "Delete Mapping Book"}
		bookID, err := bookRepo.Create(ctx, book)
		if err != nil {
			t.Fatalf("Create() book returned unexpected error: %v", err)
		}

		mapping := &models.CalibreBookMapping{
			LibraryID:     libID,
			CalibreBookID: 300,
			BookID:        bookID,
		}
		mappingID, err := calibreRepo.CreateBookMapping(ctx, mapping)
		if err != nil {
			t.Fatalf("CreateBookMapping() returned unexpected error: %v", err)
		}

		if err := calibreRepo.DeleteBookMapping(ctx, mappingID); err != nil {
			t.Fatalf("DeleteBookMapping() returned unexpected error: %v", err)
		}

		_, err = calibreRepo.GetBookMappingByBookID(ctx, bookID)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("GetBookMappingByBookID() after delete = %v, want ErrNotFound", err)
		}

		// Delete non-existent mapping.
		err = calibreRepo.DeleteBookMapping(ctx, 99999)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("DeleteBookMapping() for missing = %v, want ErrNotFound", err)
		}
	})
}
