package db

import (
	"fmt"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func requirePositiveUserID(repository string, userID int64) error {
	if userID <= 0 {
		return fmt.Errorf("%s: userID must be positive, got %d", repository, userID)
	}
	return nil
}

func requirePositiveLibraryID(repository string, libraryID int64) error {
	if libraryID <= 0 {
		return fmt.Errorf("%s: libraryID must be positive, got %d", repository, libraryID)
	}
	return nil
}

func defaultLibraryIDWhenUnset(repository string, libraryID int64) (int64, error) {
	if libraryID == 0 {
		return models.DefaultLibraryID, nil
	}
	if err := requirePositiveLibraryID(repository, libraryID); err != nil {
		return 0, err
	}
	return libraryID, nil
}

func libraryIDUpdate(repository string, libraryID int64) (int64, bool, error) {
	if libraryID == 0 {
		return 0, false, nil
	}
	if err := requirePositiveLibraryID(repository, libraryID); err != nil {
		return 0, false, err
	}
	return libraryID, true, nil
}
