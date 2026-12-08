package attachments

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Local keeps files in a folder on the server's disk, such as a mounted
// volume or network share. Every replica must see the same folder.
type Local struct {
	dir string
}

// NewLocal returns a store in dir, which must be an absolute path. The
// folder is created if it is missing.
func NewLocal(dir string) (*Local, error) {
	if dir == "" || !filepath.IsAbs(dir) {
		return nil, fmt.Errorf("local storage: the folder must be an absolute path")
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("local storage: %w", err)
	}
	return &Local{dir: filepath.Clean(dir)}, nil
}

// path maps a key to a file inside the folder, refusing keys that would
// leave it.
func (l *Local) path(key string) (string, error) {
	if key == "" || strings.Contains(key, "\\") || strings.HasPrefix(key, "/") {
		return "", fmt.Errorf("local storage: invalid key %q", key)
	}
	for _, part := range strings.Split(key, "/") {
		if part == "" || part == "." || part == ".." {
			return "", fmt.Errorf("local storage: invalid key %q", key)
		}
	}
	return filepath.Join(l.dir, filepath.FromSlash(key)), nil
}

// Put writes data under key. The file is written next to its final name
// and renamed, so readers never see half a file.
func (l *Local) Put(_ context.Context, key, _ string, data []byte) error {
	p, err := l.path(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return fmt.Errorf("local storage: %w", err)
	}
	f, err := os.CreateTemp(filepath.Dir(p), ".upload-*")
	if err != nil {
		return fmt.Errorf("local storage: %w", err)
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, p)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("local storage: %w", err)
	}
	return nil
}

// Get opens the file under key. The caller closes it.
func (l *Local) Get(_ context.Context, key string) (io.ReadCloser, error) {
	p, err := l.path(key)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, fmt.Errorf("local storage: %w", err)
	}
	return f, nil
}

// Delete removes the file under key. A missing file is not an error.
func (l *Local) Delete(_ context.Context, key string) error {
	p, err := l.path(key)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("local storage: %w", err)
	}
	return nil
}
