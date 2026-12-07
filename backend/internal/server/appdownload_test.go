package server_test

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// People install the Android app by scanning a QR code that points at this download.
func TestAppDownload(t *testing.T) {
	dir := t.TempDir()
	testAppDir = dir
	t.Cleanup(func() { testAppDir = "" })
	a := newAPI(t, time.Minute)

	// No file yet: the page can say so, and the download is a plain 404, never a crash or a path leak.
	if r := a.expect(a.call("GET", "/api/v1/app/android/info", "", nil), 200); r.Body["available"] != false {
		t.Fatalf("no app yet: %s", r.Raw)
	}
	if r := a.expect(a.call("GET", "/api/v1/app/android", "", nil), 404); str(r, "code") != "app_not_available" {
		t.Fatalf("a missing app should say so: %s", r.Raw)
	}

	// Put the app there (no sign-in needed to get it).
	apk := []byte("PK\x03\x04 not really an apk, but bytes are bytes")
	if err := os.WriteFile(filepath.Join(dir, "kawaa.apk"), apk, 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(apk)
	info := a.expect(a.call("GET", "/api/v1/app/android/info", "", nil), 200)
	if info.Body["available"] != true || info.Body["file_name"] != "kawaa.apk" || info.Body["size_bytes"] != float64(len(apk)) ||
		info.Body["sha256"] != hex.EncodeToString(sum[:]) || info.Body["updated_at"] == nil {
		t.Fatalf("the info should describe the file: %s", info.Raw)
	}

	get := func(method string, headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/v1/app/android", nil)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		a.h.ServeHTTP(rec, req)
		return rec
	}
	full := get("GET", nil)
	if full.Code != http.StatusOK || full.Body.String() != string(apk) || full.Header().Get("Content-Type") != "application/vnd.android.package-archive" ||
		full.Header().Get("Content-Disposition") != `attachment; filename="kawaa.apk"` || full.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("the download: %d %v", full.Code, full.Header())
	}
	// A download on a weak connection is resumed with a range.
	part := get("GET", map[string]string{"Range": "bytes=4-9"})
	if part.Code != http.StatusPartialContent || part.Body.String() != string(apk[4:10]) {
		t.Fatalf("a range should resume: %d %q", part.Code, part.Body.String())
	}
	if head := get("HEAD", nil); head.Code != http.StatusOK || head.Body.Len() != 0 {
		t.Fatalf("HEAD: %d", head.Code)
	}

	// A new version replaces the file: the checksum follows it.
	next := []byte("a newer build")
	if err := os.WriteFile(filepath.Join(dir, "kawaa.apk"), next, 0o644); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	_ = os.Chtimes(filepath.Join(dir, "kawaa.apk"), later, later)
	sum = sha256.Sum256(next)
	if r := a.expect(a.call("GET", "/api/v1/app/android/info", "", nil), 200); r.Body["sha256"] != hex.EncodeToString(sum[:]) {
		t.Fatalf("a new build should have its own checksum: %s", r.Raw)
	}
}
