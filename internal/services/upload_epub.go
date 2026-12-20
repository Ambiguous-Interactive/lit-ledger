package services

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"path"
	"strings"
	"unicode"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/storage"
	textunicode "golang.org/x/text/encoding/unicode"
)

const (
	epubMimeType         = "application/epub+zip"
	maxEPUBDirectoryRead = 2 * 1024 * 1024
	maxEPUBMetadataXML   = 256 * 1024
	maxEPUBDisplayBytes  = 1024
)

var errEPUBReadBounds = errors.New("EPUB read outside allowed bounds")

// ValidatePending checks one page at a time. The uploaded row is the durable
// queue entry, so restart or transient errors leave it eligible for another pass.
func (s *UploadService) ValidatePending(ctx context.Context) error {
	if s.store == nil {
		return nil
	}
	return processUploadQueue(ctx, s.sessions.ValidationKeys, func(ctx context.Context, key string) error {
		scanReady, err := s.validateUpload(ctx, key)
		if scanReady {
			s.wakeScan()
		}
		return err
	})
}

func (s *UploadService) validateUpload(ctx context.Context, key string) (bool, error) {
	release, err := s.lockStage(ctx, key)
	if errors.Is(err, ErrUploadInProgress) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer func() { _ = release() }()

	session, err := s.sessions.GetPendingValidation(ctx, key)
	if errors.Is(err, db.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	metadata, validationError, err := s.inspectUpload(ctx, session)
	if err != nil {
		return false, err
	}
	err = s.sessions.FinishValidation(ctx, key, metadata, validationError)
	if err == nil && validationError == "" && metadata.Title != "" && s.clamdSocket == "" {
		// No scanner is configured: record the explicit unscanned verdict so
		// review is reachable on scannerless servers. With clamd configured
		// the scan worker owns the verdict and the pending status keeps
		// waiting for it, so this marker never competes with a real scan.
		if markErr := s.sessions.MarkUnscanned(ctx, key); markErr != nil {
			return false, markErr
		}
	}
	return err == nil && metadata.Title != "", err
}

func (s *UploadService) inspectUpload(ctx context.Context, session *models.UploadSession) (models.UploadEPUBMetadata, models.UploadValidationError, error) {
	file, size, err := s.store.OpenObject(ctx, session.StorageKey)
	if errors.Is(err, storage.ErrNotFound) {
		return models.UploadEPUBMetadata{}, models.UploadContentMismatch, nil
	}
	if err != nil {
		return models.UploadEPUBMetadata{}, "", err
	}
	defer file.Close()
	if size != session.SizeBytes || size > db.MaxStagedUploadBytes {
		return models.UploadEPUBMetadata{}, models.UploadContentMismatch, nil
	}
	body := &verifiedUploadBody{
		source: io.LimitedReader{R: uploadChecksumReader{ctx: ctx, reader: file}, N: size + 1},
		digest: sha256.New(), expected: session.SHA256,
	}
	if _, err := io.Copy(io.Discard, body); err != nil {
		var invalid *ValidationError
		if errors.As(err, &invalid) {
			return models.UploadEPUBMetadata{}, models.UploadContentMismatch, nil
		}
		return models.UploadEPUBMetadata{}, "", fmt.Errorf("checking staged upload digest: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return models.UploadEPUBMetadata{}, "", err
	}
	metadata, ok, err := inspectEPUBPackage(ctx, file, size)
	if err != nil {
		return models.UploadEPUBMetadata{}, "", fmt.Errorf("reading staged EPUB: %w", err)
	}
	if !ok {
		return models.UploadEPUBMetadata{}, models.UploadInvalidEPUB, nil
	}
	return metadata, "", nil
}

type uploadChecksumReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r uploadChecksumReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

// inspectEPUBPackage reads only the ZIP directory, media type, container XML,
// and default package XML. It never extracts or follows publication content.
func inspectEPUBPackage(ctx context.Context, source io.ReaderAt, size int64) (models.UploadEPUBMetadata, bool, error) {
	reader := &epubArchiveReader{ctx: ctx, source: source, remaining: maxEPUBDirectoryRead}
	pkg, _, _ := readEPUBPackage(reader, size)
	metadata := models.UploadEPUBMetadata{
		Title:   firstEPUBDisplayValue(pkg.Metadata.Titles),
		Creator: firstEPUBDisplayValue(pkg.Metadata.Creators),
	}
	return metadata, metadata.Title != "", errors.Join(reader.readErr, ctx.Err())
}

type epubPackageDocument struct {
	XMLName  xml.Name `xml:"http://www.idpf.org/2007/opf package"`
	Metadata struct {
		Titles   []string `xml:"http://purl.org/dc/elements/1.1/ title"`
		Creators []string `xml:"http://purl.org/dc/elements/1.1/ creator"`
		Meta     []struct {
			Name    string `xml:"name,attr"`
			Content string `xml:"content,attr"`
		} `xml:"http://www.idpf.org/2007/opf meta"`
	} `xml:"http://www.idpf.org/2007/opf metadata"`
	Manifest struct {
		Items []epubManifestItem `xml:"http://www.idpf.org/2007/opf item"`
	} `xml:"http://www.idpf.org/2007/opf manifest"`
}

type epubManifestItem struct {
	ID         string `xml:"id,attr"`
	Href       string `xml:"href,attr"`
	MediaType  string `xml:"media-type,attr"`
	Properties string `xml:"properties,attr"`
}

func readEPUBPackage(reader *epubArchiveReader, size int64) (epubPackageDocument, string, map[string]*zip.File) {
	const mimeOffset = 38
	var prefix [mimeOffset + len(epubMimeType)]byte
	if _, err := reader.ReadAt(prefix[:], 0); err != nil ||
		string(prefix[:4]) != "PK\x03\x04" ||
		binary.LittleEndian.Uint16(prefix[6:8])&1 != 0 ||
		binary.LittleEndian.Uint16(prefix[8:10]) != zip.Store ||
		binary.LittleEndian.Uint16(prefix[26:28]) != uint16(len("mimetype")) ||
		binary.LittleEndian.Uint16(prefix[28:30]) != 0 ||
		string(prefix[30:]) != "mimetype"+epubMimeType {
		return epubPackageDocument{}, "", nil
	}
	members := readEPUBDirectory(reader, size)
	mimetype := members["mimetype"]
	if mimetype == nil || mimetype.Method != zip.Store || mimetype.UncompressedSize64 != uint64(len(epubMimeType)) {
		return epubPackageDocument{}, "", nil
	}
	if offset, err := mimetype.DataOffset(); err != nil || offset != mimeOffset {
		return epubPackageDocument{}, "", nil
	}
	if body, ok := readEPUBMember(mimetype, len(epubMimeType)); !ok || string(body) != epubMimeType {
		return epubPackageDocument{}, "", nil
	}
	var container struct {
		XMLName xml.Name `xml:"urn:oasis:names:tc:opendocument:xmlns:container container"`
		Files   []struct {
			Attrs []xml.Attr `xml:",any,attr"`
		} `xml:"urn:oasis:names:tc:opendocument:xmlns:container rootfiles>rootfile"`
	}
	if !readEPUBXML(members["META-INF/container.xml"], &container) || len(container.Files) == 0 {
		return epubPackageDocument{}, "", nil
	}
	var packageRef, packageType string
	for _, attr := range container.Files[0].Attrs {
		if attr.Name.Space != "" {
			continue
		}
		switch attr.Name.Local {
		case "full-path":
			packageRef = attr.Value
		case "media-type":
			packageType = attr.Value
		}
	}
	memberPath := epubRootfilePath(packageRef)
	if packageType != "application/oebps-package+xml" || memberPath == "" {
		return epubPackageDocument{}, "", nil
	}
	var pkg epubPackageDocument
	if !readEPUBXML(members[memberPath], &pkg) {
		return epubPackageDocument{}, "", nil
	}
	return pkg, memberPath, members
}

func readEPUBDirectory(reader *epubArchiveReader, size int64) map[string]*zip.File {
	archive, err := zip.NewReader(reader, size)
	if err != nil {
		return nil
	}
	// The member readers share this ReaderAt. Their decompressed reads have
	// independent bounds, and the archive is already limited to 50 MiB.
	reader.remaining = size + maxEPUBDirectoryRead
	members := make(map[string]*zip.File, len(archive.File))
	for _, entry := range archive.File {
		if _, duplicate := members[entry.Name]; duplicate {
			return nil
		}
		members[entry.Name] = entry
	}
	return members
}

func epubRootfilePath(raw string) string {
	return epubMemberPath(".", raw)
}

func epubMemberPath(base, raw string) string {
	reference, err := url.Parse(raw)
	if err != nil || reference.IsAbs() || reference.Host != "" || reference.User != nil ||
		reference.ForceQuery || reference.RawQuery != "" || strings.Contains(raw, "#") {
		return ""
	}
	member := reference.Path
	if strings.Contains(member, `\`) || strings.ContainsFunc(member, unicode.IsControl) ||
		strings.HasPrefix(member, "/") ||
		strings.HasSuffix(member, "/") || path.Base(member) == "." || path.Base(member) == ".." {
		return ""
	}
	// ValidPath rejects any parent segment that escaped the archive root.
	member = path.Join(base, member)
	if member == "." || !fs.ValidPath(member) {
		return ""
	}
	return member
}

type epubArchiveReader struct {
	ctx       context.Context
	source    io.ReaderAt
	remaining int64
	readErr   error
}

func (r *epubArchiveReader) ReadAt(p []byte, off int64) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	if off < 0 || int64(len(p)) > r.remaining {
		return 0, errEPUBReadBounds
	}
	r.remaining -= int64(len(p))
	n, err := r.source.ReadAt(p, off)
	if err != nil && !errors.Is(err, io.EOF) && r.readErr == nil {
		r.readErr = err
	}
	return n, err
}

func readEPUBXML(member *zip.File, target any) bool {
	data, ok := readEPUBMember(member, maxEPUBMetadataXML)
	return ok && decodeEPUBXML(data, target)
}

func decodeEPUBXML(data []byte, target any) bool {
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	decoder := xml.NewDecoder(bytes.NewReader(data))
	if bytes.HasPrefix(data, []byte{0xfe, 0xff}) || bytes.HasPrefix(data, []byte{0xff, 0xfe}) {
		source := textunicode.UTF16(textunicode.BigEndian, textunicode.ExpectBOM).NewDecoder().Reader(bytes.NewReader(data))
		decoder = xml.NewDecoder(source)
		decoder.CharsetReader = func(name string, remaining io.Reader) (io.Reader, error) {
			if strings.EqualFold(name, "utf-16") {
				return remaining, nil // The BOM has already selected the byte order.
			}
			return nil, fmt.Errorf("unsupported EPUB XML encoding %q", name)
		}
	}
	rootRead, doctypeRead := false, false
	for {
		startOffset := decoder.InputOffset()
		token, err := decoder.Token()
		if err != nil {
			return err == io.EOF && rootRead
		}
		switch value := token.(type) {
		case xml.StartElement:
			if rootRead || decoder.DecodeElement(target, &value) != nil {
				return false
			}
			rootRead = true
		case xml.CharData:
			if len(bytes.Trim(value, " \t\r\n")) != 0 {
				return false
			}
		case xml.ProcInst:
			if strings.EqualFold(value.Target, "xml") && (value.Target != "xml" || startOffset != 0) {
				return false
			}
		case xml.Directive:
			const keyword = "DOCTYPE"
			if rootRead || doctypeRead || len(value) <= len(keyword) ||
				!bytes.HasPrefix(value, []byte(keyword)) || !strings.ContainsRune(" \t\r\n", rune(value[len(keyword)])) {
				return false
			}
			doctypeRead = true
		case xml.Comment:
		default:
			return false
		}
	}
}

func readEPUBMember(member *zip.File, limit int) ([]byte, bool) {
	if limit < 0 || member == nil || member.Flags&1 != 0 || member.FileInfo().IsDir() || member.UncompressedSize64 > uint64(limit) {
		return nil, false
	}
	reader, err := member.Open()
	if err != nil {
		return nil, false
	}
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(reader, int64(limit)+1))
	return data, err == nil && len(data) <= limit
}

func firstEPUBDisplayValue(values []string) string {
	for _, value := range values {
		value = strings.Join(strings.Fields(value), " ")
		if value != "" && len(value) <= maxEPUBDisplayBytes && !strings.ContainsFunc(value, unicode.IsControl) {
			return value
		}
	}
	return ""
}
