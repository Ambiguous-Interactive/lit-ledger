package services

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/storage"
)

const (
	generatedCoverWidth  = 360
	generatedCoverHeight = 540
)

func (s *UploadService) generateEPUBCover(ctx context.Context, id string) error {
	assetID, release, err := s.lockGeneratedEPUBCover(ctx, id)
	if errors.Is(err, storage.ErrUploadStageBusy) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = release() }()
	media, err := s.sessions.ReserveGeneratedEPUBCover(ctx, id)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	file, media, err := s.openPublishedEPUBMedia(ctx, media, nil)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	if err := verifyPublishedEPUB(ctx, file, media, io.Discard); err != nil {
		return err
	}
	if err := s.coverWork.Acquire(ctx, 1); err != nil {
		return err
	}
	defer s.coverWork.Release(1)
	var imageBytes bytes.Buffer
	if err := renderGeneratedEPUBCover(&imageBytes, media.Title, media.SHA256); err != nil {
		return err
	}
	digest := sha256.Sum256(imageBytes.Bytes())
	if err := s.covers.WriteGeneratedEPUBCover(ctx, assetID, &imageBytes); err != nil {
		return err
	}
	return s.sessions.FinishGeneratedEPUBCover(ctx, id, media, hex.EncodeToString(digest[:]))
}

func (s *UploadService) cleanupGeneratedEPUBCover(ctx context.Context, id string) error {
	assetID, release, err := s.lockGeneratedEPUBCover(ctx, id)
	if errors.Is(err, storage.ErrUploadStageBusy) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = release() }()
	orphan, err := s.sessions.IsGeneratedEPUBCoverOrphan(ctx, id)
	if err != nil || !orphan {
		return err
	}
	if err := s.covers.RemoveGeneratedEPUBCover(ctx, assetID); err != nil {
		return err
	}
	return s.sessions.FinishGeneratedEPUBCoverCleanup(ctx, id)
}

func (s *UploadService) lockGeneratedEPUBCover(ctx context.Context, id string) (uuid.UUID, func() error, error) {
	assetID, err := uuid.Parse(id)
	if err != nil {
		return uuid.Nil, nil, err
	}
	release, err := s.covers.TryLockGeneratedEPUBCover(ctx, assetID)
	return assetID, release, err
}

func (s *UploadService) readGeneratedEPUBCover(ctx context.Context, id uuid.UUID, expectedSHA256 string) ([]byte, error) {
	body, err := s.readStoredGeneratedEPUBCover(ctx, id, expectedSHA256)
	if !errors.Is(err, db.ErrNotFound) {
		return body, err
	}

	release, err := s.covers.TryLockGeneratedEPUBCover(ctx, id)
	if errors.Is(err, storage.ErrUploadStageBusy) {
		return nil, db.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	requeued := false
	defer func() {
		_ = release()
		if requeued {
			s.wakeEPUBCovers()
		}
	}()

	// Another pass may have repaired the file before we obtained the lock.
	body, err = s.readStoredGeneratedEPUBCover(ctx, id, expectedSHA256)
	if !errors.Is(err, db.ErrNotFound) {
		return body, err
	}
	if err := s.sessions.RequeueGeneratedEPUBCover(ctx, id.String(), expectedSHA256); err != nil {
		return nil, err
	}
	requeued = true
	// The reader gets a 404 while the worker regenerates the cover.
	return nil, db.ErrNotFound
}

func (s *UploadService) readStoredGeneratedEPUBCover(ctx context.Context, id uuid.UUID, expectedSHA256 string) ([]byte, error) {
	file, size, err := s.covers.OpenGeneratedEPUBCover(ctx, id)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, db.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	if size <= 0 || size > maxEPUBCoverBytes {
		return nil, db.ErrNotFound
	}
	body, err := io.ReadAll(io.LimitReader(file, size+1))
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	digest := sha256.Sum256(body)
	if int64(len(body)) != size || hex.EncodeToString(digest[:]) != expectedSHA256 {
		return nil, db.ErrNotFound
	}
	return body, nil
}

func renderGeneratedEPUBCover(dest io.Writer, title, digest string) error {
	palette := [...]color.RGBA{{R: 38, G: 51, B: 84, A: 255}, {R: 35, G: 70, B: 61, A: 255}, {R: 81, G: 43, B: 52, A: 255}}
	seed := sha256.Sum256([]byte(digest))
	background := palette[int(seed[0])%len(palette)]
	canvas := image.NewRGBA(image.Rect(0, 0, generatedCoverWidth, generatedCoverHeight))
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(background), image.Point{}, draw.Src)
	accent := image.NewUniform(color.RGBA{R: 232, G: 193, B: 130, A: 255})
	draw.Draw(canvas, image.Rect(20, 24, 25, 516), accent, image.Point{}, draw.Src)
	draw.Draw(canvas, image.Rect(48, 380, 308, 383), accent, image.Point{}, draw.Src)
	for i := range 7 {
		x := 48 + i*36
		height := 25 + int(seed[i+1])%92
		draw.Draw(canvas, image.Rect(x, 510-height, x+18, 510), accent, image.Point{}, draw.Src)
	}

	regular, err := opentype.Parse(goregular.TTF)
	if err != nil {
		return err
	}
	face, err := opentype.NewFace(regular, &opentype.FaceOptions{Size: 33, DPI: 72})
	if err != nil {
		return err
	}
	defer func() { _ = face.Close() }()
	drawer := font.Drawer{Dst: canvas, Src: image.White, Face: face}
	for i, line := range generatedEPUBTitleLines(title, face) {
		drawer.Dot = fixed.P(48, 112+i*47)
		drawer.DrawString(line)
	}
	return jpeg.Encode(dest, canvas, nil)
}

func generatedEPUBTitleLines(title string, face font.Face) []string {
	const (
		maxLines = 5
		maxRunes = 256
	)
	runes := 0
	for i, r := range title {
		if runes == maxRunes {
			title = title[:i]
			break
		}
		runes++
		if !unicode.IsSpace(r) {
			if _, ok := face.GlyphAdvance(r); !ok {
				// Keep a neutral image when the title cannot be drawn with the bundled font.
				return nil
			}
		}
	}
	maxWidth := fixed.I(260)
	var lines []string
	line := ""
	for _, word := range strings.Fields(title) {
		if line != "" && font.MeasureString(face, line+" "+word) <= maxWidth {
			line += " " + word
			continue
		}
		if line != "" {
			lines = append(lines, line)
			if len(lines) == maxLines {
				return lines
			}
		}
		line = word
		if font.MeasureString(face, word) > maxWidth {
			for i := range word {
				if font.MeasureString(face, word[:i]+"…") > maxWidth {
					break
				}
				line = word[:i] + "…"
			}
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}
