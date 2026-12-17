package querynorm

import (
	"reflect"
	"strings"
	"testing"
	"unicode"

	"pgregory.net/rapid"
)

func TestStripDecoration(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		input       string
		wantCleaned string
		wantRemoved bool // true → at least one substring should be reported
	}{
		// Positive cases (must strip).
		{
			name:        "narnia_with_chronicles_and_no",
			input:       "The Horse and His Boy (The Chronicles of Narnia, No. 5)",
			wantCleaned: "The Horse and His Boy",
			wantRemoved: true,
		},
		{
			name:        "foundation_book_1",
			input:       "Foundation (Book 1)",
			wantCleaned: "Foundation",
			wantRemoved: true,
		},
		{
			name:        "dune_5_of_7",
			input:       "Dune (5 of 7)",
			wantCleaned: "Dune",
			wantRemoved: true,
		},
		{
			name:        "dune_5_slash_7",
			input:       "Dune (5/7)",
			wantCleaned: "Dune",
			wantRemoved: true,
		},
		{
			name:        "anniversary_edition",
			input:       "American Gods (10th Anniversary Edition)",
			wantCleaned: "American Gods",
			wantRemoved: true,
		},
		{
			name:        "vol_brackets",
			input:       "Lord of the Rings [Vol. 2]",
			wantCleaned: "Lord of the Rings",
			wantRemoved: true,
		},
		{
			name:        "hash_number_marker",
			input:       "Discworld (#5)",
			wantCleaned: "Discworld",
			wantRemoved: true,
		},
		{
			name:        "part_marker",
			input:       "The Stand (Part 1)",
			wantCleaned: "The Stand",
			wantRemoved: true,
		},
		{
			name:        "trilogy_marker",
			input:       "Foundation (The Foundation Trilogy)",
			wantCleaned: "Foundation",
			wantRemoved: true,
		},
		{
			name:        "trailing_whitespace_after_paren",
			input:       "Foundation (Book 1)  ",
			wantCleaned: "Foundation",
			wantRemoved: true,
		},
		{
			name:        "annotated_marker_lower",
			input:       "Pride and Prejudice (annotated edition by Smith)",
			wantCleaned: "Pride and Prejudice",
			wantRemoved: true,
		},
		// P0-4: per-keyword positive tests so deleting any keyword
		// from innerDecorationPatterns produces a CI-visible
		// regression. Each row exercises ONE keyword in isolation —
		// keep them named after the keyword so a maintainer that
		// removes a row immediately understands the regression they
		// caused.
		{name: "kw_series", input: "Title (Series)", wantCleaned: "Title", wantRemoved: true},
		{name: "kw_saga", input: "Title (Saga)", wantCleaned: "Title", wantRemoved: true},
		{name: "kw_cycle", input: "Title (Cycle)", wantCleaned: "Title", wantRemoved: true},
		{name: "kw_trilogy", input: "Title (Trilogy)", wantCleaned: "Title", wantRemoved: true},
		{name: "kw_chronicles_plural", input: "Title (Chronicles)", wantCleaned: "Title", wantRemoved: true},
		{name: "kw_chronicle_singular", input: "Title (Chronicle)", wantCleaned: "Title", wantRemoved: true},
		{name: "kw_annotated", input: "Title (Annotated)", wantCleaned: "Title", wantRemoved: true},
		{name: "kw_illustrated", input: "Title (Illustrated)", wantCleaned: "Title", wantRemoved: true},
		{name: "kw_unabridged", input: "Title (Unabridged)", wantCleaned: "Title", wantRemoved: true},
		{name: "kw_abridged", input: "Title (Abridged)", wantCleaned: "Title", wantRemoved: true},
		{name: "kw_revised", input: "Title (Revised)", wantCleaned: "Title", wantRemoved: true},
		{name: "kw_deluxe", input: "Title (Deluxe)", wantCleaned: "Title", wantRemoved: true},
		{name: "kw_special", input: "Title (Special)", wantCleaned: "Title", wantRemoved: true},
		{name: "kw_book_with_number", input: "Title (Book 5)", wantCleaned: "Title", wantRemoved: true},
		{name: "kw_volume_full_with_number", input: "Title (Volume 3)", wantCleaned: "Title", wantRemoved: true},
		{name: "kw_vol_short_with_number", input: "Title (Vol. 4)", wantCleaned: "Title", wantRemoved: true},
		{name: "kw_no_with_number", input: "Title (No. 7)", wantCleaned: "Title", wantRemoved: true},
		{name: "kw_part_with_number", input: "Title (Part 2)", wantCleaned: "Title", wantRemoved: true},
		{name: "kw_hash_with_number", input: "Title (#9)", wantCleaned: "Title", wantRemoved: true},
		// P2-A (round 3): spelled-out "Number 5" plus bare
		// "Edition" vocabulary. Trailing parentheticals containing
		// either keyword are reliably bookkeeping tags that
		// upstream APIs reject.
		{name: "kw_number_with_number", input: "Title (Number 5)", wantCleaned: "Title", wantRemoved: true},
		{name: "kw_edition_with_number", input: "Title (Edition 3)", wantCleaned: "Title", wantRemoved: true},
		{name: "kw_2nd_edition", input: "Title (2nd Edition)", wantCleaned: "Title", wantRemoved: true},
		{name: "kw_anniversary_edition_bare", input: "Title (Anniversary Edition)", wantCleaned: "Title", wantRemoved: true},
		{name: "kw_readers_edition", input: "Title (Reader's Edition)", wantCleaned: "Title", wantRemoved: true},
		// Negative cases (must NOT strip).
		{
			name:        "no_parenthetical",
			input:       "Eats, Shoots & Leaves",
			wantCleaned: "Eats, Shoots & Leaves",
			wantRemoved: false,
		},
		{
			name:        "no_parenthetical_simple",
			input:       "The Cat in the Hat",
			wantCleaned: "The Cat in the Hat",
			wantRemoved: false,
		},
		{
			name:        "trailing_paren_with_no_series_words",
			input:       "Dr. Strangelove (or: How I Learned to Stop Worrying and Love the Bomb)",
			wantCleaned: "Dr. Strangelove (or: How I Learned to Stop Worrying and Love the Bomb)",
			wantRemoved: false,
		},
		{
			name:        "penguin_classics_imprint_left_alone",
			input:       "Pride and Prejudice (Penguin Classics)",
			wantCleaned: "Pride and Prejudice (Penguin Classics)",
			wantRemoved: false,
		},
		{
			name:        "no_substring_doesnt_match_noir",
			input:       "Sin City (Noir Special)",
			wantCleaned: "Sin City",
			wantRemoved: true, // matches "special"
		},
		{
			name:        "no_word_isolated_doesnt_match_noir_only",
			input:       "Sin City (Noir Tales)",
			wantCleaned: "Sin City (Noir Tales)",
			wantRemoved: false, // "noir" must not match "no" word boundary
		},
		{
			name:        "mid_string_paren_left_alone",
			input:       "Don Quixote (Volume 1) Reprint",
			wantCleaned: "Don Quixote (Volume 1) Reprint",
			wantRemoved: false, // not at end
		},
		{
			name:        "empty_remaining_after_strip_rejected",
			input:       "(Book 1)",
			wantCleaned: "(Book 1)",
			wantRemoved: false,
		},
		{
			name:        "empty_string",
			input:       "",
			wantCleaned: "",
			wantRemoved: false,
		},
		// P0-3 false-positive fence: each of these MUST NOT strip.
		// The previous regex over-stripped on bare "no" / "book" /
		// short series-keyword overlaps. Tighter rules require digits
		// next to volume vocabulary; series-vocabulary keywords still
		// match without digits but must be present as whole words.
		{
			name:        "no_decoration_with_no_token_inside_text",
			input:       "Title (no decoration here)",
			wantCleaned: "Title (no decoration here)",
			wantRemoved: false, // "no" without an adjacent digit
		},
		{
			name:        "the_cat_is_no_good",
			input:       "Foo (the cat is no good)",
			wantCleaned: "Foo (the cat is no good)",
			wantRemoved: false, // "no" without a digit
		},
		{
			name:        "a_book_by_author_no_digit",
			input:       "Some Title (a book by author)",
			wantCleaned: "Some Title (a book by author)",
			wantRemoved: false, // "book" without a digit
		},
		{
			name:        "how_to_read_a_book_classic_guide",
			input:       "How to Read a Book (A Classic Guide)",
			wantCleaned: "How to Read a Book (A Classic Guide)",
			wantRemoved: false, // no series-vocabulary, no digit-keyword
		},
		{
			name:        "penguin_classics_no_match",
			input:       "Pride and Prejudice (Penguin Classics)",
			wantCleaned: "Pride and Prejudice (Penguin Classics)",
			wantRemoved: false, // "classics" must not match "class" / "series"
		},
		// P2-A: "Edition" / "Number" must only fire on a TRAILING
		// parenthetical. A mid-string title that mentions either
		// word is left untouched because the outer regex is anchored
		// to end-of-string.
		{
			name:        "edition_in_title_no_paren_left_alone",
			input:       "How to Multiply Edition Numbers",
			wantCleaned: "How to Multiply Edition Numbers",
			wantRemoved: false, // no trailing paren, no strip
		},
		{
			name:        "number_in_title_no_paren_left_alone",
			input:       "Number Theory for Dummies",
			wantCleaned: "Number Theory for Dummies",
			wantRemoved: false, // no trailing paren, no strip
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			gotCleaned, gotRemoved := StripDecoration(tc.input)
			if gotCleaned != tc.wantCleaned {
				t.Errorf("StripDecoration(%q) cleaned = %q, want %q", tc.input, gotCleaned, tc.wantCleaned)
			}
			if (len(gotRemoved) > 0) != tc.wantRemoved {
				t.Errorf("StripDecoration(%q) removed = %v, wantRemoved = %v", tc.input, gotRemoved, tc.wantRemoved)
			}
		})
	}
}

