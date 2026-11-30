package koreader

import (
	"crypto/md5" //#nosec G501 -- expected checksum from the KOReader wire protocol
	"fmt"
	"testing"
)

func TestDocumentSamplingMatchesKOReaderRanges(t *testing.T) {
	t.Parallel()
	content := make([]byte, 17000)
	for i := range content {
		content[i] = byte((i ^ (i >> 6)) & 0xff)
	}
	for _, size := range []int{0, 173, 1024, 1757, 2048, 3500, 4096, 4489, 5120, 16511, len(content)} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			var samples []byte
			for _, offset := range []int{0, 1024, 4096, 16384} {
				if offset < size {
					samples = append(samples, content[offset:min(size, offset+1024)]...)
				}
			}
			//#nosec G401 -- KOReader sample wire-format fixture
			want := fmt.Sprintf("%x", md5.Sum(samples))
			stream := NewDocumentSampler()
			for start := 0; start < size; start += 379 {
				part := content[start:min(size, start+379)]
				if n, err := stream.Write(part); err != nil || n != len(part) {
					t.Fatalf("sample write recorded %d of %d bytes: %v", n, len(part), err)
				}
			}
			if got := stream.Digest(); got != want {
				t.Fatalf("stream digest = %q, want %q", got, want)
			}

		})
	}
}
