package dialect_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"path/filepath"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
)

func TestWithSQLiteFullSynchronousRestoresAfterCancellation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name           string
		setting        string
		prior, durable int
	}{
		{"off", "PRAGMA synchronous = OFF", 0, 2},
		{"normal", "PRAGMA synchronous = NORMAL", 1, 2},
		{"extra", "PRAGMA synchronous = EXTRA", 3, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			database, err := db.NewDB(filepath.Join(t.TempDir(), "durability.db"), 1)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = database.Close() })
			ctx := t.Context()
			conn, err := database.Writer().Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = conn.Close() }()
			if _, err := conn.ExecContext(ctx, tc.setting); err != nil {
				t.Fatal(err)
			}
			requestContext, cancel := context.WithCancel(ctx)
			defer cancel()
			durable, err := dialect.WithSQLiteFullSynchronous(requestContext, conn, func() (int, error) {
				var setting int
				if err := conn.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&setting); err != nil {
					return 0, err
				}
				cancel()
				return setting, requestContext.Err()
			})
			if durable != tc.durable || !errors.Is(err, context.Canceled) {
				t.Fatalf("callback used setting %d and returned %v, want %d and cancellation", durable, err, tc.durable)
			}
			var restored int
			if err := conn.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&restored); err != nil {
				t.Fatal(err)
			}
			if restored != tc.prior {
				t.Fatalf("next writer sees setting %d, want %d", restored, tc.prior)
			}
		})
	}
}

func TestWithSQLiteFullSynchronousRejectsUnsafeConnection(t *testing.T) {
	t.Parallel()
	database, err := db.NewDB(filepath.Join(t.TempDir(), "unusable.db"), 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	ctx := t.Context()
	conn, err := database.Writer().Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, "PRAGMA synchronous = NORMAL"); err != nil {
		t.Fatal(err)
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, settingErr := dialect.WithSQLiteFullSynchronous(ctx, conn, func() (int, error) {
		t.Error("publication ran before FULL synchronization could be set")
		return 0, nil
	})
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if settingErr == nil {
		t.Fatal("an active SQLite transaction allowed a sync setting change")
	}

	// Begin at the driver boundary so the reset encounters a live
	// transaction without database/sql holding the connection for a Tx.
	_, err = dialect.WithSQLiteFullSynchronous(ctx, conn, func() (int, error) {
		return 0, conn.Raw(func(raw any) error {
			_, err := raw.(driver.ConnBeginTx).BeginTx(ctx, driver.TxOptions{})
			return err
		})
	})
	if err == nil {
		t.Fatal("failed restoration was not reported")
	}
	_, err = dialect.WithSQLiteFullSynchronous(ctx, conn, func() (int, error) {
		t.Error("publication ran on a discarded connection")
		return 0, nil
	})
	if !errors.Is(err, sql.ErrConnDone) {
		t.Fatalf("discarded connection returned %v, want ErrConnDone", err)
	}
}
