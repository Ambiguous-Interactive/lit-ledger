package db

import "fmt"

func requirePositiveUserID(repository string, userID int64) error {
	if userID <= 0 {
		return fmt.Errorf("%s: userID must be positive, got %d", repository, userID)
	}
	return nil
}
