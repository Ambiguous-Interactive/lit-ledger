package storage

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/google/uuid"
)

func TestGeneratedEPUBCoverInterruptedWriteAndCleanup(t *testing.T) {
	t.Parallel()
	provider := newTestProvider(t)
	ctx := t.Context()
	id := uuid.New()
	key := generatedEPUBCoverKey(id)
	if err := provider.WriteGeneratedEPUBCover(ctx, id, strings.NewReader("original")); err != nil {
		t.Fatal(err)
	}
	partial := io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(io.ErrUnexpectedEOF))
	if err := provider.WriteGeneratedEPUBCover(ctx, id, partial); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("interrupted cover write returned %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := provider.RemoveGeneratedEPUBCover(cancelled, id); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled cover cleanup returned %v", err)
	}
	if got := readAllOf(t, provider, ctx, key); got != "original" {
		t.Fatalf("interrupted operations changed the previous cover: %q", got)
	}
	for range 2 {
		if err := provider.RemoveGeneratedEPUBCover(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if file, _, err := provider.OpenGeneratedEPUBCover(ctx, id); !errors.Is(err, ErrNotFound) {
		if file != nil {
			_ = file.Close()
		}
		t.Fatalf("removed cover returned %v, want not found", err)
	}
}
