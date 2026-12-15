package services

import (
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestNormalizeISBN13_PassThrough(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, in, want string
	}{
		{"plain13", "9780306406157", "9780306406157"},
		{"dashed13", "978-0-306-40615-7", "9780306406157"},
		{"spaced13", "978 0 306 40615 7", "9780306406157"},
		{"invalid", "nope", ""},
		{"empty", "", ""},
		{"too-short", "123", ""},
		{"garbage-with-x", "X", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormalizeISBN13(tc.in); got != tc.want {
				t.Errorf("NormalizeISBN13(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// TestNormalizeISBN13_From10 uses the canonical example from Wikipedia:
// 0-306-40615-2 (ISBN-10) → 978-0-306-40615-7 (ISBN-13).
func TestNormalizeISBN13_From10(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, in, want string
	}{
		{"plain10", "0306406152", "9780306406157"},
		{"dashed10", "0-306-40615-2", "9780306406157"},
		// ISBN-10 ending in X check digit: 0-8044-2957-X → 978-0-8044-2957-8
		{"xcheck", "080442957X", "9780804429573"},
		{"xcheck-lower", "080442957x", "9780804429573"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormalizeISBN13(tc.in); got != tc.want {
				t.Errorf("NormalizeISBN13(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestNormalizeTitleAuthor(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, title, author, want string
	}{
		{"simple", "Foundation", "Isaac Asimov", "foundation|isaac asimov"},
		{"punctuation", "The Hitchhiker's Guide!", "Douglas Adams", "the hitchhiker s guide|douglas adams"},
		{"accents", "Les Misérables", "Victor Hugo", "les miserables|victor hugo"},
		{"whitespace", "  The   Great    Gatsby  ", "F.  Scott  Fitzgerald", "the great gatsby|f scott fitzgerald"},
		{"case", "FOUNDATION", "ISAAC ASIMOV", "foundation|isaac asimov"},
		{"empty-both", "", "", ""},
		{"only-title", "Foundation", "", "foundation|"},
		{"only-author", "", "Asimov", "|asimov"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormalizeTitleAuthor(tc.title, tc.author); got != tc.want {
				t.Errorf("NormalizeTitleAuthor(%q,%q) = %q, want %q",
					tc.title, tc.author, got, tc.want)
			}
		})
	}
}

func TestWorkKey_Precedence(t *testing.T) {
	t.Parallel()
	b := models.Book{}

	// ISBN-13 wins over ISBN-10 wins over title+author.
	k1 := WorkKey(b, "978-0-306-40615-7", "0306406152", "Foundation", "Asimov")
	if k1 != "isbn:9780306406157" {
		t.Errorf("isbn13 precedence: got %q, want isbn:9780306406157", k1)
	}

	k2 := WorkKey(b, "", "0-306-40615-2", "Foundation", "Asimov")
	if k2 != "isbn:9780306406157" {
		t.Errorf("isbn10 fallback: got %q, want isbn:9780306406157", k2)
	}

	k3 := WorkKey(b, "", "", "Foundation", "Asimov")
	if k3 != "ta:foundation|asimov" {
		t.Errorf("title+author fallback: got %q, want ta:foundation|asimov", k3)
	}

	k4 := WorkKey(b, "", "", "", "")
	if k4 != "" {
		t.Errorf("empty inputs: got %q, want empty", k4)
	}

	// Invalid ISBN falls through to title/author.
	k5 := WorkKey(b, "nope", "also-nope", "Foundation", "Asimov")
	if k5 != "ta:foundation|asimov" {
		t.Errorf("invalid isbn fallback: got %q, want ta:foundation|asimov", k5)
	}
}

func TestWorkKey_AccentCaseFolding(t *testing.T) {
	t.Parallel()
	b := models.Book{}
	k1 := WorkKey(b, "", "", "Les Misérables", "Victor Hugo")
	k2 := WorkKey(b, "", "", "les miserables", "victor hugo")
	if k1 != k2 {
		t.Errorf("accent+case folding failed: %q != %q", k1, k2)
	}
}

func TestWorkKey_DifferentAuthorsStaySeparate(t *testing.T) {
	t.Parallel()
	b := models.Book{}
	k1 := WorkKey(b, "", "", "The Iliad", "Homer")
	k2 := WorkKey(b, "", "", "The Iliad", "Fagles")
	if k1 == k2 {
		t.Errorf("different authors collapsed: %q == %q", k1, k2)
	}
}