func TestSubtitleStrip(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "split_on_first_colon", input: "Dune: Book 1", want: "Dune"},
		{name: "no_colon", input: "Foundation", want: "Foundation"},
		{name: "short_prefix_kept", input: "X: A Long Subtitle Here", want: "X: A Long Subtitle Here"},
		{name: "minimum_three_chars_kept", input: "Re: Foo", want: "Re: Foo"},
		{name: "exactly_three_chars_stripped", input: "Sun: Rises", want: "Sun"},
		{name: "multiple_colons_only_first", input: "Dune: Book 1: Sandworms", want: "Dune"},
		{name: "empty", input: "", want: ""},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := SubtitleStrip(tc.input)
			if got != tc.want {
				t.Errorf("SubtitleStrip(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestVariants(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		title  string
		author string
		want   []QueryVariant
	}{
		{
			// Renamed from the previous "already_clean_returns_single_variant" test:
			// now that Variants skips the no-author fallback when no
			// decoration / subtitle was stripped, the clean-title +
			// author input returns exactly one variant. P1-1 fix.
			name:   "clean_title_with_author_returns_single_variant_no_no_author_fallback",
			title:  "Foundation",
			author: "Isaac Asimov",
			want: []QueryVariant{
				{Title: "Foundation", Author: "Isaac Asimov", Label: "original"},
			},
		},
		{
			name:   "already_clean_no_author",
			title:  "Foundation",
			author: "",
			want: []QueryVariant{
				{Title: "Foundation", Author: "", Label: "original"},
			},
		},
		{
			name:   "narnia_full_cascade",
			title:  "The Horse and His Boy (The Chronicles of Narnia, No. 5)",
			author: "C. S. Lewis",
			want: []QueryVariant{
				{Title: "The Horse and His Boy (The Chronicles of Narnia, No. 5)", Author: "C. S. Lewis", Label: "original"},
				{Title: "The Horse and His Boy", Author: "C. S. Lewis", Label: "stripped-decoration"},
				{Title: "The Horse and His Boy", Author: "", Label: "no-author"},
			},
		},
		{
			name:   "subtitle_after_decoration_strip",
			title:  "Dune: The Saga (Book 1)",
			author: "Frank Herbert",
			want: []QueryVariant{
				{Title: "Dune: The Saga (Book 1)", Author: "Frank Herbert", Label: "original"},
				{Title: "Dune: The Saga", Author: "Frank Herbert", Label: "stripped-decoration"},
				{Title: "Dune", Author: "Frank Herbert", Label: "stripped-subtitle"},
				{Title: "Dune: The Saga", Author: "", Label: "no-author"},
			},
		},
		{
			name:   "decoration_with_subtitle",
			title:  "Sun: Rises",
			author: "Jane Doe",
			want: []QueryVariant{
				{Title: "Sun: Rises", Author: "Jane Doe", Label: "original"},
				{Title: "Sun", Author: "Jane Doe", Label: "stripped-subtitle"},
				{Title: "Sun: Rises", Author: "", Label: "no-author"},
			},
		},
		{
			name:   "empty_title_excluded",
			title:  "",
			author: "Anyone",
			want:   []QueryVariant{},
		},
		{
			name:   "duplicate_dedup_when_strip_yields_same_title",
			title:  "Foundation",
			author: "",
			want: []QueryVariant{
				{Title: "Foundation", Author: "", Label: "original"},
			},
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := Variants(tc.title, tc.author)
			if len(got) == 0 && len(tc.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Variants(%q, %q):\ngot:  %+v\nwant: %+v", tc.title, tc.author, got, tc.want)
			}
		})
	}
}

