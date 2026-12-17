package recommendations

import (
	"strings"
	"testing"
)

func TestAllAwardListsNotEmpty(t *testing.T) {
	t.Parallel()
	lists := AllAwardLists()
	if len(lists) == 0 {
		t.Fatal("AllAwardLists() returned empty")
	}
	for _, list := range lists {
		if list.Name == "" {
			t.Error("award list has empty name")
		}
		if len(list.Books) == 0 {
			t.Errorf("award list %q has no books", list.Name)
		}
		for _, book := range list.Books {
			if book.Title == "" {
				t.Errorf("award list %q has book with empty title", list.Name)
			}
			if book.Author == "" {
				t.Errorf("award list %q book %q has empty author", list.Name, book.Title)
			}
			if book.Year < 2000 || book.Year > 2026 {
				t.Errorf("award list %q book %q has suspicious year %d", list.Name, book.Title, book.Year)
			}
		}
	}
}

func TestFindAwardBooks(t *testing.T) {
	t.Parallel()
	// Search for a book that should exist in the Hugo list
	matches := FindAwardBooks("Three-Body")
	if len(matches) == 0 {
		t.Error("FindAwardBooks(\"Three-Body\") found no matches")
	}

	// Search for something that shouldn't exist
	matches = FindAwardBooks("xyznonexistentbook123")
	if len(matches) != 0 {
		t.Errorf("FindAwardBooks for nonexistent got %d matches, want 0", len(matches))
	}
}

func TestAwardRecommendationsExcludesOwned(t *testing.T) {
	t.Parallel()
	// Get all results first
	all := AwardRecommendations(map[string]bool{}, 1000)
	if len(all) == 0 {
		t.Fatal("no award recommendations")
	}

	// Now exclude the first book
	firstTitle := strings.ToLower(all[0].Book.Title)
	filtered := AwardRecommendations(map[string]bool{firstTitle: true}, 1000)
	for _, m := range filtered {
		if strings.ToLower(m.Book.Title) == firstTitle {
			t.Errorf("owned book %q still in recommendations", firstTitle)
		}
	}
}

func TestAwardRecommendationsLimit(t *testing.T) {
	t.Parallel()
	results := AwardRecommendations(map[string]bool{}, 5)
	if len(results) > 5 {
		t.Errorf("got %d results, limit was 5", len(results))
	}
}
