package server_test

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/db"
)

// fakeAPK is a zip holding the files named, which is what an Android app is on the outside.
func fakeAPK(t *testing.T, names ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, name := range names {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte("contents of " + name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A system administrator puts a new build of the phone app on the server from the dashboard.
func TestAppUpload(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "downloads") // not there yet
	testAppDir = dir
	t.Cleanup(func() { testAppDir = "" })
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	root := a.token("root@kawaa.test", "root-password-123")

	upload := func(tok string, body []byte) (int, string) {
		req := httptest.NewRequest("POST", "/api/v1/platform/app/android", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/vnd.android.package-archive")
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		rec := httptest.NewRecorder()
		a.h.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	onServer := func() []byte {
		b, err := os.ReadFile(filepath.Join(dir, "kawaa.apk"))
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	first := fakeAPK(t, "AndroidManifest.xml", "classes.dex")

	// Only the system administrator: not a stranger, and not a cooperative's director.
	if code, body := upload("", first); code != 401 {
		t.Fatalf("nobody: %d %s", code, body)
	}
	if code, body := upload(f.adminTok, first); code != 403 {
		t.Fatalf("a director: %d %s", code, body)
	}
	// Only something that is an Android app.
	for what, bad := range map[string][]byte{"nothing": nil, "text": []byte("hello"), "another zip": fakeAPK(t, "notes.txt")} {
		if code, body := upload(root, bad); code != 422 {
			t.Fatalf("%s should be refused: %d %s", what, code, body)
		}
	}
	if onServer() != nil {
		t.Fatal("a refused file must not be put there")
	}

	if code, body := upload(root, first); code != 200 {
		t.Fatalf("upload: %d %s", code, body)
	}
	if !bytes.Equal(onServer(), first) {
		t.Fatal("the upload is the file served")
	}
	if r := a.expect(a.call("GET", "/api/v1/app/android/info", "", nil), 200); r.Body["available"] != true || r.Body["size_bytes"] != float64(len(first)) {
		t.Fatalf("it can be downloaded: %s", r.Raw)
	}

	// A newer one replaces it, the one before is kept beside it, and a refused one changes nothing.
	second := fakeAPK(t, "AndroidManifest.xml", "classes.dex", "res/new.png")
	if code, body := upload(root, second); code != 200 {
		t.Fatalf("second upload: %d %s", code, body)
	}
	if code, _ := upload(root, []byte("broken")); code != 422 {
		t.Fatal("a broken file is refused")
	}
	if !bytes.Equal(onServer(), second) {
		t.Fatal("the newer build is served")
	}
	if kept, err := os.ReadFile(filepath.Join(dir, "kawaa.previous.apk")); err != nil || !bytes.Equal(kept, first) {
		t.Fatalf("the build before is kept: %v", err)
	}
	left, _ := filepath.Glob(filepath.Join(dir, ".upload-*"))
	if len(left) != 0 {
		t.Fatalf("no half uploads left behind: %v", left)
	}
	// The platform's own entries belong to no cooperative, so they are read as the platform administrator.
	var n int
	err := db.InTx(t.Context(), a.pool, db.Scope{PlatformAdmin: true}, func(tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), `SELECT count(*) FROM audit_logs WHERE action = 'platform.app_upload'`).Scan(&n)
	})
	if err != nil || n != 2 {
		t.Fatalf("each upload is audited: %d %v", n, err)
	}

	// A large file on a slow connection outlasts the server's usual limits on reading and writing.
	srv := httptest.NewUnstartedServer(a.h)
	srv.Config.ReadTimeout, srv.Config.WriteTimeout = 200*time.Millisecond, 200*time.Millisecond
	srv.Start()
	defer srv.Close()
	pr, pw := io.Pipe()
	go func() {
		_, _ = pw.Write(first[:10])
		time.Sleep(600 * time.Millisecond)
		_, _ = pw.Write(first[10:])
		_ = pw.Close()
	}()
	req, err := http.NewRequest("POST", srv.URL+"/api/v1/platform/app/android", pr)
	if err != nil {
		t.Fatal(err)
	}
	req.ContentLength = int64(len(first))
	req.Header.Set("Authorization", "Bearer "+root)
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("a slow upload: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || !bytes.Equal(onServer(), first) {
		t.Fatalf("a slow upload should still arrive: %d", res.StatusCode)
	}
}
