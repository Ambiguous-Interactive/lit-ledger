package db

import (
	"encoding/json"
	"slices"
	"testing"
)

// The tags baseline key must distinguish a failed tags read (nil — the key
// is absent, so the next sync treats tags as never observed and cannot
// mistake a recovery path for an observed empty set) from an observed empty
// set (the key stores []), the same per-key presence rule the other fields
// follow.
func TestMarshalCalibreFieldsBaselineTagsPresence(t *testing.T) {
	t.Run("a nil set leaves the key absent", func(t *testing.T) {
		encoded, err := MarshalCalibreFieldsBaseline(CalibreSourceFields{Observed: true, Tags: nil})
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]json.RawMessage
		if err := json.Unmarshal([]byte(encoded), &doc); err != nil {
			t.Fatal(err)
		}
		if _, present := doc["tags"]; present {
			t.Fatalf("baseline %s carries a tags key, want it absent so the read sees no baseline", encoded)
		}
	})

	t.Run("an observed empty set stores an empty array", func(t *testing.T) {
		encoded, err := MarshalCalibreFieldsBaseline(CalibreSourceFields{Observed: true, Tags: []string{}})
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]json.RawMessage
		if err := json.Unmarshal([]byte(encoded), &doc); err != nil {
			t.Fatal(err)
		}
		raw, present := doc["tags"]
		if !present || string(raw) != "[]" {
			t.Fatalf("baseline %s tags = %q (present %t), want []", encoded, string(raw), present)
		}
	})

	t.Run("an observed set stores its names", func(t *testing.T) {
		encoded, err := MarshalCalibreFieldsBaseline(CalibreSourceFields{Observed: true, Tags: []string{"Sci-Fi", "Imported"}})
		if err != nil {
			t.Fatal(err)
		}
		var doc calibreFieldsBaseline
		if err := json.Unmarshal([]byte(encoded), &doc); err != nil {
			t.Fatal(err)
		}
		var names []string
		if err := json.Unmarshal(doc.Tags, &names); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(names, []string{"Sci-Fi", "Imported"}) {
			t.Fatalf("stored tags = %v, want the observed set", names)
		}
	})
}
