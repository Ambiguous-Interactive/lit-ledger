// Package db provides SQLite connection management with separate reader and writer pools.
package db

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	// Centralize SQLite driver registration in internal/db.
	_ "modernc.org/sqlite"
)

const driverName = "sqlite"
const ownerOnlyDirPerm = 0o700

// DriverName returns the SQLite driver name used in this repository.
func DriverName() string {
	return driverName
}

func buildDSN(dbPath string, queryOnly bool) string {
	params := []string{
		"_pragma=journal_mode(WAL)",
		"_pragma=synchronous(NORMAL)",
		"_pragma=busy_timeout(5000)",
		"_pragma=cache_size(-32768)",
		"_pragma=foreign_keys(ON)",
		"_pragma=temp_store(MEMORY)",
		"_pragma=mmap_size(268435456)",
	}
	if queryOnly {
		params = append(params, "_pragma=query_only(ON)")
	} else {
		// Keep write transactions in IMMEDIATE mode to reduce lock-upgrade races.
		params = append(params, "_txlock=immediate")
	}

	return dbPath + "?" + strings.Join(params, "&")
}

// DB holds separate SQLite connection pools for reading and writing.
type DB struct {
	writer *sql.DB
	reader *sql.DB
}

// NewDB opens a SQLite database at dbPath with a single-connection writer pool
// and a reader pool sized to the given number of readers.
func NewDB(dbPath string, readers int) (*DB, error) {
	// Ensure database paths are usable even when callers bypass config.Load().
	if err := os.MkdirAll(filepath.Dir(dbPath), ownerOnlyDirPerm); err != nil {
		return nil, fmt.Errorf("creating database parent directory for %q with mode %04o: %w", dbPath, ownerOnlyDirPerm, err)
	}

	writeDSN := buildDSN(dbPath, false)
	writer, err := sql.Open(driverName, writeDSN)
	if err != nil {
		return nil, fmt.Errorf("opening writer db: %w", err)
	}
	writer.SetMaxOpenConns(1)
	writer.SetMaxIdleConns(1)

	if err := writer.Ping(); err != nil {
		closeErr := writer.Close()
		return nil, fmt.Errorf("pinging writer db: %w", errors.Join(err, closeErr))
	}

	readDSN := buildDSN(dbPath, true)
	reader, err := sql.Open(driverName, readDSN)
	if err != nil {
		closeErr := writer.Close()
		return nil, fmt.Errorf("opening reader db: %w", errors.Join(err, closeErr))
	}
	reader.SetMaxOpenConns(readers)
	reader.SetMaxIdleConns(readers)

	if err := reader.Ping(); err != nil {
		closeErr := errors.Join(writer.Close(), reader.Close())
		return nil, fmt.Errorf("pinging reader db: %w", errors.Join(err, closeErr))
	}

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
