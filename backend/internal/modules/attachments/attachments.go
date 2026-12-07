// Package attachments keeps the files that prove a record: the payment slip, the receipt, the signed
// acknowledgement. The bytes live in the object store; the database holds whose they are.
//
// A file belongs to one record by type and id, and may be seen and added by the people who may see and
// work on that record, so a slip is no more public than the expense or payment it backs. The API serves
// the file itself, rather than handing out a link into the store, so that rule applies to every download.
package attachments

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/ids"
	"kawaa/internal/platform/objectstore"
)

const (
	// MaxBytes is the largest file taken: a phone photo of a slip, or a scanned page.
	MaxBytes = 5 << 20
	// MaxPerRecord stops a record collecting files without end.
	MaxPerRecord = 10
)

// allowed maps what a file is detected to be (from its bytes, never its name or what the client said)
// to the extension it is stored under.
var allowed = map[string]string{
	"image/jpeg":      ".jpg",
	"image/png":       ".png",
	"image/webp":      ".webp",
	"application/pdf": ".pdf",
}

type Meta struct{ RequestID string }

type Service struct {
	pool  *pgxpool.Pool
	store objectstore.Store // nil when no store is configured
}

func NewService(pool *pgxpool.Pool, store objectstore.Store) *Service {
	return &Service{pool: pool, store: store}
}

// Attachment is a file kept for a record.
type Attachment struct {
	ID           uuid.UUID `json:"id"`
	OwnerType    string    `json:"owner_type"`
	OwnerID      uuid.UUID `json:"owner_id"`
	FileName     string    `json:"file_name"`
	ContentType  string    `json:"content_type"`
	SizeBytes    int       `json:"size_bytes"`
	UploadedBy   uuid.UUID `json:"uploaded_by"`
	UploaderName string    `json:"uploaded_by_name"`
	UploadedAt   time.Time `json:"uploaded_at"`
}

// An owner is a kind of record a file can be attached to: the table it lives in, whether it belongs to a
// site, and who may add to it and who may look at it.
type owner struct {
	// query finds the record's site; a record with none selects NULL.
	query  string
	attach []string
	view   []string
	// orgWide asks for the permissions across the whole cooperative, for a record that belongs to no site.
	orgWide bool
}

var owners = map[string]owner{
	"expense": {
		query:  `SELECT facility_id FROM expenses WHERE id = $1 AND organization_id = $2`,
		attach: []string{"expense.record", "expense.approve", "cashbook.record"},
		view:   []string{"expense.view", "expense.record", "expense.approve", "ledger.view", "cashbook.view"},
	},
	"cash_book_entry": {
		query:  `SELECT facility_id FROM cash_book_entries WHERE id = $1 AND organization_id = $2`,
		attach: []string{"cashbook.record"},
		view:   []string{"cashbook.view", "cashbook.record", "expense.approve", "ledger.view"},
	},
	"sale_payment": {
		query:  `SELECT facility_id FROM stock_sale_payments WHERE id = $1 AND organization_id = $2`,
		attach: []string{"stock.payment.record"},
		view:   []string{"stock.payment.record", "ledger.view"},
	},
	"buyer_advance": {
		query:   `SELECT NULL::uuid FROM buyer_advances WHERE id = $1 AND organization_id = $2`,
		attach:  []string{"stock.payment.record"},
		view:    []string{"stock.payment.record", "ledger.view"},
		orgWide: true,
	},
	"farmer_run": {
		query:  `SELECT facility_id FROM farmer_payment_runs WHERE id = $1 AND organization_id = $2`,
		attach: []string{"payment.create", "payment.execute"},
		view:   []string{"payment.create", "payment.approve", "payment.execute", "ledger.view"},
	},
}

// holds says whether the caller has any of the permissions for a record at a site (or, for one with no
// site, across the cooperative).
func holds(p *authz.Principal, perms []string, facility *uuid.UUID, orgWide bool) bool {
	for _, perm := range perms {
		switch {
		case facility != nil && p.Grants.HasAt(perm, *facility):
			return true
		case (facility == nil || orgWide) && p.Grants.HasOrgWide(perm):
			return true
		}
	}
	return false
}

func ownerOf(kind string) (owner, error) {
	o, ok := owners[kind]
	if !ok {
		return owner{}, httpx.FieldErr("owner_type", "is not something a file can be attached to.")
	}
	return o, nil
}

func denied() error {
	return httpx.Forbidden("permission_denied", "You do not have permission to perform this action.")
}

func unavailable() error {
	return httpx.NewError(http.StatusServiceUnavailable, "attachments_unavailable",
		"Attaching files is not set up on this server.")
}

