package services

import (
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestRouteCoverFieldsRejectsEmbeddedCredentials(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		initial models.Book
		update  CoverFieldUpdate
		want    models.Book
	}{
		{
			name: "explicit URL",
			update: CoverFieldUpdate{
				CoverImageURL: stringPointer("https://user:password@example.com/cover.jpg"),
			},
			want: models.Book{},
		},
		{
			name: "URL routed through path",
			update: CoverFieldUpdate{
				CoverImagePath: stringPointer("https://user@example.com/cover.jpg"),
			},
			want: models.Book{},
		},
		{
			name:    "path credentials preserve existing remote URL",
			initial: models.Book{CoverImageURL: "https://cdn.example.com/cover.jpg"},
			update: CoverFieldUpdate{
				CoverImagePath: stringPointer("https://user@example.com/cover.jpg"),
			},
			want: models.Book{CoverImageURL: "https://cdn.example.com/cover.jpg"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			book := tc.initial
			RouteCoverFields(&book, tc.update)
			if book.CoverImageURL != tc.want.CoverImageURL || book.CoverImagePath != tc.want.CoverImagePath {
				t.Fatalf("cover fields = url %q path %q, want url %q path %q", book.CoverImageURL, book.CoverImagePath, tc.want.CoverImageURL, tc.want.CoverImagePath)
			}
		})
	}
}

func stringPointer(value string) *string {
	return &value
}
