package connector

import (
	"context"
	"encoding/json"
	"io"
)

// Fake is a configurable Connector implementation used by tests in this
// and dependent packages (handler tests, scheduler tests). It is kept in
// the production file set (rather than behind a build tag) so callers in
// other test binaries can reach it without jumping through build-tag
// hoops; the type contains no runtime dependencies and adds no weight to
// the production binary beyond its own method set.
//
// Behavioral contract:
//   - If a *Func field is nil and the corresponding capability is NOT in
//     CapsValue, the method returns ErrUnsupported (mirroring real
//     connectors).
//   - If a *Func field is nil but the capability IS declared, the method
//     returns a zero SyncReport with nil error. Tests that care about
//     the dispatch path should set the *Func field explicitly.
type Fake struct {
	SourceIDValue string
	CapsValue     []Capability
	SchemaValue   json.RawMessage

	TestErr        error
	TestFunc       func(context.Context, Config) error
	ImportOnceFunc func(context.Context, Config, io.Reader) (*SyncReport, error)
	SyncFunc       func(context.Context, Config) (*SyncReport, error)
}

// SourceID returns the configured SourceIDValue.
func (f *Fake) SourceID() string { return f.SourceIDValue }

// Capabilities returns the configured CapsValue slice.
func (f *Fake) Capabilities() []Capability { return f.CapsValue }

// SettingsSchema returns the configured SchemaValue. If unset, returns
// the trivial empty-object schema so callers always get valid JSON.
func (f *Fake) SettingsSchema() json.RawMessage {
	if len(f.SchemaValue) > 0 {
		return f.SchemaValue
	}
	return json.RawMessage(`{"type":"object","properties":{}}`)
}

// Test dispatches to TestFunc if set, otherwise returns TestErr (which
// may itself be nil) when CapTestConnection is declared; returns
// ErrUnsupported otherwise.
func (f *Fake) Test(ctx context.Context, cfg Config) error {
	if f.TestFunc != nil {
		return f.TestFunc(ctx, cfg)
	}
	if !HasCapability(f, CapTestConnection) {
		return ErrUnsupported
	}
	return f.TestErr
}

// ImportOnce dispatches to ImportOnceFunc if set, otherwise honors the
// declared CapOneShotImport capability: returns a zero SyncReport if the
// cap is declared, ErrUnsupported otherwise.
func (f *Fake) ImportOnce(ctx context.Context, cfg Config, payload io.Reader) (*SyncReport, error) {
	if f.ImportOnceFunc != nil {
		return f.ImportOnceFunc(ctx, cfg, payload)
	}
	if !HasCapability(f, CapOneShotImport) {
		return nil, ErrUnsupported
	}
	return &SyncReport{}, nil
}

// Sync dispatches to SyncFunc if set, otherwise honors the declared
// CapContinuousSync capability: returns a zero SyncReport if the cap is
// declared, ErrUnsupported otherwise.
func (f *Fake) Sync(ctx context.Context, cfg Config) (*SyncReport, error) {
	if f.SyncFunc != nil {
		return f.SyncFunc(ctx, cfg)
	}
	if !HasCapability(f, CapContinuousSync) {
		return nil, ErrUnsupported
	}
	return &SyncReport{}, nil
}
