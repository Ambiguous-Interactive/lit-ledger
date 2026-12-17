// Command clamd-clean serves the clamd INSTREAM protocol on a private Unix
// socket and answers every scan with a clean verdict. It backs the
// end-to-end compose stack (docker/docker-compose.oidc-test.yml), where the
// server's background scan worker must clear staged EPUB uploads before
// edition review, but a full ClamAV daemon with signature databases is out
// of scope for a sign-in test stack. It mirrors the in-process fake that
// cmd/server's smoke test uses. It always answers clean, so never point a
// real deployment at it.
//
// The container runs as root so it can open the shared volume's socket
// directory to the server's unprivileged user; the program grants only the
// volume-local directory and socket.
package main

import (
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"time"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(os.Args[1:], logger); err != nil {
		logger.Error("clamd-clean exited", "error", err)
		os.Exit(1)
	}
}

func run(args []string, logger *slog.Logger) error {
	flags := flag.NewFlagSet("clamd-clean", flag.ContinueOnError)
	socket := flags.String("socket", "", "absolute path of the Unix socket to serve")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *socket == "" || !filepath.IsAbs(*socket) {
		return fmt.Errorf("-socket must be an absolute Unix socket path")
	}

	//#nosec G301 -- this compose-scoped test sidecar serves the socket to
	// the server, which runs under a different uid, so the directory must be
	// traversable beyond one owner. The volume is private to the stack.
	if err := os.MkdirAll(filepath.Dir(*socket), 0o777); err != nil {
		return fmt.Errorf("create socket directory: %w", err)
	}
	// A leftover path only makes net.Listen fail when it is a socket from an
	// unclean stop; anything else at the path must not be deleted.
	if info, err := os.Lstat(*socket); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return fmt.Errorf("%s exists and is not a Unix socket; refusing to remove it", *socket)
		}
		if err := os.Remove(*socket); err != nil {
			return fmt.Errorf("remove stale socket: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect socket path: %w", err)
	}
	listener, err := net.Listen("unix", *socket)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", *socket, err)
	}
	//#nosec G302 -- the server connects from a different uid than this
	// sidecar, so the socket must be writable there.
	if err := os.Chmod(*socket, 0o666); err != nil {
		return fmt.Errorf("chmod socket: %w", err)
	}
	logger.Info("answering clean scans", "socket", *socket)

	for {
		conn, err := listener.Accept()
		if err != nil {
			return fmt.Errorf("accept: %w", err)
		}
		go serve(conn)
	}
}

// serve drains one zINSTREAM scan and replies with a clean verdict. The
// client sends one scan per connection, so the reply ends it.
func serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	if err := conn.SetDeadline(time.Now().Add(time.Minute)); err != nil {
		return
	}
	header := make([]byte, len("zINSTREAM\x00"))
	if _, err := io.ReadFull(conn, header); err != nil || string(header) != "zINSTREAM\x00" {
		return
	}
	var length [4]byte
	chunk := make([]byte, 64*1024)
	for {
		if _, err := io.ReadFull(conn, length[:]); err != nil {
			return
		}
		size := binary.BigEndian.Uint32(length[:])
		if size == 0 {
			_, _ = io.WriteString(conn, "stream: OK\x00")
			return
		}
		if int(size) > len(chunk) {
			return
		}
		if _, err := io.ReadFull(conn, chunk[:size]); err != nil {
			return
		}
	}
}
