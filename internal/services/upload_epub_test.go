package services

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"testing"

	textunicode "golang.org/x/text/encoding/unicode"
)

func TestDecodeEPUBXML(t *testing.T) {
	t.Parallel()

	utf16, err := textunicode.UTF16(textunicode.LittleEndian, textunicode.UseBOM).NewEncoder().Bytes(
		[]byte(`<?xml version="1.0" encoding="UTF-16"?><package><title>Märchen 📚</title></package>`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		data []byte
		want string
	}{
		{"UTF-8 with prolog and epilog", []byte("<!-- index --><package><title>Winter</title></package>\n<!-- end --><?done ok?>"), "Winter"},
		{"UTF-16 with BOM", utf16, "Märchen 📚"},
		{"second document", []byte("<package><title>Winter</title></package><package/>"), ""},
		{"unfinished trailing comment", []byte("<package><title>Winter</title></package><!--"), ""},
		{"unexpected leading text", []byte("text<package><title>Winter</title></package>"), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var document struct {
				XMLName xml.Name `xml:"package"`
				Title   string   `xml:"title"`
			}
			ok := decodeEPUBXML(tc.data, &document)
			if ok != (tc.want != "") || ok && document.Title != tc.want {
				t.Fatalf("decodeEPUBXML = %t, title = %q, want %q", ok, document.Title, tc.want)
			}
		})
	}
}

type epubReadFailure struct{ err error }

func (r epubReadFailure) ReadAt([]byte, int64) (int, error) { return 0, r.err }

func TestInspectEPUBPackageReportsNativeReadFailure(t *testing.T) {
	t.Parallel()

	temporary := errors.New("staged object temporarily unreadable")
	if _, ok, err := inspectEPUBPackage(t.Context(), epubReadFailure{temporary}, 100); ok || !errors.Is(err, temporary) {
		t.Fatalf("read failure result = %t, %v", ok, err)
	}
	if _, ok, err := inspectEPUBPackage(t.Context(), epubReadFailure{io.EOF}, 100); ok || err != nil {
		t.Fatalf("incomplete format result = %t, %v", ok, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, ok, err := inspectEPUBPackage(ctx, epubReadFailure{temporary}, 100); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled inspection result = %t, %v", ok, err)
	}
}

func TestEPUBRootfilePath(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		raw  string
		want string
	}{
		{"./OPS/Book%20One.opf", "OPS/Book One.opf"},
		{"OPS/drafts/../book.opf", "OPS/book.opf"},
		{"https://example.test/OPS/book.opf", ""},
		{"/OPS/book.opf", ""},
		{"../book.opf", ""},
		{"OPS/book.opf/", ""},
		{"OPS/book.opf#part", ""},
	} {
		if got := epubRootfilePath(tc.raw); got != tc.want {
			t.Errorf("epubRootfilePath(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestInspectEPUBPackageRejectsIncompleteBooks(t *testing.T) {
	t.Parallel()

	const container = `<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0"><rootfiles><rootfile full-path="book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`
	const untitled = `<package xmlns="http://www.idpf.org/2007/opf"><metadata /></package>`
	for _, tc := range []struct {
		name      string
		container string
		pkg       string
	}{
		{"missing container", "", ""},
		{"missing package", container, ""},
		{"missing title", container, untitled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var data bytes.Buffer
			writer := zip.NewWriter(&data)
			add := func(name, contents string, method uint16) {
				t.Helper()
				member, err := writer.CreateHeader(&zip.FileHeader{Name: name, Method: method})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := io.WriteString(member, contents); err != nil {
					t.Fatal(err)
				}
			}
			add("mimetype", epubMimeType, zip.Store)
			if tc.container != "" {
				add("META-INF/container.xml", tc.container, zip.Deflate)
			}
			if tc.pkg != "" {
				add("book.opf", tc.pkg, zip.Deflate)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			file := bytes.NewReader(data.Bytes())
			if metadata, ok, err := inspectEPUBPackage(t.Context(), file, file.Size()); ok || err != nil {
				t.Fatalf("incomplete EPUB result = %+v, %t, %v", metadata, ok, err)
			}
		})
	}
}

func TestEPUBArchiveReaderEnforcesReadBounds(t *testing.T) {
	t.Parallel()

	reader := epubArchiveReader{ctx: t.Context(), source: bytes.NewReader([]byte("test")), remaining: 3}
	var data [4]byte
	if _, err := reader.ReadAt(data[:], 0); !errors.Is(err, errEPUBReadBounds) {
		t.Fatalf("read beyond budget = %v, want read bounds error", err)
	}
	if _, err := reader.ReadAt(data[:1], -1); !errors.Is(err, errEPUBReadBounds) {
		t.Fatalf("negative read offset = %v, want read bounds error", err)
	}
}
