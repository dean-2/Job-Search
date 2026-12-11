package storage

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"
	"testing"
	"time"
)

func TestS3DocumentStorage(t *testing.T) {
	endpoint := os.Getenv("JOBPILOT_TEST_S3_ENDPOINT")
	if endpoint == "" {
		t.Skip("set JOBPILOT_TEST_S3_ENDPOINT for the S3-compatible integration suite")
	}
	var suffix [16]byte
	_, _ = rand.Read(suffix[:])
	key := "integration/" + hex.EncodeToString(suffix[:]) + "/test.pdf"
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	store, err := NewS3(ctx, S3Config{
		Endpoint: endpoint, Bucket: os.Getenv("JOBPILOT_TEST_S3_BUCKET"), Region: "us-east-1",
		AccessKey: os.Getenv("JOBPILOT_TEST_S3_ACCESS_KEY"), SecretKey: os.Getenv("JOBPILOT_TEST_S3_SECRET_KEY"), AllowHTTP: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(key, strings.NewReader("%PDF-verification")); err != nil {
		t.Fatal(err)
	}
	defer store.Delete(key)
	if err := store.Put(key, strings.NewReader("overwrite")); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("overwrites should fail: %v", err)
	}
	file, err := store.Open(key)
	if err != nil {
		t.Fatal(err)
	}
	content, err := io.ReadAll(file)
	if err = errors.Join(err, file.Close()); err != nil || string(content) != "%PDF-verification" {
		t.Fatalf("unexpected document: %s: %v", content, err)
	}
	if err := store.Put("../unsafe", strings.NewReader("unsafe")); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("unsafe document key: %v", err)
	}
	if err := store.Delete(key); err != nil {
		t.Fatal(err)
	}
	if file, err := store.Open(key); !errors.Is(err, fs.ErrNotExist) {
		if file != nil {
			_ = file.Close()
		}
		t.Fatalf("expected missing doc after deletion: %v", err)
	}
}
