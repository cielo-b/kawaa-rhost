// Package objectstore keeps files, such as the payment slips attached to a record, in an S3-compatible
// store (MinIO in development and production).
//
// It speaks the small part of the S3 API it needs (put, get, delete an object and make the bucket)
// with AWS Signature Version 4, written against the standard library: a file store is not worth
// another dependency to audit. A Memory store stands in for it in tests.
package objectstore

import (
	"context"
	"errors"
	"io"
	"sync"
)

// ErrNotFound is returned when there is no object under a key.
var ErrNotFound = errors.New("objectstore: no such object")

// Store holds whole files under keys. Files are small (a few megabytes at most), so they are passed as
// bytes rather than streams.
type Store interface {
	Put(ctx context.Context, key, contentType string, body []byte) error
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	Delete(ctx context.Context, key string) error
}

// Memory is a Store held in memory, for tests.
type Memory struct {
	mu    sync.Mutex
	files map[string][]byte
}

func NewMemory() *Memory { return &Memory{files: map[string][]byte{}} }

func (m *Memory) Put(_ context.Context, key, _ string, body []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.files[key] = append([]byte(nil), body...)
	return nil
}

func (m *Memory) Get(_ context.Context, key string) (io.ReadCloser, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.files[key]
	if !ok {
		return nil, ErrNotFound
	}
	return io.NopCloser(bytesReader(b)), nil
}

func (m *Memory) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.files, key)
	return nil
}

// Len is how many files are held.
func (m *Memory) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.files)
}
