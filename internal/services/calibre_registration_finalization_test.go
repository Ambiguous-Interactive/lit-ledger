package services

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

type panicOnceCalibreSnapshotContext struct {
	context.Context
	once sync.Once
}

func (ctx *panicOnceCalibreSnapshotContext) Err() error {
	ctx.once.Do(func() { panic("snapshot test panic") })
	return ctx.Context.Err()
}

func TestCalibreSnapshotPanicFinalizesFailedLog(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	database := newServiceDBContractSQLiteDB(t, "calibre_snapshot_panic")
	repo := db.NewCalibreRepository(database)
	svc := &CalibreSyncService{calibreRepo: repo}
	library := &models.CalibreLibrary{Name: "Library", LibraryPath: t.TempDir(), IsActive: true}
	id, err := repo.CreateLibrary(ctx, library)
	if err != nil {
		t.Fatal(err)
	}
	log := &models.CalibreSyncLog{LibraryID: id, Status: "running"}
	if _, err := repo.CreateSyncLog(ctx, log); err != nil {
		t.Fatal(err)
	}

	snapshotCtx := &panicOnceCalibreSnapshotContext{Context: ctx}
	err = svc.finishCalibreSync(snapshotCtx, &calibreSyncRun{log: log}, &calibreSyncSnapshot{}, nil)
	if err == nil || !strings.Contains(err.Error(), "panic publishing Calibre sync snapshot: snapshot test panic") {
		t.Fatalf("finalizing sync returned %v, want snapshot panic", err)
	}

	stored, err := svc.GetSyncStatus(ctx, id)
	if err != nil || stored.Status != "failed" || !strings.Contains(stored.ErrorMessage, "snapshot test panic") {
		t.Fatalf("persisted sync status = %+v, %v", stored, err)
	}
}
