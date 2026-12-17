// Package koreader implements the document aliases understood by KOReader.
package koreader

import (
	"crypto/md5" //#nosec G501 -- MD5 is required for KOReader document aliases
	"encoding/hex"
	"hash"
)

const sampleSize = 1024

// partialMD5 reads 1 KiB at offset zero and at powers of four starting at 1 KiB.
var sampleOffsets = [...]int64{0, 1 << 10, 1 << 12, 1 << 14, 1 << 16, 1 << 18, 1 << 20, 1 << 22, 1 << 24, 1 << 26, 1 << 28, 1 << 30}

// DocumentSampler computes the same alias from a sequential copy of the EPUB.
type DocumentSampler struct {
	digest     hash.Hash
	position   int64
	nextSample int
}

// NewDocumentSampler returns a writer that samples the bytes passing through it.
func NewDocumentSampler() *DocumentSampler {
	//#nosec G401 -- reader protocol alias, never the asset identity
	return &DocumentSampler{digest: md5.New()}
}

// Write records the subset of p belonging to the protocol's sample ranges.
func (s *DocumentSampler) Write(p []byte) (int, error) {
	end := s.position + int64(len(p))
	for s.nextSample < len(sampleOffsets) {
		start := sampleOffsets[s.nextSample]
		if end <= start {
			break
		}
		sampleEnd := start + sampleSize
		first := max(start, s.position)
		last := min(sampleEnd, end)
		if first < last {
			_, _ = s.digest.Write(p[first-s.position : last-s.position])
		}
		if end < sampleEnd {
			break
		}
		s.nextSample++
	}
	s.position = end
	return len(p), nil
}

// Digest returns the KOReader alias for the bytes seen so far.
func (s *DocumentSampler) Digest() string {
	return hex.EncodeToString(s.digest.Sum(nil))
}
