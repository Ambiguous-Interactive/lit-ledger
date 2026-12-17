package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
)

func runCalibreCoverRecovery(args []string) error {
	flags := flag.NewFlagSet("lit-ledger recover-calibre-cover", flag.ContinueOnError)
	dbPath := flags.String("db", "", "path to the existing Lit Ledger SQLite database")
	libraryID := flags.Int64("calibre-library", 0, "registered Calibre library ID in Lit Ledger")
	calibreBookID := flags.Int64("calibre-book", 0, "book ID in the selected Calibre library")
	bookID := flags.Int64("book", 0, "catalog book ID in Lit Ledger")
	uuid := flags.String("source-uuid", "", "independently verified UUID of the original Calibre book")
	oldPath := flags.String("previous-cover", "", "previous Calibre-relative cover.jpg path saved in Lit Ledger")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || *dbPath == "" || *libraryID <= 0 || *calibreBookID <= 0 || *bookID <= 0 || *uuid == "" || *oldPath == "" {
		flags.Usage()
		return fmt.Errorf("provide all six cover recovery flags")
	}

	existingPath, err := db.StatLocalDBPath(*dbPath)
	if err != nil {
		return fmt.Errorf("checking Lit Ledger database: %w", err)
	}
	database, err := db.NewDB(existingPath, 1)
	if err != nil {
		return fmt.Errorf("opening Lit Ledger database: %w", err)
	}
	defer database.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := services.RecoverLegacyCalibreCover(ctx, db.NewCalibreRepository(database), *libraryID, *calibreBookID, *bookID, *uuid, *oldPath); err != nil {
		return err
	}
	fmt.Printf("Restored the cover for catalog book %d from Calibre library %d, book %d.\n", *bookID, *libraryID, *calibreBookID)
	return nil
}
