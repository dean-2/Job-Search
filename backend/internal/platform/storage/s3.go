package storage

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"net/url"
	"path"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

const maxDocumentSize = 16 << 20

var ErrDocumentTooLarge = errors.New("document exceeds storage size limit")

type S3Config struct {
	Endpoint, Bucket, Region, AccessKey, SecretKey, SessionToken string
	AllowHTTP                                                    bool
}

type S3 struct {
	client *minio.Client
	bucket string
}

func NewS3(ctx context.Context, config S3Config) (*S3, error) {
	endpoint, err := url.Parse(config.Endpoint)
	if err != nil || endpoint.Hostname() == "" || endpoint.User != nil || endpoint.RawQuery != "" ||
		endpoint.Fragment != "" || (endpoint.Path != "" && endpoint.Path != "/") ||
		(endpoint.Scheme != "https" && (endpoint.Scheme != "http" || !config.AllowHTTP)) ||
		config.Bucket == "" || config.AccessKey == "" || config.SecretKey == "" {
		return nil, errors.New("invalid S3 document storage configuration")
	}
	client, err := minio.New(endpoint.Host, &minio.Options{
		Creds:  credentials.NewStaticV4(config.AccessKey, config.SecretKey, config.SessionToken),
		Secure: endpoint.Scheme == "https", Region: config.Region, BucketLookup: minio.BucketLookupPath,
	})
	if err != nil {
		return nil, errors.New("could not configure S3 document storage")
	}
	available, err := client.BucketExists(ctx, config.Bucket)
	if err != nil || !available {
		return nil, errors.New("S3 document bucket is inaccessible or missing")
	}
	return &S3{client: client, bucket: config.Bucket}, nil
}

func (store *S3) Put(key string, content io.Reader) error {
	if !validKey(key) {
		return ErrInvalidKey
	}
	data, err := io.ReadAll(io.LimitReader(content, maxDocumentSize+1))
	if err != nil {
		return err
	}
	if len(data) > maxDocumentSize {
		return ErrDocumentTooLarge
	}
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
	defer stop()
	options := minio.PutObjectOptions{ContentType: mimeType(key), DisableMultipart: true}
	options.SetMatchETagExcept("*")
	_, err = store.client.PutObject(ctx, store.bucket, key, bytes.NewReader(data), int64(len(data)), options)
	if minio.ToErrorResponse(err).StatusCode == 412 {
		return fs.ErrExist
	}
	return err
}

func (store *S3) Open(key string) (io.ReadCloser, error) {
	if !validKey(key) {
		return nil, ErrInvalidKey
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	object, err := store.client.GetObject(ctx, store.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		cancel()
		return nil, err
	}
	info, err := object.Stat()
	if err != nil {
		_ = object.Close()
		cancel()
		if minio.ToErrorResponse(err).StatusCode == 404 {
			return nil, fs.ErrNotExist
		}
		return nil, err
	}
	if info.Size > maxDocumentSize {
		_ = object.Close()
		cancel()
		return nil, ErrDocumentTooLarge
	}
	return &objectReader{ReadCloser: object, cancel: cancel}, nil
}

type objectReader struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (reader *objectReader) Close() error {
	defer reader.cancel()
	return reader.ReadCloser.Close()
}

func (store *S3) Delete(key string) error {
	if !validKey(key) {
		return ErrInvalidKey
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return store.client.RemoveObject(ctx, store.bucket, key, minio.RemoveObjectOptions{})
}

func mimeType(key string) string {
	switch path.Ext(key) {
	case ".pdf":
		return "application/pdf"
	case ".tex":
		return "application/x-tex"
	case ".docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	default:
		return "application/octet-stream"
	}
}
