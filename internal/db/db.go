// Package db provides SQLite connection management with separate reader and writer pools.
package db

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"

	"github.com/mattn/go-sqlite3"
)

const driverName = "sqlite3_alex"
const ownerOnlyDirPerm = 0o700

var registerOnce sync.Once

func registerDriver() {
	registerOnce.Do(func() {
		sql.Register(driverName, &sqlite3.SQLiteDriver{
			ConnectHook: func(conn *sqlite3.SQLiteConn) error {
				pragmas := []string{
					"PRAGMA journal_mode = WAL",
					"PRAGMA synchronous = NORMAL",
					"PRAGMA busy_timeout = 5000",
					"PRAGMA cache_size = -32768",
					"PRAGMA foreign_keys = ON",
					"PRAGMA temp_store = MEMORY",
					"PRAGMA mmap_size = 268435456",
				}
				for _, p := range pragmas {
					if _, err := conn.Exec(p, nil); err != nil {
						return fmt.Errorf("executing %q: %w", p, err)
					}
				}
				return nil
			},
		})
	})
}

// DB holds separate SQLite connection pools for reading and writing.
type DB struct {
	writer *sql.DB
	reader *sql.DB
}

// NewDB opens a SQLite database at dbPath with a single-connection writer pool
// and a reader pool sized to the given number of readers.
func NewDB(dbPath string, readers int) (*DB, error) {
	registerDriver()

	// Ensure database paths are usable even when callers bypass config.Load().
	if err := os.MkdirAll(filepath.Dir(dbPath), ownerOnlyDirPerm); err != nil {
		return nil, fmt.Errorf("creating database parent directory for %q with mode %04o: %w", dbPath, ownerOnlyDirPerm, err)
	}

	writeDSN := dbPath + "?_txlock=immediate"
	writer, err := sql.Open(driverName, writeDSN)
	if err != nil {
		return nil, fmt.Errorf("opening writer db: %w", err)
	}
	writer.SetMaxOpenConns(1)

	readDSN := dbPath + "?_query_only=true"
	reader, err := sql.Open(driverName, readDSN)
	if err != nil {
		closeErr := writer.Close()
		return nil, fmt.Errorf("opening reader db: %w", errors.Join(err, closeErr))
	}
	reader.SetMaxOpenConns(readers)
	reader.SetMaxIdleConns(readers)

	return &DB{writer: writer, reader: reader}, nil
}

// Writer returns the single-connection writer pool.
func (db *DB) Writer() *sql.DB {
	return db.writer
}

// Reader returns the multi-connection reader pool.
func (db *DB) Reader() *sql.DB {
	return db.reader
}

// Close runs PRAGMA optimize on the writer and closes both connection pools.
func (db *DB) Close() error {
	if _, err := db.writer.Exec("PRAGMA optimize"); err != nil {
		log.Printf("warning: PRAGMA optimize failed: %v", err)
	}
	return errors.Join(db.writer.Close(), db.reader.Close())
}
