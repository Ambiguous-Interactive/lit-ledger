package services

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
)

func TestPublishedEPUBCoverPath(t *testing.T) {
	t.Parallel()

	const pngItem = `<item id="art" href="../Images/Front%20Cover.png" media-type="image/png" properties="cover-image"/>`
	const legacyMeta = `<meta name="cover" content="art"/>`
	const jpegItem = `<item id="art" href="../Images/Front%20Cover.jpg" media-type="image/jpeg"/>`
	var pngImage, jpegImage, wideImage bytes.Buffer
	if err := png.Encode(&pngImage, image.NewRGBA(image.Rect(0, 0, 8, 12))); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&jpegImage, image.NewGray(image.Rect(0, 0, 8, 12)), nil); err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(&wideImage, image.NewRGBA(image.Rect(0, 0, maxEPUBCoverDimension+1, 1))); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		metadata string
		manifest string
		image    []byte
		want     string
	}{
		{"EPUB 3 PNG", "", pngItem, pngImage.Bytes(), "Images/Front Cover.png"},
		{"case-insensitive media type", "", strings.Replace(pngItem, "image/png", "IMAGE/PNG", 1), pngImage.Bytes(), "Images/Front Cover.png"},
		{"EPUB 2 JPEG", legacyMeta, jpegItem, jpegImage.Bytes(), "Images/Front Cover.jpg"},
		{"EPUB 3 takes precedence", legacyMeta, jpegItem + pngItem, pngImage.Bytes(), "Images/Front Cover.png"},
		{"ambiguous EPUB 3 covers", "", pngItem + pngItem, pngImage.Bytes(), ""},
		{"ambiguous EPUB 2 covers", legacyMeta + legacyMeta, jpegItem, jpegImage.Bytes(), ""},
		{"missing manifest ID", legacyMeta, "", pngImage.Bytes(), ""},
		{"external URL", "", `<item href="https://example.test/art.png" media-type="image/png" properties="cover-image"/>`, pngImage.Bytes(), ""},
		{"archive traversal", "", `<item href="../../Images/Front%20Cover.png" media-type="image/png" properties="cover-image"/>`, pngImage.Bytes(), ""},
		{"active content", "", `<item href="../Images/Front%20Cover.png" media-type="image/svg+xml" properties="cover-image"/>`, []byte("<svg/>"), ""},
		{"mislabelled image", "", pngItem, jpegImage.Bytes(), ""},
		{"damaged raster", "", pngItem, pngImage.Bytes()[:pngImage.Len()-16], ""},
		{"oversized dimensions", "", pngItem, wideImage.Bytes(), ""},
		{"oversized member", "", pngItem, make([]byte, maxEPUBCoverBytes+1), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var data bytes.Buffer
			writer := zip.NewWriter(&data)
			add := func(name string, method uint16, body []byte) {
				t.Helper()
				member, err := writer.CreateHeader(&zip.FileHeader{Name: name, Method: method})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := member.Write(body); err != nil {
					t.Fatal(err)
				}
			}
			add("mimetype", zip.Store, []byte(epubMimeType))
			add("META-INF/container.xml", zip.Deflate, []byte(`<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`))
			add("OEBPS/book.opf", zip.Deflate, []byte(`<package xmlns="http://www.idpf.org/2007/opf"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>Fixture</dc:title>`+tc.metadata+`</metadata><manifest>`+tc.manifest+`</manifest></package>`))
			add("Images/Front Cover.png", zip.Deflate, tc.image)
			add("Images/Front Cover.jpg", zip.Deflate, tc.image)
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			source := bytes.NewReader(data.Bytes())
			want := db.EPUBCoverPaths{Legacy: tc.want}
			got, _, err := publishedEPUBCoverArt(t.Context(), source, source.Size())
			if err != nil || got != want {
				t.Fatalf("archive cover = %+v, error = %v, want %+v", got, err, want)
			}
			metadata, ok, err := inspectEPUBPackage(t.Context(), source, source.Size())
			if err != nil || !ok || metadata.Title != "Fixture" {
				t.Fatalf("EPUB metadata = %+v, valid = %t, error = %v", metadata, ok, err)
			}
		})
	}
}

func TestPublishedEPUBCoverReportsNativeReadFailure(t *testing.T) {
	t.Parallel()

	temporary := errors.New("verified library object temporarily unreadable")
	if got, _, err := publishedEPUBCoverArt(t.Context(), epubReadFailure{temporary}, 100); got != (db.EPUBCoverPaths{}) || !errors.Is(err, temporary) {
		t.Fatalf("read failure result = %+v, %v", got, err)
	}
	if got, _, err := publishedEPUBCoverArt(t.Context(), epubReadFailure{io.EOF}, 100); got != (db.EPUBCoverPaths{}) || err != nil {
		t.Fatalf("incomplete format result = %+v, %v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := publishedEPUBCoverArt(ctx, epubReadFailure{temporary}, 100); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled inspection error = %v", err)
	}
}
