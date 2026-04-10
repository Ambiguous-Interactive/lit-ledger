package db

import "errors"

// ErrNotFound is returned when a requested entity does not exist.
var ErrNotFound = errors.New("not found")

// ErrAlreadyReturned is returned when attempting to return a loan that has already been returned.
var ErrAlreadyReturned = errors.New("already returned")
