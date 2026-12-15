// Command dump-registry prints the media-source registry as tab-separated
// rows of "<ID>\t<Surfaced>" (one per line) to stdout.
//
// It exists to give shell lints (scripts/lint-source-coverage.sh) a
// gofmt-agnostic way to enumerate registry entries: parsing Go source
// with awk breaks the moment a registry literal spans multiple lines,
// but importing the package yields the authoritative list.
package main

import (
	"fmt"
	"os"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources"
)

func main() {
	for _, s := range sources.All() {
		if _, err := fmt.Fprintf(os.Stdout, "%s\t%t\n", s.ID, s.Surfaced); err != nil {
			fmt.Fprintf(os.Stderr, "dump-registry: write failed: %v\n", err)
			os.Exit(1)
		}
	}
}
