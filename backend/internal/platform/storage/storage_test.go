package storage

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
)

func TestLocal(t *testing.T) {
	local, err := NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer local.Close()

	if err := local.Put("candidate/resume.txt", strings.NewReader("document")); err != nil {
		t.Fatal(err)
	}
	if err := local.Put("candidate/resume.txt", strings.NewReader("replace")); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("expected existing file protection, got %v", err)
	}
	file, err := local.Open("candidate/resume.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	body, err := io.ReadAll(file)
	if err != nil || string(body) != "document" {
		t.Fatalf("read %q: %v", body, err)
	}

	if err := local.Put("broken", iotest.ErrReader(io.ErrUnexpectedEOF)); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("expected reader error, got %v", err)
	}
	if _, err := local.Open("broken"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("expected failed write cleanup, got %v", err)
	}
	for _, key := range []string{"../outside", "/outside", `..\outside`, `C:\outside`, "folder/../../outside", "."} {
		if err := local.Put(key, strings.NewReader("document")); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("accepted invalid write key %q", key)
		}
		if _, err := local.Open(key); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("accepted invalid read key %q", key)
		}
	}
}

func TestLocalConfinesSymlinks(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "document"), []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	local, err := NewLocal(root)
	if err != nil {
		t.Fatal(err)
	}
	defer local.Close()
	if handle, err := local.Open("link/document"); err == nil {
		_ = handle.Close()
		t.Error("read followed a symlink out of the root")
	}
	if err := local.Put("link/new", strings.NewReader("document")); err == nil {
		t.Error("write followed a symlink out of the root")
	}
}