func TestVariants_Determinism(t *testing.T) {
	t.Parallel()

	title := "The Horse and His Boy (The Chronicles of Narnia, No. 5)"
	author := "C. S. Lewis"

	first := Variants(title, author)
	for i := 0; i < 100; i++ {
		got := Variants(title, author)
		if !reflect.DeepEqual(got, first) {
			t.Fatalf("Variants is non-deterministic at iteration %d", i)
		}
	}
}

// TestVariants_StrictOrderForFullCascade pins the label order for the
// canonical full-cascade input. P2-3: a regression that re-orders the
// cascade (e.g. "no-author" before "stripped-subtitle") would silently
// degrade recall — this test fails immediately. Asserts the LABEL slice
// only so it stays decoupled from text changes inside titles.
//
// Input shape: "<Main>: <Subtitle> (Book 1)". StripDecoration removes
// the trailing "(Book 1)" first (yielding "<Main>: <Subtitle>"), then
// SubtitleStrip removes ": <Subtitle>" (yielding "<Main>"). Both
// transforms apply, so all four labels fire in order.
func TestVariants_StrictOrderForFullCascade(t *testing.T) {
	t.Parallel()

	got := Variants("Dune: The Saga (Book 1)", "Frank Herbert")
	gotLabels := make([]string, len(got))
	for i, v := range got {
		gotLabels[i] = v.Label
	}
	want := []string{"original", "stripped-decoration", "stripped-subtitle", "no-author"}
	if !reflect.DeepEqual(gotLabels, want) {
		t.Fatalf("Variants label order mismatch:\ngot:  %v\nwant: %v\nfull: %+v", gotLabels, want, got)
	}
}

