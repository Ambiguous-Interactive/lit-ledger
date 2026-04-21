package connector

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestHasCapability(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		caps []Capability
		want Capability
		ok   bool
	}{
		{"present", []Capability{CapOneShotImport, CapTestConnection}, CapOneShotImport, true},
		{"absent", []Capability{CapOneShotImport}, CapContinuousSync, false},
		{"empty", nil, CapOneShotImport, false},
		{"multi", []Capability{CapOneShotImport, CapContinuousSync, CapTestConnection}, CapContinuousSync, true},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := &Fake{SourceIDValue: "calibre", CapsValue: tt.caps}
			if got := HasCapability(f, tt.want); got != tt.ok {
				t.Errorf("HasCapability(%v, %v) = %v, want %v", tt.caps, tt.want, got, tt.ok)
			}
		})
	}

	if HasCapability(nil, CapOneShotImport) {
		t.Errorf("HasCapability(nil, ...) = true, want false")
	}
}

func TestFake_DispatchByCapability(t *testing.T) {
	t.Parallel()

	// No caps declared → every method returns ErrUnsupported.
	empty := &Fake{SourceIDValue: "calibre"}
	if err := empty.Test(context.Background(), Config{}); !errors.Is(err, ErrUnsupported) {
		t.Errorf("Test unsupported: got %v", err)
	}
	if _, err := empty.ImportOnce(context.Background(), Config{}, nil); !errors.Is(err, ErrUnsupported) {
		t.Errorf("ImportOnce unsupported: got %v", err)
	}
	if _, err := empty.Sync(context.Background(), Config{}); !errors.Is(err, ErrUnsupported) {
		t.Errorf("Sync unsupported: got %v", err)
	}

	// All caps declared → default behavior returns zero report / nil error.
	full := &Fake{
		SourceIDValue: "calibre",
		CapsValue:     []Capability{CapOneShotImport, CapContinuousSync, CapTestConnection},
	}
	if err := full.Test(context.Background(), Config{}); err != nil {
		t.Errorf("Test supported: got %v", err)
	}
	if rep, err := full.ImportOnce(context.Background(), Config{}, nil); err != nil || rep == nil {
		t.Errorf("ImportOnce supported: got rep=%v err=%v", rep, err)
	}
	if rep, err := full.Sync(context.Background(), Config{}); err != nil || rep == nil {
		t.Errorf("Sync supported: got rep=%v err=%v", rep, err)
	}
}

func TestFake_SettingsSchemaValidJSON(t *testing.T) {
	t.Parallel()
	f := &Fake{SourceIDValue: "calibre"}
	var any map[string]any
	if err := json.Unmarshal(f.SettingsSchema(), &any); err != nil {
		t.Fatalf("default schema not valid JSON: %v", err)
	}
}
