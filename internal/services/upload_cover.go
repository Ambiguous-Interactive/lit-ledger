package services

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"image"
	"image/draw"
	"image/jpeg"
	_ "image/png" // Register PNG alongside JPEG for decoding embedded covers.
	"io"
	"path"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/wallstop/lit-ledger/internal/db"
)

const (
	maxEPUBCoverBytes     = 2 * 1024 * 1024
	maxEPUBCoverDimension = 2500
	maxEPUBCoverPixels    = 4 * 1024 * 1024
)

func publishedEPUBCoverPath(ctx context.Context, source io.ReaderAt, size int64) (string, error) {
	reader := &epubArchiveReader{ctx: ctx, source: source, remaining: maxEPUBDirectoryRead}
	pkg, packagePath, members := readEPUBPackage(reader, size)
	item := pkg.coverItem()
	var memberPath string
	if item != nil {
		mediaType := strings.ToLower(item.MediaType)
		switch mediaType {
		case "image/jpeg", "image/png":
			memberPath = epubMemberPath(path.Dir(packagePath), item.Href)
			if memberPath != "" && decodeEPUBCover(members[memberPath], mediaType) == nil {
				memberPath = ""
			}
		}
	}
	return memberPath, errors.Join(reader.readErr, ctx.Err())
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

func decodeEPUBCover(member *zip.File, mediaType string) image.Image {
	if member == nil || !member.Mode().IsRegular() {
		return nil
	}
	data, ok := readEPUBMember(member, maxEPUBCoverBytes)
	if !ok {
		return nil
	}
	source := bytes.NewReader(data)
	config, format, err := image.DecodeConfig(source)
	if err != nil || (format != "jpeg" && format != "png") ||
		(mediaType != "" && mediaType != "image/"+format) ||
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
	return cover
}

// ReadOPDSEPUBCover serves a normalized raster from the same scoped copy as
// the download. The EPUB remains the source of both the book and its cover.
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
	if media.CoverPath == "" || media.SizeBytes <= 0 || media.SizeBytes > db.MaxStagedUploadBytes {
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
