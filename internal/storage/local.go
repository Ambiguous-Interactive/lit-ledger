package storage

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// localDirMode is owner-only: a self-hosted install's media tree is private
// user content, and a group/other-readable directory would expose it to every
// account on the host.
//
// Unix only. Go does not translate mode bits into Windows ACLs, so on Windows
// the media tree inherits its parent's ACL and this value has no effect —
// the same limitation internal/config's data directory already lives with.
const localDirMode os.FileMode = 0o700

// localFileMode mirrors localDirMode for the objects themselves.
const localFileMode os.FileMode = 0o600

// LocalProvider stores objects as files under a single root directory. It is
// the development and single-node self-hosted backend.
//
// Writes are atomic: bytes land in a temporary file inside the destination's
// own directory and are renamed into place, so a reader never observes a
// partially written object and a crashed write leaves no half-object behind.
//
// All filesystem access goes through an [os.Root], which resolves every path
// component relative to an open directory handle and refuses any component —
// including a symlink — that resolves outside the root. Lexical validation
// alone cannot provide that: a symlink planted inside the tree points outside
// it without the key ever containing "..".
//
// LocalProvider does not persist [PutOptions.ContentType]; a plain filesystem
// has nowhere to put it. Put echoes the declared type back, but Stat reports an
// empty ContentType. Callers that need a durable content type keep it in the
// asset row alongside the storage key, which is where the authoritative,
// post-scan sniffed type belongs anyway.
type LocalProvider struct {
	root *os.Root
	path string
}

// Compile-time proof that LocalProvider satisfies the base contract. It
// deliberately implements neither MultipartProvider nor PresignProvider.
var _ Provider = (*LocalProvider)(nil)

// NewLocalProvider returns a provider rooted at dir, creating the root if it
// does not exist. The caller closes the provider when done.
func NewLocalProvider(dir string) (*LocalProvider, error) {
	if dir == "" {
		return nil, errors.New("storage: local root must not be empty")
	}
	if err := os.MkdirAll(dir, localDirMode); err != nil {
		return nil, fmt.Errorf("storage: creating local root: %w", err)
	}
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("storage: resolving local root: %w", err)
	}
	root, err := os.OpenRoot(absolute)
	if err != nil {
		return nil, fmt.Errorf("storage: opening local root: %w", err)
	}
	return &LocalProvider{root: root, path: absolute}, nil
}

// Root reports the absolute directory the provider stores objects under.
func (p *LocalProvider) Root() string { return p.path }

// Close releases the provider's directory handle.
func (p *LocalProvider) Close() error {
	if err := p.root.Close(); err != nil {
		return fmt.Errorf("storage: closing local root: %w", err)
	}
	return nil
}

// resolve maps a validated storage key onto a root-relative filesystem name.
// Containment is enforced by the os.Root the name is used against, not here.
func resolve(key string) (string, error) {
	if err := ValidateKey(key); err != nil {
		return "", invalidKey(err)
	}
	return filepath.FromSlash(key), nil
}

// Put writes r to key, replacing any existing object atomically. It checks
// for cancellation between reads and before publishing the object. The
// caller's reader is responsible for unblocking an in-flight Read.
func (p *LocalProvider) Put(ctx context.Context, key string, r io.Reader, opts PutOptions) (info ObjectInfo, err error) {
	if r == nil {
		return ObjectInfo{}, errors.New("storage: put requires a reader")
	}
	name, err := resolve(key)
	if err != nil {
		return ObjectInfo{}, err
	}
	if err := ctx.Err(); err != nil {
		return ObjectInfo{}, err
	}
	dir := filepath.Dir(name)
	if dir != "." {
		if err := p.root.MkdirAll(dir, localDirMode); err != nil {
			return ObjectInfo{}, fmt.Errorf("storage: creating object directory: %w", err)
		}
	}

	tempName, temp, err := p.createTemp(dir)
	if err != nil {
		return ObjectInfo{}, err
	}
	// Every failure path must remove the temporary file, including the paths
	// where Close itself failed. Cleanup diagnostics are joined onto the
	// original cause rather than discarded, so a full disk that also blocks
	// cleanup is visible instead of silently leaking a scratch file.
	committed := false
	defer func() {
		if committed {
			return
		}
		err = errors.Join(err, closeAndRemoveTemp(p.root, tempName, temp))
	}()

	written, copyErr := io.Copy(temp, uploadReader{ctx: ctx, reader: r})
	if copyErr != nil {
		return ObjectInfo{}, fmt.Errorf("storage: writing object: %w", copyErr)
	}
	if err := ctx.Err(); err != nil {
		return ObjectInfo{}, err
	}
	// Flush to disk before the rename so a crash cannot leave a committed name
	// pointing at unwritten data.
	if err := temp.Sync(); err != nil {
		return ObjectInfo{}, fmt.Errorf("storage: syncing object: %w", err)
	}
	if err := temp.Close(); err != nil {
		return ObjectInfo{}, fmt.Errorf("storage: closing object: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return ObjectInfo{}, err
	}
	if err := p.root.Rename(tempName, name); err != nil {
		return ObjectInfo{}, fmt.Errorf("storage: committing object: %w", err)
	}
	committed = true

	stat, err := p.root.Stat(name)
	if err != nil {
		return ObjectInfo{}, fmt.Errorf("storage: stating committed object: %w", err)
	}
	return ObjectInfo{
		Key:         key,
		Size:        written,
		ContentType: opts.ContentType,
		ModifiedAt:  stat.ModTime(),
	}, nil
}

type uploadReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r uploadReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

// createTemp opens an exclusively created scratch file in dir. os.Root has no
// CreateTemp, so the random suffix plus O_EXCL provides the same guarantee:
// two concurrent writers never share a scratch file.
func (p *LocalProvider) createTemp(dir string) (string, *os.File, error) {
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return "", nil, fmt.Errorf("storage: generating temporary object name: %w", err)
	}
	name := ".upload-" + hex.EncodeToString(suffix[:])
	if dir != "." {
		name = filepath.Join(dir, name)
	}
	file, err := p.root.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL, localFileMode)
	if err != nil {
		return "", nil, fmt.Errorf("storage: creating temporary object: %w", err)
	}
	return name, file, nil
}

