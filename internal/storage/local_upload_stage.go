package storage

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// ClearUploadScratch removes partial writes left in the session's private
// directory by a process interruption. The caller serializes operations for
// the stage key so no active transfer's temporary file is removed.
func (p *LocalProvider) ClearUploadScratch(ctx context.Context, key string) (err error) {
	dir, err := uploadStageDirectory(key)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	directory, err := p.root.Open(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("storage: opening staging directory: %w", err)
	}
	defer func() {
		err = errors.Join(err, directory.Close())
	}()
	for {
		entries, err := directory.ReadDir(1)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return fmt.Errorf("storage: listing staging directory: %w", err)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		name := entries[0].Name()
		suffix, found := strings.CutPrefix(name, ".upload-")
		if !found || len(suffix) != 16 {
			continue
		}
		if _, err := hex.DecodeString(suffix); err != nil {
			continue
		}
		if err := p.root.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("storage: removing abandoned upload scratch: %w", err)
		}
	}
}

// RemoveUploadStage removes one private upload directory, including any
// abandoned scratch. The caller serializes operations for the stage key.
func (p *LocalProvider) RemoveUploadStage(ctx context.Context, key string) error {
	dir, err := uploadStageDirectory(key)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := p.root.RemoveAll(dir); err != nil {
		return fmt.Errorf("storage: removing private upload stage: %w", err)
	}
	return nil
}

func uploadStageDirectory(key string) (string, error) {
	name, err := resolve(key)
	if err != nil {
		return "", err
	}
	parts := strings.Split(key, "/")
	if len(parts) != 5 || parts[0] != "intake" || parts[4] != "ebook" {
		return "", ErrInvalidKey
	}
	for _, part := range parts[1:3] {
		id, err := strconv.ParseInt(part, 10, 64)
		if err != nil || id <= 0 || strconv.FormatInt(id, 10) != part {
			return "", ErrInvalidKey
		}
	}
	id, err := uuid.Parse(parts[3])
	if err != nil || id == uuid.Nil || id.String() != parts[3] {
		return "", ErrInvalidKey
	}
	return filepath.Dir(name), nil
}
