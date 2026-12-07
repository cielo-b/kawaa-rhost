package objectstore

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func bytesReader(b []byte) io.Reader { return bytes.NewReader(b) }

// S3Config says where the store is and how to sign in to it.
type S3Config struct {
	Endpoint  string // e.g. http://localhost:9000
	Bucket    string
	AccessKey string
	SecretKey string
	Region    string // MinIO accepts any; us-east-1 by default
}

// S3 is a Store on an S3-compatible server, addressed path-style (endpoint/bucket/key), which is what
// MinIO expects.
type S3 struct {
	cfg    S3Config
	client *http.Client
	now    func() time.Time
}

func NewS3(cfg S3Config) (*S3, error) {
	if cfg.Endpoint == "" || cfg.Bucket == "" || cfg.AccessKey == "" || cfg.SecretKey == "" {
		return nil, fmt.Errorf("objectstore: endpoint, bucket, access key and secret key are all required")
	}
	u, err := url.Parse(cfg.Endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("objectstore: endpoint must be a URL such as http://localhost:9000")
	}
	cfg.Endpoint = strings.TrimRight(cfg.Endpoint, "/")
	if cfg.Region == "" {
		cfg.Region = "us-east-1"
	}
	return &S3{cfg: cfg, client: &http.Client{Timeout: 30 * time.Second}, now: time.Now}, nil
}

// EnsureBucket makes the bucket if it is not there yet, so a fresh install needs no manual step.
func (s *S3) EnsureBucket(ctx context.Context) error {
	resp, err := s.do(ctx, http.MethodPut, "", "", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 == 2 {
		return nil
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	if resp.StatusCode == http.StatusConflict && bytes.Contains(body, []byte("BucketAlreadyOwnedByYou")) {
		return nil
	}
	return fmt.Errorf("objectstore: making the bucket: %s: %s", resp.Status, strings.TrimSpace(string(body)))
}

// Ping asks whether the bucket can be reached with these credentials.
func (s *S3) Ping(ctx context.Context) error {
	resp, err := s.do(ctx, http.MethodHead, "", "", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("objectstore: ping: %s", resp.Status)
	}
	return nil
}

func (s *S3) Put(ctx context.Context, key, contentType string, body []byte) error {
	resp, err := s.do(ctx, http.MethodPut, key, contentType, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return s.failure("put", resp)
	}
	return nil
}

func (s *S3) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	resp, err := s.do(ctx, http.MethodGet, key, "", nil)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusNotFound {
		resp.Body.Close()
		return nil, ErrNotFound
	}
	if resp.StatusCode/100 != 2 {
		defer resp.Body.Close()
		return nil, s.failure("get", resp)
	}
	return resp.Body, nil
}

func (s *S3) Delete(ctx context.Context, key string) error {
	resp, err := s.do(ctx, http.MethodDelete, key, "", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 && resp.StatusCode != http.StatusNotFound {
		return s.failure("delete", resp)
	}
	return nil
}

func (s *S3) failure(what string, resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	return fmt.Errorf("objectstore: %s: %s: %s", what, resp.Status, strings.TrimSpace(string(body)))
}

// do sends one signed request. key is empty for the bucket itself.
func (s *S3) do(ctx context.Context, method, key, contentType string, body []byte) (*http.Response, error) {
	path := "/" + s.cfg.Bucket
	if key != "" {
		path += "/" + key
	}
	u, _ := url.Parse(s.cfg.Endpoint)
	target := s.cfg.Endpoint + escapePath(path)
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	s.sign(req, u.Host, escapePath(path), body)
	return s.client.Do(req)
}

// escapePath percent-encodes each segment of a path, as Signature Version 4 requires for S3.
func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func mac(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(data))
	return h.Sum(nil)
}

// sign adds the AWS Signature Version 4 headers. Only host, the payload hash and the date are signed,
// which is enough for S3 and keeps the canonical request easy to check by eye.
func (s *S3) sign(req *http.Request, host, canonicalURI string, body []byte) {
	t := s.now().UTC()
	date, stamp := t.Format("20060102"), t.Format("20060102T150405Z")
	payload := sum(body)
	req.Header.Set("x-amz-date", stamp)
	req.Header.Set("x-amz-content-sha256", payload)

	const signed = "host;x-amz-content-sha256;x-amz-date"
	canonical := strings.Join([]string{
		req.Method,
		canonicalURI,
		"", // no query string is ever sent
		"host:" + host + "\nx-amz-content-sha256:" + payload + "\nx-amz-date:" + stamp + "\n",
		signed,
		payload,
	}, "\n")
	scope := date + "/" + s.cfg.Region + "/s3/aws4_request"
	toSign := "AWS4-HMAC-SHA256\n" + stamp + "\n" + scope + "\n" + sum([]byte(canonical))

	k := mac([]byte("AWS4"+s.cfg.SecretKey), date)
	k = mac(k, s.cfg.Region)
	k = mac(k, "s3")
	k = mac(k, "aws4_request")
	signature := hex.EncodeToString(mac(k, toSign))

	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+s.cfg.AccessKey+"/"+scope+
		", SignedHeaders="+signed+", Signature="+signature)
}
