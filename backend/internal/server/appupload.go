package server

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
)

// Putting a new build of the Android app on the server. The system administrator alone may: what is
// uploaded here is what every phone is then offered to install.

const (
	appUploadRoute = "/api/v1/platform/app/android"
	// previousAppName is the build replaced by the last upload, kept to be put back by hand.
	previousAppName = "kawaa.previous.apk"
	// maxAppBytes is well above a release build, which is about 130 MB.
	maxAppBytes = 300 << 20
	// appUploadTime is how long an upload may take, in place of the limits that suit every other request.
	appUploadTime = 30 * time.Minute
)

var errNotAnApp = httpx.Unprocessable("not_an_apk", "This is not an Android app file (.apk), or it arrived incomplete.")

type appUpload struct {
	download *appDownload
	pool     *pgxpool.Pool
}

func (u *appUpload) handle(c *gin.Context) error {
	deadline := time.Now().Add(appUploadTime)
	rc := http.NewResponseController(c.Writer)
	for _, err := range []error{rc.SetReadDeadline(deadline), rc.SetWriteDeadline(deadline)} {
		if err != nil && !errors.Is(err, http.ErrNotSupported) {
			return err
		}
	}
	dir := filepath.Dir(u.download.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// Taken in beside the app, so that putting it in place is a rename and nobody downloads half a file.
	tmp, err := os.CreateTemp(dir, ".upload-*")
	if err != nil {
		return err
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name()) // already gone once it has been put in place
	}()
	sum := sha256.New()
	size, err := io.Copy(io.MultiWriter(tmp, sum), http.MaxBytesReader(c.Writer, c.Request.Body, maxAppBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return httpx.ErrBodyTooLarge
		}
		return err
	}
	if !isAPK(tmp, size) {
		return errNotAnApp
	}
	if err := tmp.Chmod(0o644); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	p := authz.From(c)
	checksum := hex.EncodeToString(sum.Sum(nil))
	err = db.InTx(c.Request.Context(), u.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := audit.Write(c.Request.Context(), tx, audit.Entry{ActorID: p.UserID, Action: "platform.app_upload",
			EntityType: "platform", EntityID: uuid.Nil, RequestID: httpx.RequestID(c),
			Data: map[string]any{"size_bytes": size, "sha256": checksum}}); err != nil {
			return err
		}
		return u.putInPlace(tmp.Name())
	})
	if err != nil {
		return err
	}
	u.download.info(c)
	return nil
}

// putInPlace makes the uploaded file the one served, keeping the one it replaces.
func (u *appUpload) putInPlace(from string) error {
	u.download.mu.Lock()
	defer u.download.mu.Unlock()
	previous := filepath.Join(filepath.Dir(u.download.path), previousAppName)
	if _, err := os.Stat(u.download.path); err == nil {
		if err := os.Remove(previous); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := os.Link(u.download.path, previous); err != nil {
			return err
		}
	}
	if err := os.Rename(from, u.download.path); err != nil {
		return err
	}
	u.download.sumFor = nil
	return nil
}

// isAPK says whether the file is a whole zip holding what every Android app holds. It does not say whose
// app it is: the phone refuses an update that is not signed with the key of the one installed.
func isAPK(f *os.File, size int64) bool {
	z, err := zip.NewReader(f, size)
	if err != nil {
		return false
	}
	found := map[string]bool{}
	for _, entry := range z.File {
		found[entry.Name] = true
	}
	return found["AndroidManifest.xml"] && found["classes.dex"]
}
