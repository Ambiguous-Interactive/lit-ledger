package storage

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
)

const testLibraryAssetKey = "library-asset-35c30da6-a377-48f2-815a-f068afe03ac9.epub"

func TestLocalLibraryAssetRetryAndCleanup(t *testing.T) {
	t.Parallel()
	provider := newTestProvider(t)
	ctx := t.Context()
	badCopy := io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(io.ErrUnexpectedEOF))
	if err := provider.PutUnpublishedLibraryAsset(ctx, testLibraryAssetKey, badCopy); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("writing incomplete asset returned %v, want unexpected EOF", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := provider.PutUnpublishedLibraryAsset(cancelled, testLibraryAssetKey, strings.NewReader("wrong")); !errors.Is(err, context.Canceled) {
		t.Fatalf("writing a cancelled asset returned %v, want cancellation", err)
	}
	if got := readAllOf(t, provider, ctx, testLibraryAssetKey); got != "partial" {
		t.Fatalf("cancelled retry changed the pending copy: %q", got)
	}
	if err := provider.PutUnpublishedLibraryAsset(ctx, testLibraryAssetKey, strings.NewReader("EPUB")); err != nil {
		t.Fatal(err)
	}
	if got := readAllOf(t, provider, ctx, testLibraryAssetKey); got != "EPUB" {
		t.Fatalf("retry left stale bytes: %q", got)
	}
	if err := provider.PutUnpublishedLibraryAsset(ctx, testLibraryAssetKey, nil); err == nil {
		t.Fatal("a retry without bytes was accepted")
	}
	if err := provider.RemoveLibraryAsset(cancelled, testLibraryAssetKey); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled cleanup returned %v, want cancellation", err)
	}
	if got := readAllOf(t, provider, ctx, testLibraryAssetKey); got != "EPUB" {
		t.Fatalf("invalid retry or cancelled cleanup changed pending bytes: %q", got)
	}
	for range 2 {
		if err := provider.RemoveLibraryAsset(ctx, testLibraryAssetKey); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := provider.Stat(ctx, testLibraryAssetKey); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cleaned asset returned %v, want not found", err)
	}
}

func TestLocalLibraryAssetPreservesUnexpectedDirectory(t *testing.T) {
	t.Parallel()
	provider := newTestProvider(t)
	ctx := t.Context()
	child := filepath.Join(provider.Root(), testLibraryAssetKey, "keep")
	if err := os.Mkdir(filepath.Dir(child), localDirMode); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(child, []byte("keep"), localFileMode); err != nil {
		t.Fatal(err)
	}
	if err := provider.PutUnpublishedLibraryAsset(ctx, testLibraryAssetKey, strings.NewReader("wrong")); err == nil {
		t.Fatal("copy replaced a nonempty directory")
	}
	if err := provider.RemoveLibraryAsset(ctx, testLibraryAssetKey); err == nil {
		t.Fatal("cleanup accepted a nonempty directory")
	}
	if got, err := os.ReadFile(child); err != nil || string(got) != "keep" {
		t.Fatalf("copy or cleanup changed unrelated bytes: %q, %v", got, err)
	}
}

func TestLocalLibraryAssetOnlyUsesFlatAssetKeys(t *testing.T) {
	t.Parallel()
	provider := newTestProvider(t)
	ctx := t.Context()
	const stage = "intake/1/2/35c30da6-a377-48f2-815a-f068afe03ac9/ebook"
	mustPut(t, provider, stage, "staged EPUB")
	for _, key := range []string{
		stage,
		"nested/" + testLibraryAssetKey,
		filepath.Join(provider.Root(), testLibraryAssetKey),
		strings.ToUpper(testLibraryAssetKey),
		"library-asset-00000000-0000-0000-0000-000000000000.epub",
	} {
		if err := provider.PutUnpublishedLibraryAsset(ctx, key, strings.NewReader("wrong")); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("asset write for %q returned %v, want invalid key", key, err)
		}
		if err := provider.RemoveLibraryAsset(ctx, key); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("asset cleanup for %q returned %v, want invalid key", key, err)
		}
		if file, _, err := provider.OpenLibraryAsset(ctx, key); !errors.Is(err, ErrInvalidKey) {
			if file != nil {
				_ = file.Close()
			}
			t.Errorf("asset read for %q returned %v, want invalid key", key, err)
		}
	}
	if got := readAllOf(t, provider, ctx, stage); got != "staged EPUB" {
		t.Fatalf("asset operations touched the stage: %q", got)
	}
}
