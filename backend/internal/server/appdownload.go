package server

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"kawaa/internal/platform/httpx"
)

// The Android app, for people to install by scanning the QR code on the dashboard.
//
// It is the one file in the folder `KAWAA_APP_DIR` called kawaa.apk, served to anybody who asks: it is the
// app itself and holds no data, and a field agent who has not signed in yet is exactly who needs it. The name
// is fixed, so nothing a caller sends picks the file.
const appFileName = "kawaa.apk"

type appDownload struct {
	path string

	mu     sync.Mutex
	sumFor os.FileInfo // the file the cached checksum belongs to
	sum    string
}

// AppDownload says whether the app can be downloaded, and how to check what arrived.
type AppDownload struct {
	Available bool       `json:"available"`
	FileName  string     `json:"file_name"`
	SizeBytes int64      `json:"size_bytes"`
	UpdatedAt *time.Time `json:"updated_at"`
	// SHA256 of the file, so an installer can check the download is whole.
	SHA256 *string `json:"sha256"`
}

func registerAppDownload(v1 *gin.RouterGroup, dir string) *appDownload {
	a := &appDownload{path: filepath.Join(dir, appFileName)}
	v1.GET("/app/android", a.serve)
	v1.HEAD("/app/android", a.serve)
	v1.GET("/app/android/info", a.info)
	return a
}

// checksum is worked out once per version of the file: it is large and read on every visit to the page.
func (a *appDownload) checksum(info os.FileInfo) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.sumFor != nil && a.sumFor.ModTime().Equal(info.ModTime()) && a.sumFor.Size() == info.Size() {
		return a.sum, nil
	}
	f, err := os.Open(a.path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	a.sumFor, a.sum = info, hex.EncodeToString(h.Sum(nil))
	return a.sum, nil
}

func (a *appDownload) info(c *gin.Context) {
	st, err := os.Stat(a.path)
	if err != nil || st.IsDir() {
		c.JSON(http.StatusOK, AppDownload{Available: false, FileName: appFileName})
		return
	}
	sum, err := a.checksum(st)
	if err != nil {
		httpx.WriteError(c, err)
		return
	}
	at := st.ModTime().UTC()
	c.JSON(http.StatusOK, AppDownload{Available: true, FileName: appFileName, SizeBytes: st.Size(), UpdatedAt: &at, SHA256: &sum})
}

func (a *appDownload) serve(c *gin.Context) {
	f, err := os.Open(a.path)
	if err != nil {
		httpx.WriteError(c, httpx.NotFound("app_not_available", "The app is not available to download yet."))
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		httpx.WriteError(c, httpx.NotFound("app_not_available", "The app is not available to download yet."))
		return
	}
	c.Header("Content-Type", "application/vnd.android.package-archive")
	c.Header("Content-Disposition", `attachment; filename="`+appFileName+`"`)
	// A new version replaces the file under the same address, so phones must ask again rather than reuse a copy.
	c.Header("Cache-Control", "no-cache")
	// ServeContent answers a resumed download (Range), which a long download on a weak connection needs.
	http.ServeContent(c.Writer, c.Request, appFileName, st.ModTime(), f)
}
