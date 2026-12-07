// Package offline is the sync API used by the field app: push uploads
// transactions recorded offline (each gets its own result, so one failure
// never blocks the rest), pull downloads the reference data a phone needs,
// incrementally and safely (see pull.go).
package offline

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"kawaa/internal/modules/collection"
	"kawaa/internal/modules/farmers"
	"kawaa/internal/modules/transport"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
)

type Service struct {
	pool       *pgxpool.Pool
	collection *collection.Service
	farmers    *farmers.Service
	transport  *transport.Service
}

func NewService(pool *pgxpool.Pool, c *collection.Service, f *farmers.Service, t *transport.Service) *Service {
	return &Service{pool: pool, collection: c, farmers: f, transport: t}
}

type PushTransaction struct {
	ClientTransactionID *uuid.UUID      `json:"client_transaction_id" binding:"required"`
	Type                string          `json:"type" binding:"required,oneof=farmer_registration farmer_update transporter_registration transporter_update transporter_payment transport_pickup coffee_delivery farmer_payment dispatch dispatch_receipt dispatch_arrival"`
	DeviceRecordedAt    *time.Time      `json:"device_recorded_at" binding:"required"`
	Payload             json.RawMessage `json:"payload" binding:"required"`
}

type PushInput struct {
	DeviceID     *uuid.UUID        `json:"device_id" binding:"required"`
	Transactions []PushTransaction `json:"transactions" binding:"required,min=1,max=200,dive"`
}

// Result statuses:
//   - accepted:  stored now (check record.review_reasons / status for follow-up)
//   - duplicate: already stored earlier; the phone can mark it synced
//   - rejected:  will not succeed if retried unchanged; show it to the user
//   - error:     temporary server problem; keep it queued and retry later
type PushResult struct {
	ClientTransactionID uuid.UUID          `json:"client_transaction_id"`
	Type                string             `json:"type"`
	Status              string             `json:"status"`
	Code                string             `json:"code,omitempty"`
	Message             string             `json:"message,omitempty"`
	Fields              []httpx.FieldError `json:"fields,omitempty"`
	Details             any                `json:"details,omitempty"`
	Record              any                `json:"record,omitempty"`
}

type PushResponse struct {
	Results    []PushResult `json:"results"`
	ServerTime time.Time    `json:"server_time"`
}

// Push stores offline transactions in order, each in its own database
// transaction. Ordering matters: a farmer registered offline must come before
// the pickups and deliveries that reference them.
func (s *Service) Push(ctx context.Context, p *authz.Principal, in PushInput, requestID string) (*PushResponse, error) {
	var device *collection.Device
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var err error
		device, err = collection.UseDevice(ctx, tx, p, *in.DeviceID, "push")
		return err
	})
	if err != nil {
		return nil, err
	}

	res := &PushResponse{Results: make([]PushResult, 0, len(in.Transactions))}
	for _, t := range in.Transactions {
		r := PushResult{ClientTransactionID: *t.ClientTransactionID, Type: t.Type}
		record, created, err := s.apply(ctx, p, device, t, requestID)
		switch {
		case err == nil && created:
			r.Status, r.Record = "accepted", record
		case err == nil:
			r.Status, r.Record = "duplicate", record
		default:
			var he *httpx.Error
			if errors.As(err, &he) && he.Status < 500 {
				r.Status, r.Code, r.Message, r.Fields, r.Details = "rejected", he.Code, he.Detail, he.Fields, he.Details
				// A number the phone has already used: say how far its numbers
				// have got, so it can renumber the record and send it again.
				if he.Code == "receipt_number_taken" || he.Code == "slip_number_taken" {
					if n, err := collection.LastNumbersFor(ctx, s.pool, p, device.DeviceCode); err == nil {
						r.Details = map[string]any{"last_numbers": n}
					}
				}
				// A refused transaction is the hardest thing to diagnose in this
				// system: the agent sees it on their phone and the server knew
				// why, but said so only to them. The code and the message name
				// the rule or the field, never the farmer's details, so this is
				// safe to log and is often the only copy anybody can read.
				slog.WarnContext(ctx, "sync push rejected", "type", t.Type, "code", r.Code, "message", r.Message,
					"client_transaction_id", r.ClientTransactionID, "device_id", device.ID, "request_id", requestID)
			} else {
				slog.ErrorContext(ctx, "sync push failed", "err", err, "client_transaction_id", r.ClientTransactionID, "request_id", requestID)
				r.Status, r.Code, r.Message = "error", "temporary_error", "The server could not store this now; it will be retried."
			}
		}
		res.Results = append(res.Results, r)
	}
	res.ServerTime = time.Now().UTC()
	return res, nil
}

