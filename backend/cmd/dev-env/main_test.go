package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestCreateUsesChosenPasswordAndPreservesExistingEnvironment(t *testing.T) {
	const password = "test-only pass $ café"
	output := filepath.Join(t.TempDir(), ".env")
	if err := create(output, password); err != nil {
		t.Fatal(err)
	}
	initial, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(initial, []byte(password)) {
		t.Fatal("the environment contains the plaintext password")
	}
	var hash string
	for _, line := range strings.Split(string(initial), "\n") {
		if value, ok := strings.CutPrefix(line, "AUTH_PASSWORD_HASH="); ok {
			hash = strings.Trim(value, "'")
			break
		}
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err != nil {
		t.Fatalf("the configured hash does not accept the chosen password: %v", err)
	}
	if err := create(output, "another test password"); !errors.Is(err, os.ErrExist) {
		t.Fatalf("expected existing file protection, got %v", err)
	}
	current, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(initial, current) {
		t.Fatal("a second setup changed the existing environment")
	}
}

func TestCreateRejectsAnOversizePasswordBeforeWriting(t *testing.T) {
	output := filepath.Join(t.TempDir(), ".env")
	if err := create(output, strings.Repeat("a", 73)); !errors.Is(err, bcrypt.ErrPasswordTooLong) {
		t.Fatalf("expected bcrypt password length error, got %v", err)
	}
	if _, err := os.Stat(output); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected no environment file after invalid setup, got %v", err)
	}
}