// facilityOf finds the record, which also proves it is the caller's own cooperative's.
func facilityOf(ctx context.Context, tx pgx.Tx, o owner, orgID, id uuid.UUID) (*uuid.UUID, error) {
	var facility *uuid.UUID
	if err := tx.QueryRow(ctx, o.query, id, orgID).Scan(&facility); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, httpx.NotFound("record_not_found", "There is no such record to attach to.")
		}
		return nil, err
	}
	return facility, nil
}

const columns = `a.id, a.owner_type, a.owner_id, a.file_name, a.content_type, a.size_bytes, a.uploaded_by,
	COALESCE(u.full_name, ''), a.uploaded_at`

func scan(row pgx.Row, a *Attachment) error {
	return row.Scan(&a.ID, &a.OwnerType, &a.OwnerID, &a.FileName, &a.ContentType, &a.SizeBytes, &a.UploadedBy, &a.UploaderName, &a.UploadedAt)
}

// List returns the files attached to a record, oldest first.
func (s *Service) List(ctx context.Context, p *authz.Principal, kind string, id uuid.UUID) ([]Attachment, error) {
	o, err := ownerOf(kind)
	if err != nil {
		return nil, err
	}
	out := []Attachment{}
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		facility, err := facilityOf(ctx, tx, o, p.OrgID, id)
		if err != nil {
			return err
		}
		if !holds(p, o.view, facility, o.orgWide) {
			return denied()
		}
		rows, err := tx.Query(ctx,
			`SELECT `+columns+` FROM attachments a LEFT JOIN users u ON u.id = a.uploaded_by
			  WHERE a.organization_id = $1 AND a.owner_type = $2 AND a.owner_id = $3
			  ORDER BY a.uploaded_at, a.id`, p.OrgID, kind, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a Attachment
			if err := scan(rows, &a); err != nil {
				return err
			}
			out = append(out, a)
		}
		return rows.Err()
	})
	return out, err
}

// Counts says how many files each of the given records has, so a list can show which have a slip.
// Only records the caller may look at at all are counted.
func (s *Service) Counts(ctx context.Context, p *authz.Principal, kind string, recordIDs []uuid.UUID) (map[uuid.UUID]int, error) {
	o, err := ownerOf(kind)
	if err != nil {
		return nil, err
	}
	if len(recordIDs) > 200 {
		return nil, httpx.FieldErr("ids", "may name at most 200 records.")
	}
	counts := map[uuid.UUID]int{}
	any := false
	for _, perm := range o.view {
		if p.Grants.Has(perm) {
			any = true
		}
	}
	if !any {
		return counts, nil
	}
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx,
			`SELECT owner_id, count(*)::int FROM attachments
			  WHERE organization_id = $1 AND owner_type = $2 AND owner_id = ANY($3) GROUP BY owner_id`,
			p.OrgID, kind, recordIDs)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			var n int
			if err := rows.Scan(&id, &n); err != nil {
				return err
			}
			counts[id] = n
		}
		return rows.Err()
	})
	return counts, err
}