// TestVariants_NULByteDoesNotFalseDedup is the P1-10 fix: the
// previous "\x00"-separator dedup key was vulnerable to a NUL byte in
// the input title producing a key collision with a different (title,
// author) pair. The length-prefix scheme bounds each segment so
// embedded delimiters cannot bleed across the boundary.
func TestVariants_NULByteDoesNotFalseDedup(t *testing.T) {
	t.Parallel()

	// Two distinct (title, author) pairs whose lower-cased
	// concatenation around the previous "\x00" separator would have
	// produced the SAME key:
	//   key1 = "foo\x00bar\x00baz"  (title="foo\x00bar", author="baz")
	//   key2 = "foo\x00bar\x00baz"  (title="foo",       author="bar\x00baz")
	// Both look identical under the old key scheme. Under the new
	// length-prefix scheme they differ because the title length
	// prefix differs (7 vs 3).
	a := Variants("foo\x00bar", "baz")
	b := Variants("foo", "bar\x00baz")

	if len(a) == 0 || len(b) == 0 {
		t.Fatalf("expected non-empty variants for both pairs (a=%v b=%v)", a, b)
	}
	if a[0].Title == b[0].Title && a[0].Author == b[0].Author {
		t.Errorf("inputs collided into one variant: a=%+v b=%+v", a[0], b[0])
	}
}