func (s *Service) apply(ctx context.Context, p *authz.Principal, device *collection.Device, t PushTransaction, requestID string) (any, bool, error) {
	switch t.Type {
	case "farmer_registration":
		var in farmers.CreateFarmerInput
		if err := httpx.DecodeJSON(t.Payload, &in); err != nil {
			return nil, false, err
		}
		in.ID = t.ClientTransactionID
		return s.farmers.Create(ctx, p, in, farmers.Meta{RequestID: requestID})
	case "farmer_update":
		// A correction the agent made in the field. Applying it twice is the
		// same as applying it once, so a resend needs no idempotency key.
		var in farmers.OfflineUpdateInput
		if err := httpx.DecodeJSON(t.Payload, &in); err != nil {
			return nil, false, err
		}
		record, err := s.farmers.Update(ctx, p, *in.FarmerID, in.UpdateFarmerInput, farmers.Meta{RequestID: requestID})
		return record, true, err
	case "transporter_registration":
		var in transport.CreateInput
		if err := httpx.DecodeJSON(t.Payload, &in); err != nil {
			return nil, false, err
		}
		in.ID = t.ClientTransactionID
		return s.transport.Create(ctx, p, in, transport.Meta{RequestID: requestID})
	case "transporter_update":
		var in transport.OfflineUpdateInput
		if err := httpx.DecodeJSON(t.Payload, &in); err != nil {
			return nil, false, err
		}
		record, err := s.transport.Update(ctx, p, *in.TransporterID, in.UpdateInput, transport.Meta{RequestID: requestID})
		return record, true, err
	case "transporter_payment":
		var in transport.OfflinePaymentInput
		if err := httpx.DecodeJSON(t.Payload, &in); err != nil {
			return nil, false, err
		}
		in.ID = t.ClientTransactionID
		in.PaidAt = t.DeviceRecordedAt
		return s.transport.PayTransporter(ctx, p, *in.TransporterID, in.PayTransporterInput, &device.ID,
			transport.Meta{RequestID: requestID})
	case "transport_pickup":
		var in transport.PickupInput
		if err := httpx.DecodeJSON(t.Payload, &in); err != nil {
			return nil, false, err
		}
		return s.transport.RecordPickup(ctx, p, in, *t.ClientTransactionID, *t.DeviceRecordedAt, &device.ID, transport.Meta{RequestID: requestID})
	case "coffee_delivery":
		var in collection.CreateInput
		if err := httpx.DecodeJSON(t.Payload, &in); err != nil {
			return nil, false, err
		}
		in.ID = t.ClientTransactionID
		in.RecordedAt = t.DeviceRecordedAt
		return s.collection.Create(ctx, p, in, collection.Source{Device: device}, collection.Meta{RequestID: requestID})
	case "farmer_payment":
		var in collection.PayFarmerInput
		if err := httpx.DecodeJSON(t.Payload, &in); err != nil {
			return nil, false, err
		}
		in.ID = t.ClientTransactionID
		in.PaidAt = t.DeviceRecordedAt
		return s.collection.PayFarmer(ctx, p, in, collection.Source{Device: device}, collection.Meta{RequestID: requestID})
	case "dispatch":
		var in transport.DispatchInput
		if err := httpx.DecodeJSON(t.Payload, &in); err != nil {
			return nil, false, err
		}
		return s.transport.CreateDispatch(ctx, p, in, *t.ClientTransactionID, *t.DeviceRecordedAt, &device.ID, transport.Meta{RequestID: requestID})
	case "dispatch_receipt":
		var in transport.DispatchReceiptInput
		if err := httpx.DecodeJSON(t.Payload, &in); err != nil {
			return nil, false, err
		}
		return s.transport.ReceiveDispatch(ctx, p, in, *t.ClientTransactionID, *t.DeviceRecordedAt, &device.ID, transport.Meta{RequestID: requestID})
	case "dispatch_arrival":
		var in transport.ArrivalInput
		if err := httpx.DecodeJSON(t.Payload, &in); err != nil {
			return nil, false, err
		}
		return s.transport.ReceiveArrival(ctx, p, in, *t.ClientTransactionID, *t.DeviceRecordedAt, &device.ID, transport.Meta{RequestID: requestID})
	}
	return nil, false, httpx.BadRequest("unknown_type", "Unknown transaction type "+t.Type+".")
}
