package attachments

import (
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/httpx"
)

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func meta(c *gin.Context) Meta { return Meta{RequestID: httpx.RequestID(c)} }

// Each record's own permissions decide, in the service, so the routes only need a signed-in member.
func (h *Handler) RegisterTenant(r gin.IRoutes) {
	r.GET("/attachments", httpx.Handle(h.list))
	r.GET("/attachments/counts", httpx.Handle(h.counts))
	r.POST("/attachments", httpx.Handle(h.add))
	r.GET("/attachments/:id/file", httpx.Handle(h.file))
	r.DELETE("/attachments/:id", httpx.Handle(h.remove))
}

func ownerParams(c *gin.Context, src func(string) string) (string, uuid.UUID, error) {
	id, err := uuid.Parse(src("owner_id"))
	if err != nil {
		return "", uuid.Nil, httpx.FieldErr("owner_id", "must be a record id.")
	}
	return src("owner_type"), id, nil
}

func (h *Handler) list(c *gin.Context) error {
	kind, id, err := ownerParams(c, c.Query)
	if err != nil {
		return err
	}
	items, err := h.svc.List(c.Request.Context(), authz.From(c), kind, id)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
	return nil
}

func (h *Handler) counts(c *gin.Context) error {
	var recordIDs []uuid.UUID
	for _, raw := range strings.Split(c.Query("ids"), ",") {
		if raw = strings.TrimSpace(raw); raw == "" {
			continue
		}
		id, err := uuid.Parse(raw)
		if err != nil {
			return httpx.FieldErr("ids", "must be a comma-separated list of record ids.")
		}
		recordIDs = append(recordIDs, id)
	}
	counts, err := h.svc.Counts(c.Request.Context(), authz.From(c), c.Query("owner_type"), recordIDs)
	if err != nil {
		return err
	}
	out := make(map[string]int, len(counts))
	for id, n := range counts {
		out[id.String()] = n
	}
	c.JSON(http.StatusOK, gin.H{"counts": out})
	return nil
}

// add takes a multipart form: owner_type, owner_id and the file.
func (h *Handler) add(c *gin.Context) error {
	// A little over the limit, so a file that is just too big is told so rather than cut off.
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, MaxBytes+(1<<20))
	if err := c.Request.ParseMultipartForm(MaxBytes + (1 << 20)); err != nil {
		return httpx.FieldErr("file", "could not be read; the most is 5 MB.")
	}
	kind, id, err := ownerParams(c, c.PostForm)
	if err != nil {
		return err
	}
	header, err := c.FormFile("file")
	if err != nil {
		return httpx.FieldErr("file", "is required.")
	}
	if header.Size > MaxBytes {
		return httpx.FieldErr("file", "is too large; the most is 5 MB.")
	}
	f, err := header.Open()
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxBytes+1))
	if err != nil {
		return err
	}
	a, err := h.svc.Add(c.Request.Context(), authz.From(c), kind, id, header.Filename, data, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, a)
	return nil
}

func (h *Handler) file(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	f, err := h.svc.Open(c.Request.Context(), authz.From(c), id)
	if err != nil {
		return err
	}
	defer f.Body.Close()
	c.Header("Content-Type", f.ContentType)
	c.Header("Content-Length", itoa(f.SizeBytes))
	// Shown in the browser rather than saved, but never run as a page, and never kept by a shared cache.
	c.Header("Content-Disposition", "inline; filename*=UTF-8''"+url.PathEscape(f.FileName))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "sandbox; default-src 'none'")
	c.Header("Cache-Control", "private, no-store")
	c.Status(http.StatusOK)
	_, err = io.Copy(c.Writer, f.Body)
	return err
}

func (h *Handler) remove(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	if err := h.svc.Remove(c.Request.Context(), authz.From(c), id, meta(c)); err != nil {
		return err
	}
	c.Status(http.StatusNoContent)
	return nil
}

func itoa(n int) string { return strconv.Itoa(n) }
