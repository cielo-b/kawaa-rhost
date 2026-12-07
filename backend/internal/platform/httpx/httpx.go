// Package httpx holds HTTP helpers shared by all modules: RFC 9457 problem
// responses, request binding, request IDs, logging and pagination.
package httpx

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Error is an error with an HTTP status and a stable machine-readable code.
type Error struct {
	Status  int
	Code    string
	Detail  string
	Fields  []FieldError
	Details any // extra machine-readable data, e.g. duplicate candidates
}

func (e *Error) Error() string { return fmt.Sprintf("%d %s: %s", e.Status, e.Code, e.Detail) }

type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

func NewError(status int, code, detail string) *Error {
	return &Error{Status: status, Code: code, Detail: detail}
}
func BadRequest(code, detail string) *Error   { return NewError(http.StatusBadRequest, code, detail) }
func Unauthorized(code, detail string) *Error { return NewError(http.StatusUnauthorized, code, detail) }
func Forbidden(code, detail string) *Error    { return NewError(http.StatusForbidden, code, detail) }
func NotFound(code, detail string) *Error     { return NewError(http.StatusNotFound, code, detail) }
func Conflict(code, detail string) *Error     { return NewError(http.StatusConflict, code, detail) }
func Unprocessable(code, detail string) *Error {
	return NewError(http.StatusUnprocessableEntity, code, detail)
}

var ErrNotFound = NotFound("not_found", "The requested resource was not found.")

// FieldErr is a 422 validation error for a single field.
func FieldErr(field, message string) *Error {
	return &Error{Status: http.StatusUnprocessableEntity, Code: "validation_failed", Detail: "The request body is invalid.",
		Fields: []FieldError{{Field: field, Message: message}}}
}

var codePattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9-]{0,31}$`)

// NormalizeCode upper-cases a short business code (organization, facility,
// group codes) and checks it is letters, digits and dashes.
func NormalizeCode(field, raw string, minLen int) (string, error) {
	code := strings.ToUpper(strings.TrimSpace(raw))
	if len(code) < minLen || !codePattern.MatchString(code) {
		return "", FieldErr(field, "must be letters, digits and dashes (max 32)")
	}
	return code, nil
}

type problem struct {
	Type      string       `json:"type"`
	Title     string       `json:"title"`
	Status    int          `json:"status"`
	Code      string       `json:"code"`
	Detail    string       `json:"detail,omitempty"`
	Errors    []FieldError `json:"errors,omitempty"`
	Details   any          `json:"details,omitempty"`
	RequestID string       `json:"request_id,omitempty"`
}

// WriteError writes err as an application/problem+json response and aborts.
func WriteError(c *gin.Context, err error) {
	e := toError(c, err)
	body, _ := json.Marshal(problem{
		Type:      "about:blank",
		Title:     http.StatusText(e.Status),
		Status:    e.Status,
		Code:      e.Code,
		Detail:    e.Detail,
		Errors:    e.Fields,
		Details:   e.Details,
		RequestID: RequestID(c),
	})
	c.Abort()
	c.Data(e.Status, "application/problem+json", body)
}

func toError(c *gin.Context, err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return Conflict("duplicate", "A record with the same unique value already exists.")
		case "23503":
			return Unprocessable("invalid_reference", "A referenced record does not exist in this organization.")
		case "23514":
			return Unprocessable("constraint_violation", "A value is not allowed.")
		case "42501": // row-level security rejected the write
			return Forbidden("tenant_violation", "This action is not allowed for the active organization.")
		}
	}
	if timedOut(err) {
		slog.WarnContext(c.Request.Context(), "request timed out", "err", err, "request_id", RequestID(c))
		return ErrTimedOut
	}
	slog.ErrorContext(c.Request.Context(), "unhandled error", "err", err, "request_id", RequestID(c))
	return NewError(http.StatusInternalServerError, "internal_error", "An unexpected error occurred.")
}

// Handle adapts an error-returning handler to gin.
func Handle(fn func(c *gin.Context) error) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := fn(c); err != nil {
			WriteError(c, err)
		}
	}
}

var initOnce sync.Once

// Init configures request binding: JSON field names in validation errors and
// rejection of unknown fields (catches client typos early).
func Init() {
	initOnce.Do(func() {
		binding.EnableDecoderDisallowUnknownFields = true
		if v, ok := binding.Validator.Engine().(*validator.Validate); ok {
			v.RegisterTagNameFunc(func(f reflect.StructField) string {
				name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
				if name == "-" {
					return ""
				}
				return name
			})
		}
	})
}

// BindJSON decodes and validates the request body.
func BindJSON(c *gin.Context, dst any) error {
	err := c.ShouldBindJSON(dst)
	if err == nil {
		return nil
	}
	return bindError(err)
}

// BindOptionalJSON is BindJSON for a body whose fields are all optional: an
// empty request body leaves dst as it is instead of failing.
func BindOptionalJSON(c *gin.Context, dst any) error {
	if c.Request.Body == nil || c.Request.ContentLength == 0 {
		return nil
	}
	return BindJSON(c, dst)
}

// DecodeJSON strictly decodes raw JSON into dst (unknown fields rejected) and
// validates it with the same rules as request bodies. Used for payloads
// embedded in other requests, such as offline sync transactions.
func DecodeJSON(raw []byte, dst any) error {
	Init()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return bindError(err)
	}
	if err := binding.Validator.ValidateStruct(dst); err != nil {
		return bindError(err)
	}
	return nil
}

func bindError(err error) error {
	var ve validator.ValidationErrors
	if errors.As(err, &ve) {
		fields := make([]FieldError, 0, len(ve))
		for _, fe := range ve {
			field := fe.Namespace()
			if _, rest, ok := strings.Cut(field, "."); ok {
				field = rest
			}
			fields = append(fields, FieldError{Field: field, Message: fieldMessage(fe)})
		}
		return &Error{Status: http.StatusUnprocessableEntity, Code: "validation_failed", Detail: "The request body is invalid.", Fields: fields}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return ErrBodyTooLarge
	}
	return BadRequest("invalid_body", "The request body is not valid JSON for this endpoint: "+err.Error())
}

func fieldMessage(fe validator.FieldError) string {
	switch fe.Tag() {
	case "required":
		return "is required"
	case "email":
		return "must be a valid email address"
	case "oneof":
		return "must be one of: " + fe.Param()
	case "min":
		return "must be at least " + fe.Param()
	case "max":
		return "must be at most " + fe.Param()
	case "len":
		return "must have length " + fe.Param()
	case "gte":
		return "must be >= " + fe.Param()
	case "lte":
		return "must be <= " + fe.Param()
	default:
		return "failed validation: " + fe.Tag()
	}
}

// ParamUUID reads a UUID path parameter. Malformed ids are reported as 404.
func ParamUUID(c *gin.Context, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(c.Param(name))
	if err != nil {
		return uuid.Nil, ErrNotFound
	}
	return id, nil
}

// Page is keyset pagination over time-ordered UUIDv7 ids.
type Page struct {
	Limit int
	After *uuid.UUID
}

func ParsePage(c *gin.Context) (Page, error) {
	p := Page{Limit: 50}
	if s := c.Query("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > 200 {
			return p, BadRequest("invalid_limit", "limit must be between 1 and 200.")
		}
		p.Limit = n
	}
	if s := c.Query("cursor"); s != "" {
		id, err := uuid.Parse(s)
		if err != nil {
			return p, BadRequest("invalid_cursor", "cursor is not valid.")
		}
		p.After = &id
	}
	return p, nil
}

type List[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

// NewList builds a page from up to limit+1 fetched rows.
func NewList[T any](items []T, limit int, idOf func(T) uuid.UUID) List[T] {
	if items == nil {
		items = []T{}
	}
	var next *string
	if len(items) > limit {
		items = items[:limit]
		s := idOf(items[len(items)-1]).String()
		next = &s
	}
	return List[T]{Items: items, NextCursor: next}
}

const requestIDKey = "kawaa.request_id"

var safeRequestID = regexp.MustCompile(`^[A-Za-z0-9-]{8,64}$`)

func RequestIDMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader("X-Request-ID")
		if !safeRequestID.MatchString(id) {
			id = uuid.NewString()
		}
		c.Set(requestIDKey, id)
		c.Header("X-Request-ID", id)
		c.Next()
	}
}

func RequestID(c *gin.Context) string { return c.GetString(requestIDKey) }

func AccessLog(l *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		path := c.FullPath()
		if path == "" {
			path = c.Request.URL.Path
		}
		l.Info("http_request",
			"method", c.Request.Method,
			"path", path,
			"status", c.Writer.Status(),
			"duration_ms", time.Since(start).Milliseconds(),
			"request_id", RequestID(c),
			"ip", c.ClientIP())
	}
}

// CORS lets browser apps on the listed origins call the API (e.g. the field
// app's web preview at http://localhost:8081). Phones and server-to-server
// calls do not need it. The API uses bearer tokens, not cookies, so
// credentials are never allowed. An empty list disables CORS.
func CORS(origins []string) gin.HandlerFunc {
	allowed := map[string]bool{}
	for _, o := range origins {
		if o = strings.TrimRight(strings.TrimSpace(o), "/"); o != "" {
			allowed[o] = true
		}
	}
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin == "" || !allowed[origin] {
			c.Next()
			return
		}
		h := c.Writer.Header()
		h.Set("Access-Control-Allow-Origin", origin)
		h.Add("Vary", "Origin")
		h.Set("Access-Control-Expose-Headers", "X-Request-ID")
		if c.Request.Method == http.MethodOptions {
			h.Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Request-ID")
			h.Set("Access-Control-Max-Age", "600")
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

func Recovery() gin.HandlerFunc {
	return gin.CustomRecovery(func(c *gin.Context, rec any) {
		slog.Error("panic", "panic", rec, "request_id", RequestID(c))
		WriteError(c, NewError(http.StatusInternalServerError, "internal_error", "An unexpected error occurred."))
	})
}
