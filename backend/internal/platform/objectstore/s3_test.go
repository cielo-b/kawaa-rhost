package objectstore

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The signatures below were produced by the official AWS SDK for Go v2 for the same request, so a change
// to the signing code that MinIO or S3 would reject fails here instead of in production.
func TestSignatureMatchesAWS(t *testing.T) {
	s, err := NewS3(S3Config{Endpoint: "http://localhost:9100", Bucket: "slips", AccessKey: "AKID", SecretKey: "secret/key+x"})
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return time.Date(2026, 11, 30, 10, 11, 12, 0, time.UTC) }
	body := []byte("hello slip")
	cases := map[string]string{
		"org/expense/abc-123/file": "f0cce545e3756c8b54f73f6020faa6cb5f4d5c5603e3c4d3e3895971de5951a6",
		"":                         "77ada49bae7b89d9689b6795db6aa7347dff48bde36d193815a5b826fceecd44",
	}
	for key, want := range cases {
		path := "/slips"
		if key != "" {
			path += "/" + key
		}
		req, _ := http.NewRequest(http.MethodPut, "http://localhost:9100"+escapePath(path), bytes.NewReader(body))
		s.sign(req, "localhost:9100", escapePath(path), body)
		got := req.Header.Get("Authorization")
		wantHeader := "AWS4-HMAC-SHA256 Credential=AKID/20261130/us-east-1/s3/aws4_request, " +
			"SignedHeaders=host;x-amz-content-sha256;x-amz-date, Signature=" + want
		if got != wantHeader {
			t.Errorf("key %q:\n got %s\nwant %s", key, got, wantHeader)
		}
	}
}

// A stand-in server that keeps objects in memory and insists the request is signed.
func fakeS3(t *testing.T) *httptest.Server {
	objects := map[string][]byte{}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") || r.Header.Get("x-amz-content-sha256") == "" {
			http.Error(w, "unsigned", http.StatusForbidden)
			return
		}
		switch r.Method {
		case http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			if r.URL.Path == "/slips" {
				w.WriteHeader(http.StatusOK)
				return
			}
			if r.Header.Get("x-amz-content-sha256") != sum(b) {
				http.Error(w, "bad hash", http.StatusBadRequest)
				return
			}
			objects[r.URL.Path] = b
		case http.MethodGet:
			b, ok := objects[r.URL.Path]
			if !ok {
				http.Error(w, "<Error><Code>NoSuchKey</Code></Error>", http.StatusNotFound)
				return
			}
			_, _ = w.Write(b)
		case http.MethodDelete:
			delete(objects, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
}

func TestS3RoundTrip(t *testing.T) {
	srv := fakeS3(t)
	defer srv.Close()
	s, err := NewS3(S3Config{Endpoint: srv.URL, Bucket: "slips", AccessKey: "a", SecretKey: "b"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := s.EnsureBucket(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ctx, "o/a b/1", "application/pdf", []byte("pdf bytes")); err != nil {
		t.Fatal(err)
	}
	r, err := s.Get(ctx, "o/a b/1")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(r)
	r.Close()
	if string(got) != "pdf bytes" {
		t.Fatalf("got %q", got)
	}
	if err := s.Delete(ctx, "o/a b/1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, "o/a b/1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}
}

func TestNewS3Validates(t *testing.T) {
	for _, c := range []S3Config{{}, {Endpoint: "localhost:9000", Bucket: "b", AccessKey: "a", SecretKey: "s"}} {
		if _, err := NewS3(c); err == nil {
			t.Errorf("%+v should be refused", c)
		}
	}
}
