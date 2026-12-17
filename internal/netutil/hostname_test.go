package netutil_test

import (
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/netutil"
)

func TestValidHostname(t *testing.T) {
	t.Parallel()

	label := strings.Repeat("a", 63)
	maxHostname := strings.Join([]string{label, label, label, strings.Repeat("a", 61)}, ".")
	for _, tc := range []struct {
		name, hostname string
		want           bool
	}{
		{name: "DNS name", hostname: "Books-2.example", want: true},
		{name: "single label", hostname: "localhost", want: true},
		{name: "Punycode", hostname: "xn--bcher-kva.example", want: true},
		{name: "IPv4", hostname: "192.0.2.1", want: true},
		{name: "IPv6", hostname: "2001:db8::1", want: true},
		{name: "max label and hostname lengths", hostname: maxHostname, want: true},
		{name: "empty hostname"},
		{name: "empty label", hostname: "books..example"},
		{name: "trailing dot", hostname: "books.example."},
		{name: "leading hyphen", hostname: "-books.example"},
		{name: "trailing hyphen", hostname: "books-.example"},
		{name: "non-ASCII", hostname: "bücher.example"},
		{name: "label too long", hostname: label + "a.example"},
		{name: "hostname too long", hostname: maxHostname + "a"},
		{name: "bracketed IPv6", hostname: "[2001:db8::1]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := netutil.ValidHostname(tc.hostname); got != tc.want {
				t.Errorf("ValidHostname(%q) = %v, want %v", tc.hostname, got, tc.want)
			}
		})
	}
}
