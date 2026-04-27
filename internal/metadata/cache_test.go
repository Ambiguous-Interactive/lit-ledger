package metadata

import (
	"testing"
	"time"
)

// TestCache_CrossTypeRetrievalReturnsOkFalse pins the P1-5 invariant:
// a Get against a key stored via SetCandidates returns ok=false (not
// "found but with nil metadata"), and vice versa for GetCandidates
// against Set. Without the kind discriminator, the title-search code
// path would silently see a no-data hit when ISBN and title cache
// keys collided (e.g. via a buggy key builder upstream).
func TestCache_CrossTypeRetrievalReturnsOkFalse(t *testing.T) {
	t.Parallel()

	c := NewCache(time.Hour)

	// Stored as candidates; Get must not see this as a metadata hit.
	c.SetCandidates("k1", []Candidate{{Metadata: BookMetadata{Title: "From Candidates"}, Confidence: 0.9, Reason: ReasonOriginal}}, "{}")
	if md, _, ok := c.Get("k1"); ok {
		t.Errorf("Get against candidates entry: got ok=true (md=%+v), want ok=false", md)
	}

	// Stored as metadata; GetCandidates must not see this as a
	// candidates hit.
	c.Set("k2", &BookMetadata{Title: "From Metadata"}, "{}")
	if cs, _, ok := c.GetCandidates("k2"); ok {
		t.Errorf("GetCandidates against metadata entry: got ok=true (cs=%+v), want ok=false", cs)
	}

	// Round-trip: Get hits its own kind.
	if md, _, ok := c.Get("k2"); !ok || md == nil || md.Title != "From Metadata" {
		t.Errorf("Get same-kind: ok=%v md=%+v", ok, md)
	}
	if cs, _, ok := c.GetCandidates("k1"); !ok || len(cs) != 1 || cs[0].Metadata.Title != "From Candidates" {
		t.Errorf("GetCandidates same-kind: ok=%v cs=%+v", ok, cs)
	}
}

// TestCache_DeepCopyOnSetAndGet asserts P1-6: mutations to a
// returned slice (e.g. appending to Authors, or nuking elements)
// MUST NOT poison subsequent retrievals. The cache stores a deep
// copy on Set, returns a deep copy on Get.
func TestCache_DeepCopyOnSetAndGet(t *testing.T) {
	t.Parallel()

	c := NewCache(time.Hour)
	original := &BookMetadata{
		Title:      "Foundation",
		Authors:    []string{"Isaac Asimov"},
		Publishers: []string{"Gnome Press"},
		Categories: []string{"Sci-Fi"},
	}

	c.Set("k", original, "{}")

	// Mutate the input post-Set: must not affect the cached value.
	original.Authors[0] = "MUTATED"
	original.Authors = append(original.Authors, "Extra")

	got1, _, ok := c.Get("k")
	if !ok || got1 == nil {
		t.Fatalf("Get k: ok=%v got=%v", ok, got1)
	}
	if got1.Authors[0] != "Isaac Asimov" {
		t.Errorf("Set did not deep-copy Authors[0]; got %q want \"Isaac Asimov\"", got1.Authors[0])
	}
	if len(got1.Authors) != 1 {
		t.Errorf("Set did not deep-copy Authors length; got %d want 1", len(got1.Authors))
	}

	// Mutate the returned value: must not affect a subsequent Get.
	got1.Authors[0] = "POISON"
	got1.Authors = append(got1.Authors, "Extra")

	got2, _, ok := c.Get("k")
	if !ok || got2 == nil {
		t.Fatalf("second Get k: ok=%v got=%v", ok, got2)
	}
	if got2.Authors[0] != "Isaac Asimov" {
		t.Errorf("Get did not deep-copy Authors[0]; got %q want \"Isaac Asimov\"", got2.Authors[0])
	}
	if len(got2.Authors) != 1 {
		t.Errorf("Get did not deep-copy Authors length; got %d want 1", len(got2.Authors))
	}
}

// TestCache_DeepCopyForCandidates pairs with the metadata test above:
// Candidate.Metadata.Authors mutations must not bleed across
// Get/Set boundaries.
func TestCache_DeepCopyForCandidates(t *testing.T) {
	t.Parallel()

	c := NewCache(time.Hour)
	cs := []Candidate{
		{
			Metadata: BookMetadata{Title: "Foundation", Authors: []string{"Isaac Asimov"}},
			Reason:   ReasonOriginal,
		},
	}
	c.SetCandidates("k", cs, "{}")

	cs[0].Metadata.Authors[0] = "MUTATED-IN-INPUT"

	got1, _, ok := c.GetCandidates("k")
	if !ok || len(got1) != 1 {
		t.Fatalf("GetCandidates: ok=%v len=%d", ok, len(got1))
	}
	if got1[0].Metadata.Authors[0] != "Isaac Asimov" {
		t.Errorf("SetCandidates did not deep-copy Authors[0]; got %q", got1[0].Metadata.Authors[0])
	}

	got1[0].Metadata.Authors[0] = "MUTATED-IN-OUTPUT"
	got2, _, ok := c.GetCandidates("k")
	if !ok || len(got2) != 1 {
		t.Fatalf("second GetCandidates: ok=%v len=%d", ok, len(got2))
	}
	if got2[0].Metadata.Authors[0] != "Isaac Asimov" {
		t.Errorf("GetCandidates did not deep-copy Authors[0]; got %q", got2[0].Metadata.Authors[0])
	}
}
