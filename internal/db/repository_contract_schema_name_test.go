package db

import (
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// TestRepositoryContractPostgresSchemaName exercises the pure schema-name
// builder without a live Postgres so the contract holds in environments (like
// CI orchestration) that cannot stand up a database. It asserts the
// invariants the isolated-schema fix depends on: every name fits within
// postgresMaxIdentifierBytes (so Postgres never silently truncates it), the
// stable test-owned prefix survives, the full uniqueness suffix is never
// truncated, only the human-readable slug is shortened, and identical inputs
// are deterministic while distinct timestamps stay unique.
func TestRepositoryContractPostgresSchemaName(t *testing.T) {
	const pid = 4242
	const nanos = int64(1716595200000000000)
	suffix := "_" + strconv.FormatInt(int64(pid), 36) + "_" + strconv.FormatInt(nanos, 36)

	// boundarySlug yields a name whose byte length is exactly
	// postgresMaxIdentifierBytes with no truncation.
	boundarySlug := strings.Repeat("b", postgresMaxIdentifierBytes-len(repositoryContractTestSchemaPrefix)-len(suffix))
	// oversizeSlug forces slug truncation.
	oversizeSlug := strings.Repeat("x", 200)

	for _, tc := range []struct {
		name string
		slug string
	}{
		{name: "short slug not truncated", slug: "tags"},
		{name: "real long contract slug", slug: "notification_delivery_preferences"},
		{name: "exactly 63 byte boundary not truncated", slug: boundarySlug},
		{name: "oversize slug truncated", slug: oversizeSlug},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, truncated := repositoryContractPostgresSchemaName(tc.slug, pid, nanos)

			// The untruncated name would be prefix + slug + suffix; truncation
			// is expected exactly when that exceeds the byte budget.
			wantTruncated := len(repositoryContractTestSchemaPrefix)+len(tc.slug)+len(suffix) > postgresMaxIdentifierBytes

			if len(got) > postgresMaxIdentifierBytes {
				t.Fatalf("schema name %q is %d bytes, want <= %d", got, len(got), postgresMaxIdentifierBytes)
			}
			if truncated != wantTruncated {
				t.Fatalf("truncated = %v, want %v (name %q, len=%d)", truncated, wantTruncated, got, len(got))
			}
			if !strings.HasPrefix(got, repositoryContractTestSchemaPrefix) {
				t.Fatalf("schema name %q missing stable prefix %q", got, repositoryContractTestSchemaPrefix)
			}
			if !strings.HasSuffix(got, suffix) {
				t.Fatalf("schema name %q missing full uniqueness suffix %q", got, suffix)
			}
			if !isLowercasePostgresIdentifier(got) {
				t.Fatalf("schema name %q is not a valid lowercase Postgres identifier", got)
			}
			if truncated && len(got) != postgresMaxIdentifierBytes {
				t.Fatalf("truncated schema name %q is %d bytes, want exactly %d", got, len(got), postgresMaxIdentifierBytes)
			}
		})
	}

	t.Run("deterministic for identical inputs", func(t *testing.T) {
		first, _ := repositoryContractPostgresSchemaName(oversizeSlug, pid, nanos)
		second, _ := repositoryContractPostgresSchemaName(oversizeSlug, pid, nanos)
		if first != second {
			t.Fatalf("non-deterministic schema names %q != %q", first, second)
		}
	})

	t.Run("unique across distinct nanos for the same long slug", func(t *testing.T) {
		first, firstTruncated := repositoryContractPostgresSchemaName(oversizeSlug, pid, nanos)
		second, secondTruncated := repositoryContractPostgresSchemaName(oversizeSlug, pid, nanos+1)
		if !firstTruncated || !secondTruncated {
			t.Fatalf("expected both long-slug names to be truncated, got %v and %v", firstTruncated, secondTruncated)
		}
		if first == second {
			t.Fatalf("schema names collided across distinct nanos: %q", first)
		}
		if len(first) > postgresMaxIdentifierBytes || len(second) > postgresMaxIdentifierBytes {
			t.Fatalf("collision-avoidance names exceed limit: %q (%d), %q (%d)", first, len(first), second, len(second))
		}
	})

	t.Run("distinct long slugs sharing a truncated prefix never collide", func(t *testing.T) {
		// Both slugs share the same leading bytes well past the truncation
		// budget, so the visible (shortened) slug component is identical; they
		// differ only in their trailing bytes, which truncation would otherwise
		// drop. The full-slug hash must keep the names distinct.
		sharedPrefix := strings.Repeat("x", 200)
		firstSlug := sharedPrefix + "_alpha"
		secondSlug := sharedPrefix + "_beta"

		first, firstTruncated := repositoryContractPostgresSchemaName(firstSlug, pid, nanos)
		second, secondTruncated := repositoryContractPostgresSchemaName(secondSlug, pid, nanos)

		if !firstTruncated || !secondTruncated {
			t.Fatalf("expected both prefix-sharing slugs to truncate, got %v and %v", firstTruncated, secondTruncated)
		}
		if first == second {
			t.Fatalf("distinct long slugs sharing a truncated prefix collided to %q (same pid+nanos)", first)
		}
		for _, name := range []string{first, second} {
			if len(name) > postgresMaxIdentifierBytes {
				t.Fatalf("collision-proof name %q is %d bytes, want <= %d", name, len(name), postgresMaxIdentifierBytes)
			}
			if !strings.HasPrefix(name, repositoryContractTestSchemaPrefix) {
				t.Fatalf("collision-proof name %q missing stable prefix %q", name, repositoryContractTestSchemaPrefix)
			}
			if !strings.HasSuffix(name, suffix) {
				t.Fatalf("collision-proof name %q missing full uniqueness suffix %q", name, suffix)
			}
			if !isLowercasePostgresIdentifier(name) {
				t.Fatalf("collision-proof name %q is not a valid lowercase Postgres identifier", name)
			}
		}

		// Determinism survives the hash path: the same full slug always yields
		// the same name.
		again, _ := repositoryContractPostgresSchemaName(firstSlug, pid, nanos)
		if again != first {
			t.Fatalf("non-deterministic collision-proof name %q != %q", again, first)
		}
	})

	t.Run("negative pid still yields a valid identifier", func(t *testing.T) {
		// os.Getpid() is always positive, but the pure builder must stay total:
		// a negative pid must not leak a '-' into the (sign-free) identifier.
		got, _ := repositoryContractPostgresSchemaName("tags", -4242, nanos)
		if !isLowercasePostgresIdentifier(got) {
			t.Fatalf("schema name %q from a negative pid is not a valid identifier", got)
		}
		if strings.Contains(got, "-") {
			t.Fatalf("schema name %q contains an invalid '-' from a negative pid", got)
		}
	})

	t.Run("multibyte slug truncation never splits a rune", func(t *testing.T) {
		// Each "é" is two UTF-8 bytes; truncation must stop on a rune boundary.
		got, truncated := repositoryContractPostgresSchemaName(strings.Repeat("é", 100), pid, nanos)
		if !truncated {
			t.Fatalf("expected truncation for oversize multibyte slug, got name %q", got)
		}
		if !utf8.ValidString(got) {
			t.Fatalf("schema name %q is not valid UTF-8 (truncation split a rune)", got)
		}
		if len(got) > postgresMaxIdentifierBytes {
			t.Fatalf("multibyte truncated name %q is %d bytes, want <= %d", got, len(got), postgresMaxIdentifierBytes)
		}
	})
}

// TestRepositoryContractPostgresSchemaPrefix asserts the recognizable prefix is
// always a true prefix of the names the builder produces, so the isolation
// assertion's HasPrefix fallback can never reject a legitimately-created schema.
func TestRepositoryContractPostgresSchemaPrefix(t *testing.T) {
	const pid = 7
	const nanos = int64(1716595200000000123)

	for _, slug := range []string{
		"tags",
		"notification_delivery_preferences",
		strings.Repeat("z", 300),
	} {
		t.Run(slug[:min(len(slug), 24)], func(t *testing.T) {
			name, _ := repositoryContractPostgresSchemaName(slug, pid, nanos)
			prefix := repositoryContractPostgresSchemaPrefix(slug)
			if !strings.HasPrefix(name, prefix) {
				t.Fatalf("prefix %q is not a prefix of generated name %q", prefix, name)
			}
			if !strings.HasPrefix(prefix, repositoryContractTestSchemaPrefix) {
				t.Fatalf("prefix %q does not start with stable test-owned prefix %q", prefix, repositoryContractTestSchemaPrefix)
			}
		})
	}
}

func isLowercasePostgresIdentifier(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		switch {
		case r >= 'a' && r <= 'z':
		case r == '_':
		case r >= '0' && r <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}