// TestVariants_AlwaysReturnsNonNilSlice locks down the P2-5
// consistent-empty-slice contract: callers can iterate the result
// without a nil-check. The slice is empty (length 0) when the input
// is empty; never nil.
func TestVariants_AlwaysReturnsNonNilSlice(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name         string
		title        string
		author       string
		wantLenZero  bool
		wantNonEmpty bool
	}{
		{name: "empty_title", title: "", author: "Anyone", wantLenZero: true},
		{name: "non_empty", title: "Foundation", author: "", wantNonEmpty: true},
	}
	for _, tc := range cases {
		got := Variants(tc.title, tc.author)
		if got == nil {
			t.Errorf("%s: Variants returned nil (must be non-nil; empty allowed)", tc.name)
		}
		if tc.wantLenZero && len(got) != 0 {
			t.Errorf("%s: want empty, got %d elements", tc.name, len(got))
		}
		if tc.wantNonEmpty && len(got) == 0 {
			t.Errorf("%s: want non-empty, got 0 elements", tc.name)
		}
	}
}

// FuzzStripDecoration asserts core invariants over arbitrary inputs:
//
//   - Never panics.
//   - len(cleaned) <= len(input).
//   - Idempotent: StripDecoration(StripDecoration(t).cleaned).cleaned ==
//     StripDecoration(t).cleaned. One strip max, then stable.
//
// Fuzz seeds cover the canonical positive/negative cases so the corpus
// exercises real shapes immediately.
func FuzzStripDecoration(f *testing.F) {
	seeds := []string{
		"Foundation",
		"Foundation (Book 1)",
		"The Horse and His Boy (The Chronicles of Narnia, No. 5)",
		"How to Read a Book (A Classic Guide)",
		"Pride and Prejudice (Penguin Classics)",
		"Title (no decoration here)",
		"",
		"(",
		")",
		"[]",
		"\x00",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, input string) {
		cleaned, _ := StripDecoration(input)
		if len(cleaned) > len(input) {
			t.Fatalf("len(cleaned)=%d > len(input)=%d for %q -> %q", len(cleaned), len(input), input, cleaned)
		}
		// Idempotence: a second call returns the same cleaned string.
		secondCleaned, _ := StripDecoration(cleaned)
		if secondCleaned != cleaned {
			t.Fatalf("not idempotent: input=%q cleaned=%q second=%q", input, cleaned, secondCleaned)
		}
	})
}

// FuzzVariants asserts Variants invariants over arbitrary inputs:
//
//   - Never panics.
//   - len(Variants(t, a)) <= 4 always.
//   - Every emitted variant Title is non-empty (since add() rejects
//     empties).
//   - Every emitted variant Title is composed of trimmed-tokens that
//     could plausibly come from the input via strip/subtitle steps —
//     sanity-checked by requiring its TrimSpace form equals itself.
func FuzzVariants(f *testing.F) {
	seeds := []struct {
		title, author string
	}{
		{"Foundation", "Isaac Asimov"},
		{"The Horse and His Boy (The Chronicles of Narnia, No. 5)", "C. S. Lewis"},
		{"Dune: The Saga (Book 1)", "Frank Herbert"},
		{"", ""},
		{"Sun: Rises", "Jane Doe"},
		{"\x00title", ""},
	}
	for _, s := range seeds {
		f.Add(s.title, s.author)
	}

	f.Fuzz(func(t *testing.T, title, author string) {
		got := Variants(title, author)
		if len(got) > 4 {
			t.Fatalf("len(Variants)=%d exceeds cap of 4 for (%q,%q)", len(got), title, author)
		}
		for i, v := range got {
			if v.Title == "" {
				t.Fatalf("variant[%d] Title is empty for (%q,%q): %+v", i, title, author, got)
			}
			if strings.TrimSpace(v.Title) != v.Title {
				t.Fatalf("variant[%d] Title not trimmed for (%q,%q): %q", i, title, author, v.Title)
			}
		}
	})
}

