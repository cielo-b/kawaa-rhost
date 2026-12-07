// Package collection records coffee deliveries (weighing, grading, pricing at
// the moment of recording, receipts) and manages the field devices that
// record them offline.
package collection

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/siteaccess"
)

type Service struct{ pool *pgxpool.Pool }

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

type Meta struct{ RequestID string }

type Device struct {
	ID           uuid.UUID  `json:"id"`
	DeviceCode   string     `json:"device_code"`
	MemberID     uuid.UUID  `json:"member_id"`
	Platform     string     `json:"platform"`
	Model        *string    `json:"model"`
	AppVersion   *string    `json:"app_version"`
	Status       string     `json:"status"`
	RegisteredAt time.Time  `json:"registered_at"`
	LastSeenAt   time.Time  `json:"last_seen_at"`
	LastPushAt   *time.Time `json:"last_push_at"`
	LastPullAt   *time.Time `json:"last_pull_at"`
	RevokedAt    *time.Time `json:"revoked_at"`
	// LastNumbers is sent when a phone registers, so it carries on counting.
	LastNumbers *LastNumbers `json:"last_numbers,omitempty"`
}

const deviceColumns = `id, device_code, member_id, platform, model, app_version, status, registered_at, last_seen_at,
  last_push_at, last_pull_at, revoked_at`

func scanDevice(r pgx.Row) (Device, error) {
	var d Device
	err := r.Scan(&d.ID, &d.DeviceCode, &d.MemberID, &d.Platform, &d.Model, &d.AppVersion, &d.Status, &d.RegisteredAt,
		&d.LastSeenAt, &d.LastPushAt, &d.LastPullAt, &d.RevokedAt)
	return d, err
}

var ErrDeviceRevoked = httpx.Forbidden("device_revoked", "This device has been revoked. Contact your cooperative administrator.")

type RegisterDeviceInput struct {
	DeviceID   *uuid.UUID `json:"device_id" binding:"required"`
	Platform   string     `json:"platform" binding:"required,oneof=android ios web"`
	Model      string     `json:"model" binding:"max=100"`
	AppVersion string     `json:"app_version" binding:"max=40"`
}

// RegisterDevice registers a phone (or re-registers it for the current user).
// The short device code is used in receipt numbers printed offline.
func (s *Service) RegisterDevice(ctx context.Context, p *authz.Principal, in RegisterDeviceInput, m Meta) (device *Device, err error) {
	var out Device
	defer func() {
		if err != nil || device == nil {
			return
		}
		var n LastNumbers
		if n, err = LastNumbersFor(ctx, s.pool, p, device.DeviceCode); err != nil {
			device = nil
			return
		}
		device.LastNumbers = &n
	}()
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		existing, err := scanDevice(tx.QueryRow(ctx, `SELECT `+deviceColumns+` FROM devices WHERE id = $1 AND organization_id = $2 FOR UPDATE`,
			*in.DeviceID, p.OrgID))
		switch {
		case err == nil:
			if existing.Status == "revoked" {
				return ErrDeviceRevoked
			}
			out, err = scanDevice(tx.QueryRow(ctx,
				`UPDATE devices SET member_id = $2, platform = $3, model = $4, app_version = $5, last_seen_at = now()
				  WHERE id = $1 RETURNING `+deviceColumns,
				*in.DeviceID, p.MemberID, in.Platform, optString(in.Model), optString(in.AppVersion)))
			return err
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		code, err := siteaccess.NextCode(ctx, tx, p.OrgID, "device", "D", 3)
		if err != nil {
			return err
		}
		out, err = scanDevice(tx.QueryRow(ctx,
			`INSERT INTO devices (id, organization_id, device_code, member_id, platform, model, app_version)
			 VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING `+deviceColumns,
			*in.DeviceID, p.OrgID, code, p.MemberID, in.Platform, optString(in.Model), optString(in.AppVersion)))
		if db.IsUniqueViolation(err) {
			return httpx.Conflict("device_id_in_use", "This device id is registered elsewhere; reinstall the app to get a new one.")
		}
		if err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "device.register",
			EntityType: "device", EntityID: out.ID, RequestID: m.RequestID,
			Data: map[string]any{"device_code": code, "platform": in.Platform, "app_version": in.AppVersion}})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// UseDevice checks a device may sync and records the activity ("push" or "pull").
func UseDevice(ctx context.Context, tx pgx.Tx, p *authz.Principal, deviceID uuid.UUID, activity string) (*Device, error) {
	col := "last_push_at"
	if activity == "pull" {
		col = "last_pull_at"
	}
	d, err := scanDevice(tx.QueryRow(ctx,
		`UPDATE devices SET last_seen_at = now(), `+col+` = now(), member_id = $3
		  WHERE id = $1 AND organization_id = $2 RETURNING `+deviceColumns, deviceID, p.OrgID, p.MemberID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, httpx.Unprocessable("device_not_registered", "Register this device first (POST /api/v1/devices/register).")
	}
	if err != nil {
		return nil, err
	}
	if d.Status == "revoked" {
		return nil, ErrDeviceRevoked
	}
	return &d, nil
}

func (s *Service) ListDevices(ctx context.Context, p *authz.Principal) ([]Device, error) {
	var out []Device
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+deviceColumns+` FROM devices WHERE organization_id = $1 ORDER BY device_code`, p.OrgID)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Device, error) { return scanDevice(r) })
		return err
	})
	if out == nil {
		out = []Device{}
	}
	return out, err
}

// RevokeDevice blocks a lost or stolen device from syncing.
func (s *Service) RevokeDevice(ctx context.Context, p *authz.Principal, id uuid.UUID, m Meta) (*Device, error) {
	var out Device
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var err error
		out, err = scanDevice(tx.QueryRow(ctx,
			`UPDATE devices SET status = 'revoked', revoked_at = now(), revoked_by = $3
			  WHERE id = $1 AND organization_id = $2 RETURNING `+deviceColumns, id, p.OrgID, p.UserID))
		if err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "device.revoke",
			EntityType: "device", EntityID: id, RequestID: m.RequestID})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func optString(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}
