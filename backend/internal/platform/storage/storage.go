package storage

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"
)

var ErrInvalidKey = errors.New("invalid document key")

type DocumentStorage interface {
	Put(key string, content io.Reader) error
	Open(key string) (io.ReadCloser, error)
	Delete(key string) error
}

type Local struct {
	root *os.Root
}

func NewLocal(directory string) (*Local, error) {
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, err
	}
	return &Local{root: root}, nil
}

func (local *Local) Close() error {
	return local.root.Close()
}

func (local *Local) Delete(key string) error {
	if !validKey(key) {
		return ErrInvalidKey
	}
	return local.root.Remove(key)
}

func validKey(key string) bool {
	return key != "." && fs.ValidPath(key) && !strings.ContainsAny(key, "\\:")
}

// Put creates a document once. Keys are relative to the storage root.
func (local *Local) Put(key string, content io.Reader) (err error) {
	if !validKey(key) {
		return ErrInvalidKey
	}
	dir, _, nested := strings.Cut(key, "/")
	if nested {
		dir = key[:strings.LastIndexByte(key, '/')]
		if err := local.root.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	file, err := local.root.OpenFile(key, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(file, content)
	if err = errors.Join(copyErr, file.Close()); err != nil {
		err = errors.Join(err, local.root.Remove(key))
	}
	return err
}

func (local *Local) Open(key string) (io.ReadCloser, error) {
	if !validKey(key) {
		return nil, ErrInvalidKey
	}
	file, err := local.root.Open(key)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		_ = file.Close()
		if err != nil {
			return nil, err
		}
		return nil, ErrInvalidKey
	}
	return file, nil
}
