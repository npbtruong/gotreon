// Package storage keeps uploaded files. Local disk is the default driver; an
// object store only has to implement the same interface.
package storage

import (
	"io"
	"os"
	"path/filepath"
)

type Storage interface {
	Save(name string, r io.Reader) (int64, error)
	Open(name string) (io.ReadSeekCloser, error)
	Delete(name string) error
	// LocalPath is needed by tools such as ffmpeg; empty when not on disk.
	LocalPath(name string) string
}

// Local stores files below a root directory. os.Root blocks path traversal.
type Local struct {
	dir  string
	root *os.Root
}

func NewLocal(dir string) (*Local, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return &Local{dir: dir, root: root}, nil
}

func (s *Local) Save(name string, r io.Reader) (int64, error) {
	if err := s.root.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return 0, err
	}
	f, err := s.root.Create(name)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(f, r)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = s.root.Remove(name)
	}
	return n, err
}

func (s *Local) Open(name string) (io.ReadSeekCloser, error) { return s.root.Open(name) }
func (s *Local) Delete(name string) error                    { return s.root.Remove(name) }
func (s *Local) LocalPath(name string) string                { return filepath.Join(s.dir, filepath.FromSlash(name)) }

// Close releases the root directory handle.
func (s *Local) Close() error { return s.root.Close() }