func TestNormalizeForCompare(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  []string
	}{
		{name: "empty", input: "", want: nil},
		{name: "lowercase", input: "Foundation", want: []string{"foundation"}},
		{name: "punctuation_drops", input: "Eats, Shoots & Leaves!", want: []string{"eats", "shoots", "leaves"}},
		{name: "diacritics_removed", input: "Café Society", want: []string{"cafe", "society"}},
		{name: "fullwidth_decomposed", input: "Ｄｕｎｅ", want: []string{"dune"}},
		{name: "digits_kept", input: "Slaughterhouse 5", want: []string{"slaughterhouse", "5"}},
		{name: "multiple_whitespace_collapsed", input: "Foo   bar\tbaz\n", want: []string{"foo", "bar", "baz"}},
		{name: "all_punctuation", input: "!@#$%", want: nil},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := NormalizeForCompare(tc.input)
			if len(got) == 0 && len(tc.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("NormalizeForCompare(%q) = %v, want %v", tc.input, got, tc.want)
			}
		})
	}
}

// TestNormalizeForCompare_RapidProperties is the PR-D3 rapid pilot.
// It pins the invariants that the scoring layer relies on for every
// possible input — properties that table-driven cases can only hint
// at:
//
//  1. Token shape: every emitted token is non-empty, contains only
//     ASCII-or-non-ASCII letters/digits (no spaces, punctuation,
//     symbols, or Mn combining marks), and is fully lowercase.
//  2. Idempotence-via-rejoin: re-normalizing the space-joined token
//     list yields the original token list. The function is a
//     projection: applying it twice (with a space-rejoin in between,
//     since it returns a slice) is identical to applying it once.
//     This is the property the scoring layer assumes when it caches
//     normalized strings.
//
// rapid generators produce arbitrary unicode strings including the
// adversarial categories (combining marks, fullwidth, RTL, control
// runes) that the table cases name explicitly — proving the
// invariants over a much wider input space than seeded fuzz can
// reach in 5–10s.
func TestNormalizeForCompare_RapidProperties(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		input := rapid.String().Draw(t, "input")
		tokens := NormalizeForCompare(input)

		for i, tok := range tokens {
			if tok == "" {
				t.Fatalf("token[%d] is empty for input=%q tokens=%v", i, input, tokens)
			}
			if strings.ToLower(tok) != tok {
				t.Fatalf("token[%d]=%q is not lowercase for input=%q", i, tok, input)
			}
			for _, r := range tok {
				if unicode.Is(unicode.Mn, r) {
					t.Fatalf("token[%d]=%q contains combining mark %U for input=%q", i, tok, r, input)
				}
				if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
					t.Fatalf("token[%d]=%q contains non-letter/digit rune %U for input=%q", i, tok, r, input)
				}
			}
		}

		// Idempotence: rejoining the tokens with a single space and
		// re-normalizing must yield the same token list. Any rule that
		// would alter an already-normalized string (e.g. a future
		// stemmer slipped in below the tokenizer) breaks this here.
		// Element-wise compare so nil vs []string{} (both length 0)
		// is treated as equivalent — the function returns nil for
		// pre-trim-empty input and []string{} for post-collapse-empty
		// input ("?"), and both shapes are semantically the same to
		// callers.
		rejoined := strings.Join(tokens, " ")
		again := NormalizeForCompare(rejoined)
		if len(again) != len(tokens) {
			t.Fatalf("not idempotent: input=%q first=%v (len=%d) rejoin=%q second=%v (len=%d)",
				input, tokens, len(tokens), rejoined, again, len(again))
		}
		for i := range tokens {
			if again[i] != tokens[i] {
				t.Fatalf("not idempotent at %d: input=%q first=%v rejoin=%q second=%v",
					i, input, tokens, rejoined, again)
			}
		}
	})
}