// cleanName keeps a file name to something safe to show and to put in a header: no path, no control
// characters, a sensible length.
func cleanName(raw, ext string) string {
	name := filepath.Base(strings.ReplaceAll(raw, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '"' || r == '<' || r == '>' || r == ':' || r == '*' || r == '?' || r == '|' {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." {
		name = "slip" + ext
	}
	if r := []rune(name); len(r) > 100 {
		name = string(r[:100])
	}
	return name
}

// Add stores a file and attaches it to a record.
func (s *Service) Add(ctx context.Context, p *authz.Principal, kind string, id uuid.UUID, fileName string, data []byte, m Meta) (Attachment, error) {
	if s.store == nil {
		return Attachment{}, unavailable()
	}
	o, err := ownerOf(kind)
	if err != nil {
		return Attachment{}, err
	}
	if len(data) == 0 {
		return Attachment{}, httpx.FieldErr("file", "is empty.")
	}
	if len(data) > MaxBytes {
		return Attachment{}, httpx.FieldErr("file", fmt.Sprintf("is too large; the most is %d MB.", MaxBytes>>20))
	}
	contentType := http.DetectContentType(data)
	if i := strings.IndexByte(contentType, ';'); i >= 0 {
		contentType = contentType[:i]
	}
	ext, ok := allowed[contentType]
	if !ok {
		return Attachment{}, httpx.FieldErr("file", "must be a photo (JPEG, PNG or WebP) or a PDF.")
	}
	name := cleanName(fileName, ext)

	attachmentID := ids.New()
	key := fmt.Sprintf("%s/%s/%s/%s", p.OrgID, kind, id, attachmentID)
	var out Attachment
	// The file goes into the store first, and is taken out again if the row cannot be written, so a
	// failure leaves nothing behind that no record points to.
	stored := false
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		facility, err := facilityOf(ctx, tx, o, p.OrgID, id)
		if err != nil {
			return err
		}
		if !holds(p, o.attach, facility, o.orgWide) {
			return denied()
		}
		var n int
		if err := tx.QueryRow(ctx,
			`SELECT count(*)::int FROM attachments WHERE organization_id = $1 AND owner_type = $2 AND owner_id = $3`,
			p.OrgID, kind, id).Scan(&n); err != nil {
			return err
		}
		if n >= MaxPerRecord {
			return httpx.Conflict("too_many_files", fmt.Sprintf("A record may have at most %d files.", MaxPerRecord))
		}
		if err := s.store.Put(ctx, key, contentType, data); err != nil {
			return fmt.Errorf("storing attachment: %w", err)
		}
		stored = true
		if _, err := tx.Exec(ctx,
			`INSERT INTO attachments (id, organization_id, owner_type, owner_id, file_name, content_type, size_bytes, storage_key, uploaded_by)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			attachmentID, p.OrgID, kind, id, name, contentType, len(data), key, p.UserID); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "attachment.add",
			EntityType: kind, EntityID: id, RequestID: m.RequestID,
			Data: map[string]any{"attachment_id": attachmentID, "file_name": name, "size_bytes": len(data)}}); err != nil {
			return err
		}
		return scan(tx.QueryRow(ctx,
			`SELECT `+columns+` FROM attachments a LEFT JOIN users u ON u.id = a.uploaded_by WHERE a.id = $1`, attachmentID), &out)
	})
	if err != nil && stored {
		_ = s.store.Delete(context.WithoutCancel(ctx), key)
	}
	return out, err
}

// File is a file read back, with what is needed to serve it.
type File struct {
	Attachment
	Body io.ReadCloser
}

// Open finds an attachment the caller may see and opens its file.
func (s *Service) Open(ctx context.Context, p *authz.Principal, id uuid.UUID) (File, error) {
	if s.store == nil {
		return File{}, unavailable()
	}
	var f File
	var key string
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		row := tx.QueryRow(ctx,
			`SELECT `+columns+`, a.storage_key FROM attachments a LEFT JOIN users u ON u.id = a.uploaded_by
			  WHERE a.id = $1 AND a.organization_id = $2`, id, p.OrgID)
		if err := row.Scan(&f.ID, &f.OwnerType, &f.OwnerID, &f.FileName, &f.ContentType, &f.SizeBytes, &f.UploadedBy, &f.UploaderName, &f.UploadedAt, &key); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.NotFound("attachment_not_found", "There is no such file.")
			}
			return err
		}
		o, err := ownerOf(f.OwnerType)
		if err != nil {
			return err
		}
		facility, err := facilityOf(ctx, tx, o, p.OrgID, f.OwnerID)
		if err != nil {
			return err
		}
		if !holds(p, o.view, facility, o.orgWide) {
			return denied()
		}
		return nil
	})
	if err != nil {
		return File{}, err
	}
	body, err := s.store.Get(ctx, key)
	if err != nil {
		if errors.Is(err, objectstore.ErrNotFound) {
			return File{}, httpx.NotFound("attachment_missing", "The file is no longer in storage.")
		}
		return File{}, err
	}
	f.Body = body
	return f, nil
}

// Remove takes an attachment off a record. Only whoever attached it may, and it is audited.
func (s *Service) Remove(ctx context.Context, p *authz.Principal, id uuid.UUID, m Meta) error {
	if s.store == nil {
		return unavailable()
	}
	var key string
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var a Attachment
		var uploader uuid.UUID
		if err := tx.QueryRow(ctx,
			`SELECT owner_type, owner_id, file_name, uploaded_by, storage_key FROM attachments WHERE id = $1 AND organization_id = $2`,
			id, p.OrgID).Scan(&a.OwnerType, &a.OwnerID, &a.FileName, &uploader, &key); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.NotFound("attachment_not_found", "There is no such file.")
			}
			return err
		}
		if uploader != p.UserID {
			return httpx.Forbidden("not_uploader", "Only the person who attached a file may remove it.")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM attachments WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "attachment.remove",
			EntityType: a.OwnerType, EntityID: a.OwnerID, RequestID: m.RequestID,
			Data: map[string]any{"attachment_id": id, "file_name": a.FileName}})
	})
	if err != nil {
		return err
	}
	// The row is gone, so the file is unreachable either way; a failure here only leaves an orphan.
	_ = s.store.Delete(context.WithoutCancel(ctx), key)
	return nil
}
