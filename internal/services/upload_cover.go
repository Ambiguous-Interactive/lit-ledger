package services

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"path"
	"slices"
	"strings"

	"github.com/google/uuid"
	_ "golang.org/x/image/webp"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
)

const (
	maxEPUBCoverBytes     = 2 * 1024 * 1024
	maxEPUBCoverDimension = 2500
	maxEPUBCoverPixels    = 4 * 1024 * 1024
)

// sha256Hex hashes bytes into the lowercase hex digest the cover digest
// column and the generated-cover ledger store.
func sha256Hex(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// servedCoverDigest digests the served JPEG bytes, keeping the digest empty
// when a copy produced none so the column stays NULL instead of naming the
// empty-byte representation no reader ever sees.
func servedCoverDigest(art []byte) string {
	if len(art) == 0 {
		return ""
	}
	return sha256Hex(art)
}

func publishedEPUBCoverArt(ctx context.Context, source io.ReaderAt, size int64) (db.EPUBCoverPaths, []byte, error) {
	reader := &epubArchiveReader{ctx: ctx, source: source, remaining: maxEPUBDirectoryRead}
	pkg, packagePath, members := readEPUBPackage(reader, size)
	item := pkg.coverItem()
	var paths db.EPUBCoverPaths
	var art []byte
	var renderErr error
	if item != nil {
		format, isImage := strings.CutPrefix(strings.ToLower(item.MediaType), "image/")
		if isImage && supportedEPUBCoverFormat(format) {
			memberPath := epubMemberPath(path.Dir(packagePath), item.Href)
			cover := decodeEPUBCover(members[memberPath], format)
			if memberPath != "" && cover != nil {
				switch format {
				case "jpeg", "png":
					paths.Legacy = memberPath
				case "gif", "webp":
					paths.Extended = memberPath
				}
				art, renderErr = renderPublishedEPUBCoverJPEG(cover)
			}
		}
	}
	return paths, art, errors.Join(reader.readErr, renderErr, ctx.Err())
}

// renderPublishedEPUBCoverJPEG produces the exact JPEG bytes the OPDS cover
// endpoint serves for an embedded cover. Publication, cover indexing, and
// the cover read share it so the persisted digest always describes the bytes
// a reader can observe.
func renderPublishedEPUBCoverJPEG(cover image.Image) ([]byte, error) {
	if opaque, ok := cover.(interface{ Opaque() bool }); ok && !opaque.Opaque() {
		flattened := image.NewRGBA(cover.Bounds())
		draw.Draw(flattened, flattened.Bounds(), image.White, image.Point{}, draw.Src)
		draw.Draw(flattened, flattened.Bounds(), cover, cover.Bounds().Min, draw.Over)
		cover = flattened
	}
	var output bytes.Buffer
	if err := jpeg.Encode(&output, cover, nil); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

// OPDSCoverETag returns the persisted digest of the exact JPEG bytes the
// cover endpoint serves for the scoped copy. eligible is false when no
// digest is indexed, so the caller falls back to the full read instead of
// answering 304 from an unknown representation.
func (s *UploadService) OPDSCoverETag(ctx context.Context, access db.OPDSAccess, id uuid.UUID) (digest string, eligible bool, err error) {
	sha, sizeBytes, err := s.sessions.GetOPDSCoverSHA256(ctx, access, id.String())
	if errors.Is(err, db.ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if sizeBytes <= 0 || sizeBytes > db.MaxStagedUploadBytes {
		return "", false, nil
	}
	return sha, sha != "", nil
}

func (p epubPackageDocument) coverItem() *epubManifestItem {
	var cover *epubManifestItem
	for i := range p.Manifest.Items {
		item := &p.Manifest.Items[i]
		if slices.Contains(strings.Fields(item.Properties), "cover-image") {
			if cover != nil {
				return nil
			}
			cover = item
		}
	}
	if cover != nil {
		return cover
	}
	// EPUB 2 identifies the image by manifest ID in the package metadata.
	var legacyID string
	for _, meta := range p.Metadata.Meta {
		if meta.Name == "cover" && meta.Content != "" {
			if legacyID != "" {
				return nil
			}
			legacyID = meta.Content
		}
	}
	if legacyID != "" {
		for i := range p.Manifest.Items {
			item := &p.Manifest.Items[i]
			if item.ID == legacyID {
				if cover != nil {
					return nil
				}
				cover = item
			}
		}
	}
	return cover
}

func supportedEPUBCoverFormat(format string) bool {
	switch format {
	case "jpeg", "png", "gif", "webp":
		return true
	default:
		return false
	}
}

func decodeEPUBCover(member *zip.File, expectedFormat string) image.Image {
	if member == nil || !member.Mode().IsRegular() {
		return nil
	}
	data, ok := readEPUBMember(member, maxEPUBCoverBytes)
	if !ok {
		return nil
	}
	source := bytes.NewReader(data)
	config, format, err := image.DecodeConfig(source)
	if err != nil || !supportedEPUBCoverFormat(format) ||
		(expectedFormat != "" && expectedFormat != format) ||
		config.Width <= 0 || config.Width > maxEPUBCoverDimension ||
		config.Height <= 0 || config.Height > maxEPUBCoverDimension ||
		config.Width*config.Height > maxEPUBCoverPixels {
		return nil
	}
	source.Reset(data)
	cover, _, err := image.Decode(source)
	if err != nil {
		return nil
	}
	canvas := image.Rect(0, 0, config.Width, config.Height)
	if format == "gif" && cover.Bounds() != canvas {
		// GIF decoding returns the positioned first frame, which can be smaller
		// than the logical canvas. The transparent remainder gets the JPEG matte.
		firstFrame := image.NewRGBA(canvas)
		draw.Draw(firstFrame, cover.Bounds(), cover, cover.Bounds().Min, draw.Src)
		return firstFrame
	}
	return cover
}

// ReadOPDSEPUBCover serves embedded or generated art for the same scoped copy as the download.
func (s *UploadService) ReadOPDSEPUBCover(ctx context.Context, access db.OPDSAccess, id uuid.UUID) ([]byte, error) {
	if err := s.coverWork.Acquire(ctx, 1); err != nil {
		return nil, err
	}
	defer s.coverWork.Release(1)
	file, media, err := s.OpenOPDSEPUB(ctx, access, id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	if media.SizeBytes <= 0 || media.SizeBytes > db.MaxStagedUploadBytes {
		return nil, db.ErrNotFound
	}
	if media.CoverPath == "" {
		if media.GeneratedCoverSHA256 != "" {
			return s.readGeneratedEPUBCover(ctx, id, media.GeneratedCoverSHA256)
		}
		return nil, db.ErrNotFound
	}
	reader := &epubArchiveReader{ctx: ctx, source: file, remaining: maxEPUBDirectoryRead}
	members := readEPUBDirectory(reader, media.SizeBytes)
	cover := decodeEPUBCover(members[media.CoverPath], "")
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if reader.readErr != nil {
		return nil, reader.readErr
	}
	if cover == nil {
		return nil, db.ErrNotFound
	}
	body, err := renderPublishedEPUBCoverJPEG(cover)
	if err != nil {
		return nil, err
	}
	// The digest backfill is an optimization: a failed write only costs the
	// next request the same full read, so serving continues without it.
	_ = s.sessions.SaveEPUBCoverSHA256(ctx, id.String(), media, sha256Hex(body))
	return body, nil
}