// closeAndRemoveTemp tears down a scratch file, reporting both failures. A
// double Close after a successful one is expected on some paths, so an
// already-closed file is not treated as a failure.
func closeAndRemoveTemp(root *os.Root, name string, file *os.File) error {
	var closeErr error
	if err := file.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
		closeErr = fmt.Errorf("storage: closing temporary object: %w", err)
	}
	var removeErr error
	if err := root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
		removeErr = fmt.Errorf("storage: removing temporary object: %w", err)
	}
	return errors.Join(closeErr, removeErr)
}

// Get opens the whole object.
func (p *LocalProvider) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	file, _, err := p.OpenObject(ctx, key)
	if err != nil {
		return nil, err
	}
	return file, nil
}

// ReadRange opens length bytes of the object starting at offset. A negative
// length reads to the end.
func (p *LocalProvider) ReadRange(ctx context.Context, key string, offset, length int64) (io.ReadCloser, error) {
	if offset < 0 {
		return nil, fmt.Errorf("%w: offset must not be negative", ErrInvalidRange)
	}
	file, size, err := p.OpenObject(ctx, key)
	if err != nil {
		return nil, err
	}
	if offset > size {
		return nil, errors.Join(
			fmt.Errorf("%w: offset %d is past the object end %d", ErrInvalidRange, offset, size),
			file.Close(),
		)
	}
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return nil, errors.Join(fmt.Errorf("storage: seeking object: %w", err), file.Close())
	}
	if length < 0 {
		return file, nil
	}
	return sectionReadCloser{Reader: io.LimitReader(file, length), closer: file}, nil
}

// OpenObject opens key for reading and reports its size, rejecting anything that is not a
// regular file. A storage key addresses an object, never a container or a
// device: without this, Get on a key that happens to be a path prefix would
// hand the caller a reader whose behaviour is platform-dependent instead of a
// clean "no such object".
func (p *LocalProvider) OpenObject(ctx context.Context, key string) (*os.File, int64, error) {
	name, err := resolve(key)
	if err != nil {
		return nil, 0, err
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	file, err := OpenRootFileReadOnly(p.root, name)
	if err != nil {
		return nil, 0, translateLocalError(key, err)
	}
	stat, err := file.Stat()
	if err != nil {
		return nil, 0, errors.Join(fmt.Errorf("storage: stating object: %w", err), file.Close())
	}
	if !stat.Mode().IsRegular() {
		return nil, 0, errors.Join(fmt.Errorf("%w: %s", ErrNotFound, key), file.Close())
	}
	return file, stat.Size(), nil
}

// Stat reports the object without opening its body.
func (p *LocalProvider) Stat(ctx context.Context, key string) (ObjectInfo, error) {
	name, err := resolve(key)
	if err != nil {
		return ObjectInfo{}, err
	}
	if err := ctx.Err(); err != nil {
		return ObjectInfo{}, err
	}
	stat, err := p.root.Stat(name)
	if err != nil {
		return ObjectInfo{}, translateLocalError(key, err)
	}
	if !stat.Mode().IsRegular() {
		return ObjectInfo{}, fmt.Errorf("%w: %s", ErrNotFound, key)
	}
	return ObjectInfo{Key: key, Size: stat.Size(), ModifiedAt: stat.ModTime()}, nil
}

// Delete removes the object. Deleting a key that holds no object — because it
// is absent, or because it names a directory rather than a stored object —
// succeeds, so cleanup paths are idempotent and a stray key can never remove a
// directory of other objects.
func (p *LocalProvider) Delete(ctx context.Context, key string) error {
	name, err := resolve(key)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	stat, err := p.root.Lstat(name)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("storage: stating object for delete: %w", err)
	}
	if stat.IsDir() {
		return nil
	}
	if err := p.root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("storage: deleting object: %w", err)
	}
	return nil
}

// translateLocalError maps filesystem "does not exist" to the provider-neutral
// ErrNotFound so callers never branch on os.ErrNotExist and accidentally
// couple themselves to the local backend.
func translateLocalError(key string, err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: %s", ErrNotFound, key)
	}
	return fmt.Errorf("storage: opening object: %w", err)
}

// sectionReadCloser bounds a reader while still closing the underlying file,
// which io.LimitReader alone does not do.
type sectionReadCloser struct {
	io.Reader
	closer io.Closer
}

func (s sectionReadCloser) Close() error { return s.closer.Close() }
