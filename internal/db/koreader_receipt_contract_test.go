package db

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func testKOReaderReceiptBudget(t *testing.T, database *DB, access OPDSAccess, document, assetID string, current models.KOReaderPosition) {
	t.Helper()
	ctx := t.Context()
	repo := NewOPDSRepository(database)
	const burst, stockQueue = 16, 200
	errorsInBurst := make(chan error, burst)
	for n := range burst {
		go func() {
			key := fmt.Sprintf("quota-%d", n)
			_, err := repo.SaveKOReaderPosition(ctx, access, document, key, key, current)
			errorsInBurst <- err
		}()
	}
	for range burst {
		if err := <-errorsInBurst; err != nil {
			t.Errorf("same-reader concurrent update within the stock queue: %v", err)
		}
	}
	if t.Failed() {
		t.FailNow()
	}
	for n := burst; n < stockQueue; n++ {
		key := fmt.Sprintf("quota-%d", n)
		if _, err := repo.SaveKOReaderPosition(ctx, access, document, key, key, current); err != nil {
			t.Fatalf("recording receipt %d of a full stock queue: %v", n, err)
		}
	}
	now := models.Now()
	fill := database.Dialect().RewritePlaceholders(`
		WITH RECURSIVE numbers(n) AS (
			SELECT 1 UNION ALL SELECT n + 1 FROM numbers WHERE n < ?
		)
		INSERT INTO koreader_receipts (user_id, asset_id, update_key, payload_hash, updated_at)
		SELECT ?, ?, 'previous-update-' || CAST(n AS TEXT), 'previous-update', ? FROM numbers`)
	//#nosec G701 -- fixture SQL is fixed and the count, user, asset and time are bound
	if _, err := database.Writer().ExecContext(ctx, fill, maxKOReaderUpdatesPerDay-stockQueue-2, access.UserID, assetID, now); err != nil {
		t.Fatal(err)
	}
	rejected := current
	rejected.Locator = "/body/Rejected"
	if _, err := repo.SaveKOReaderPosition(ctx, access, document, "over-budget", "over-budget", rejected); !errors.Is(err, ErrKOReaderUpdateLimit) {
		t.Fatalf("over-budget update returned %v, want a rate limit", err)
	}
	if _, err := repo.SaveKOReaderPosition(ctx, access, document, "quota-0", "quota-0", current); err != nil {
		t.Fatalf("replay at the reader's limit returned %v, want success", err)
	}
	if got, err := repo.GetKOReaderPosition(ctx, access, document); err != nil || got.Locator != current.Locator {
		t.Fatalf("over-budget update changed the reader's position to %+v: %v", got, err)
	}

	insert := database.Dialect().RewritePlaceholders(`INSERT INTO koreader_receipts
		(user_id, asset_id, update_key, payload_hash, updated_at) VALUES (?, ?, 'expired', 'expired', ?)`)
	//#nosec G701 -- fixture SQL is fixed and its owner, asset and timestamp are bound
	if _, err := database.Writer().ExecContext(ctx, insert, access.UserID, assetID, now.Time.Add(-koReaderReceiptRetention-time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if count, err := repo.PruneKOReaderReceipts(ctx, now); err != nil || count != 1 {
		t.Fatalf("receipt pruning removed %d records, want only the expired receipt: %v", count, err)
	}
	if got, err := repo.GetKOReaderPosition(ctx, access, document); err != nil || got.Locator != current.Locator {
		t.Fatalf("receipt pruning changed the reader's position to %+v: %v", got, err)
	}
}
