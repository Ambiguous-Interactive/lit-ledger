package services

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strings"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	clamdScanTimeout = time.Minute
	clamdReplyLimit  = 4096
)

var errClamdReply = errors.New("clamd did not return a complete scan verdict")

// scanWithClamd uses one private connection per file. INSTREAM carries the
// bytes without giving the daemon a path or access to the storage root.
func scanWithClamd(ctx context.Context, socket string, body io.Reader) (models.UploadScanStatus, error) {
	ctx, cancel := context.WithTimeout(ctx, clamdScanTimeout)
	defer cancel()
	dialer := net.Dialer{}
	conn, err := dialer.DialContext(ctx, "unix", socket)
	if err != nil {
		return "", err
	}
	defer func() { _ = conn.Close() }()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return "", err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	if err := writeClamdStream(conn, body); err != nil {
		return "", err
	}
	return readClamdVerdict(conn)
}

func readClamdVerdict(r io.Reader) (models.UploadScanStatus, error) {
	reply, err := io.ReadAll(io.LimitReader(r, clamdReplyLimit+1))
	if err != nil {
		return "", err
	}
	if len(reply) > clamdReplyLimit {
		return "", errClamdReply
	}
	verdict, ok := strings.CutSuffix(string(reply), "\x00")
	if !ok || strings.ContainsAny(verdict, "\x00\r\n") {
		return "", errClamdReply
	}
	switch {
	case verdict == "stream: OK":
		return models.UploadScanClean, nil
	case strings.HasPrefix(verdict, "stream: "):
		detection, found := strings.CutSuffix(strings.TrimPrefix(verdict, "stream: "), " FOUND")
		if found && strings.TrimSpace(detection) != "" {
			return models.UploadScanInfected, nil
		}
	}
	return "", errClamdReply
}

func writeClamdStream(w io.Writer, body io.Reader) error {
	if _, err := io.WriteString(w, "zINSTREAM\x00"); err != nil {
		return err
	}
	var chunk [32 * 1024]byte
	var length [4]byte
	for {
		n, readErr := body.Read(chunk[:])
		if readErr != nil && readErr != io.EOF {
			return readErr
		}
		if n > 0 {
			//#nosec G115 -- body.Read uses a fixed 32 KiB buffer
			binary.BigEndian.PutUint32(length[:], uint32(n))
			if _, err := w.Write(length[:]); err != nil {
				return err
			}
			if _, err := w.Write(chunk[:n]); err != nil {
				return err
			}
		}
		if readErr == io.EOF {
			break
		}
	}
	clear(length[:])
	_, err := w.Write(length[:])
	return err
}
