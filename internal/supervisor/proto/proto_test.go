package proto_test

import (
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/supervisor/proto"
)

// TestRequestValidate exercises every supported Action and the rejection
// paths for empty DepID and unknown Action. Table-driven per project
// convention (rule #6 in CLAUDE.md).
func TestRequestValidate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		request proto.Request
		wantErr string
	}{
		{
			name:    "ensure with depID is valid",
			request: proto.Request{Action: proto.ActionEnsure, DepID: "calibre"},
		},
		{
			name:    "stop with depID is valid",
			request: proto.Request{Action: proto.ActionStop, DepID: "calibre"},
		},
		{
			name:    "restart with depID is valid",
			request: proto.Request{Action: proto.ActionRestart, DepID: "ollama"},
		},
		{
			name:    "status with depID is valid",
			request: proto.Request{Action: proto.ActionStatus, DepID: "ollama"},
		},
		{
			name:    "empty depID is rejected",
			request: proto.Request{Action: proto.ActionEnsure},
			wantErr: "depId is required",
		},
		{
			name:    "empty action is rejected",
			request: proto.Request{DepID: "calibre"},
			wantErr: "not in the allowlist",
		},
		{
			name:    "unknown action is rejected",
			request: proto.Request{Action: proto.Action("delete"), DepID: "calibre"},
			wantErr: "not in the allowlist",
		},
		{
			name:    "case-mismatched action is rejected",
			request: proto.Request{Action: proto.Action("Ensure"), DepID: "calibre"},
			wantErr: "not in the allowlist",
		},
		// N4: DepID character set is enforced. The allowed set mirrors
		// internal/deps's DependencyID: lowercase alphanumerics, hyphen,
		// underscore, max length 31, must start with a letter or digit.
		{
			name:    "uppercase depID is rejected",
			request: proto.Request{Action: proto.ActionEnsure, DepID: "Calibre"},
			wantErr: "invalid character set",
		},
		{
			name:    "depID with slash is rejected",
			request: proto.Request{Action: proto.ActionEnsure, DepID: "calibre/etc"},
			wantErr: "invalid character set",
		},
		{
			name:    "depID with shell metachar is rejected",
			request: proto.Request{Action: proto.ActionEnsure, DepID: "calibre;rm"},
			wantErr: "invalid character set",
		},
		{
			name:    "depID with whitespace is rejected",
			request: proto.Request{Action: proto.ActionEnsure, DepID: "calibre evil"},
			wantErr: "invalid character set",
		},
		{
			name:    "depID with leading hyphen is rejected",
			request: proto.Request{Action: proto.ActionEnsure, DepID: "-calibre"},
			wantErr: "invalid character set",
		},
		{
			name:    "overlong depID is rejected",
			request: proto.Request{Action: proto.ActionEnsure, DepID: "abcdefghijklmnopqrstuvwxyzabcdef0"}, // 33 chars
			wantErr: "invalid character set",
		},
		{
			name:    "depID with hyphen is accepted",
			request: proto.Request{Action: proto.ActionEnsure, DepID: "calibre-1"},
		},
		{
			name:    "depID with underscore is accepted",
			request: proto.Request{Action: proto.ActionEnsure, DepID: "calibre_1"},
		},
		{
			name:    "depID with leading digit is accepted",
			request: proto.Request{Action: proto.ActionEnsure, DepID: "0calibre"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.request.Validate()
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate() unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Validate() expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Validate() error = %q, want substring %q", err.Error(), tc.wantErr)
			}
		})
	}
}

// TestAllActionsHasNoDuplicates is a defensive check: AllActions is the
// allowlist used by the rpc contract test, and a duplicate would silently
// pass while masking a missing constant.
func TestAllActionsHasNoDuplicates(t *testing.T) {
	t.Parallel()

	seen := make(map[proto.Action]struct{}, len(proto.AllActions))
	for _, action := range proto.AllActions {
		if _, dup := seen[action]; dup {
			t.Fatalf("AllActions contains duplicate %q", string(action))
		}
		seen[action] = struct{}{}
	}
}
