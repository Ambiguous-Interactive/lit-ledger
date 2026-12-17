package api

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

type stubLibraryRootSource struct {
	rootsForBook db.BookLibraryRoots
	rootsErr     error
	libraries    []models.CalibreLibrary
	librariesErr error

	listLibrariesCalls int
}

func (s *stubLibraryRootSource) ListLibraryRootsForBook(context.Context, int64) (db.BookLibraryRoots, error) {
	return s.rootsForBook, s.rootsErr
}

func (s *stubLibraryRootSource) ListLibraries(context.Context) ([]models.CalibreLibrary, error) {
	s.listLibrariesCalls++
	return s.libraries, s.librariesErr
}

func activeLibraries() []models.CalibreLibrary {
	return []models.CalibreLibrary{
		{ID: 1, LibraryPath: "/libraries/first", IsActive: true},
		{ID: 2, LibraryPath: "/libraries/second", IsActive: true},
	}
}

func TestCalibreLibraryRootResolver(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name              string
		src               stubLibraryRootSource
		want              []string
		wantLibraryLookup bool
	}{
		{
			name: "mapped book resolves to its own libraries",
			src: stubLibraryRootSource{
				rootsForBook: db.BookLibraryRoots{
					ActiveRoots: []string{"/libraries/second"},
					Mapped:      true,
				},
				libraries: activeLibraries(),
			},
			want: []string{"/libraries/second"},
		},
		{
			name: "unmapped book falls back to the first active library",
			src: stubLibraryRootSource{
				libraries: activeLibraries(),
			},
			want:              []string{"/libraries/first"},
			wantLibraryLookup: true,
		},
		{
			name: "unmapped book skips inactive and blank-path libraries",
			src: stubLibraryRootSource{
				libraries: []models.CalibreLibrary{
					{ID: 1, LibraryPath: "/libraries/retired", IsActive: false},
					{ID: 2, LibraryPath: "   ", IsActive: true},
					{ID: 3, LibraryPath: "/libraries/third", IsActive: true},
				},
			},
			want:              []string{"/libraries/third"},
			wantLibraryLookup: true,
		},
		{
			// A book whose libraries were all deactivated is still a mapped
			// book. Falling back would resolve it against a library it was
			// never synced from and serve that library's file.
			name: "book mapped only to inactive libraries resolves nothing",
			src: stubLibraryRootSource{
				rootsForBook: db.BookLibraryRoots{Mapped: true},
				libraries:    activeLibraries(),
			},
			want: nil,
		},
		{
			// A failed lookup is not an empty mapping. Falling back here would
			// let a transient DB error resolve a mapped book against an
			// unrelated library and serve its file.
			name: "mapping lookup failure resolves nothing",
			src: stubLibraryRootSource{
				rootsErr:  errors.New("database is locked"),
				libraries: activeLibraries(),
			},
			want: nil,
		},
		{
			name: "library listing failure resolves nothing",
			src: stubLibraryRootSource{
				librariesErr: errors.New("database is locked"),
			},
			want:              nil,
			wantLibraryLookup: true,
		},
		{
			name: "no configured libraries resolves nothing",
			src:  stubLibraryRootSource{},
			want: nil,

			wantLibraryLookup: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			src := tc.src
			resolve := newCalibreLibraryRootResolver(&src, slog.New(slog.DiscardHandler))
			got := resolve(context.Background(), 7)

			if len(got) != len(tc.want) {
				t.Fatalf("roots = %v, want %v", got, tc.want)
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Fatalf("roots = %v, want %v", got, tc.want)
				}
			}
			if gotLookup := src.listLibrariesCalls > 0; gotLookup != tc.wantLibraryLookup {
				t.Fatalf("fallback library lookup happened = %t, want %t", gotLookup, tc.wantLibraryLookup)
			}
		})
	}
}

func TestCalibreLibraryRootResolverToleratesNilLogger(t *testing.T) {
	t.Parallel()

	src := stubLibraryRootSource{rootsErr: errors.New("boom")}
	resolve := newCalibreLibraryRootResolver(&src, nil)
	if roots := resolve(context.Background(), 7); roots != nil {
		t.Fatalf("roots = %v, want nil", roots)
	}
}
