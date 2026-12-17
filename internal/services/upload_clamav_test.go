package services

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestReadClamdVerdict(t *testing.T) {
	tests := []struct {
		name  string
		reply string
		want  models.UploadScanStatus
	}{
		{name: "clean", reply: "stream: OK\x00", want: models.UploadScanClean},
		{name: "detected", reply: "stream: TestSignature FOUND\x00", want: models.UploadScanInfected},
		{name: "missing terminal NUL", reply: "stream: OK"},
		{name: "oversized reply", reply: strings.Repeat(" ", clamdReplyLimit+1) + "\x00"},
		{name: "multiple replies", reply: "stream: OK\x00stream: OK\x00"},
		{name: "unexpected response", reply: "stream: scanner busy ERROR\x00"},
		{name: "empty detection", reply: "stream:  FOUND\x00"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := readClamdVerdict(strings.NewReader(tc.reply))
			if got != tc.want || (tc.want == "" && !errors.Is(err, errClamdReply)) || (tc.want != "" && err != nil) {
				t.Fatalf("verdict=%q, error=%v, want verdict=%q", got, err, tc.want)
			}
		})
	}
	if got, err := readClamdVerdict(iotest.ErrReader(io.ErrUnexpectedEOF)); got != "" || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("connection error yielded verdict=%q, error=%v", got, err)
	}
}

func TestWriteClamdStreamFramesOnlyVerifiedBody(t *testing.T) {
	const body = "test EPUB bytes"
	const frame = "zINSTREAM\x00\x00\x00\x00\x0f" + body
	var written bytes.Buffer
	if err := writeClamdStream(&written, strings.NewReader(body)); err != nil {
		t.Fatal(err)
	}
	if got, want := written.String(), frame+"\x00\x00\x00\x00"; got != want {
		t.Fatalf("scanner stream=%q, want %q", got, want)
	}

	written.Reset()
	readErr := errors.New("content verification failed")
	bodyWithError := io.MultiReader(strings.NewReader(body), iotest.ErrReader(readErr))
	if err := writeClamdStream(&written, bodyWithError); !errors.Is(err, readErr) {
		t.Fatalf("scanner stream error=%v, want %v", err, readErr)
	}
	if got := written.String(); got != frame {
		t.Fatalf("unverified stream must omit the terminal frame, got %q", got)
	}
}
