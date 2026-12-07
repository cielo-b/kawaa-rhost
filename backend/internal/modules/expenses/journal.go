package expenses

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/money"
)

// The journal: every entry the books hold, one after another, each with the accounts it debited and
// credited. It is the same record the cash book and the trial balance are made from, read without
// being summed: the place to answer "why does this account say that?". It only reads.

type JournalLine struct {
	AccountID   uuid.UUID `json:"account_id"`
	AccountCode string    `json:"account_code"`
	AccountName string    `json:"account_name"`
	Debit       string    `json:"debit"`
	Credit      string    `json:"credit"`
}

type JournalEntry struct {
	ID         uuid.UUID  `json:"id"`
	Date       string     `json:"date"`
	Memo       string     `json:"memo"`
	SourceType string     `json:"source_type"`
	SourceID   uuid.UUID  `json:"source_id"`
	FacilityID *uuid.UUID `json:"facility_id"`
	RecordedBy *string    `json:"recorded_by"`
	RecordedAt time.Time  `json:"recorded_at"`
	// ReversalOf is the entry this one cancels, and Reversed says a later entry has cancelled this one.
	ReversalOf *uuid.UUID    `json:"reversal_of"`
	Reversed   bool          `json:"reversed"`
	Amount     string        `json:"amount"`
	Lines      []JournalLine `json:"lines"`
}

type Journal struct {
	Items []JournalEntry `json:"items"`
	// Truncated says there were more entries than are shown; narrow the dates or the filters.
	Truncated bool `json:"truncated"`
}

type JournalFilter struct {
	From, To  time.Time
	AccountID *uuid.UUID
	Source    string
	Search    string
}

const journalLimit = 300

// Journal lists entries newest first. Only somebody who may see the books sees it.
func (s *Service) Journal(ctx context.Context, p *authz.Principal, f JournalFilter) (Journal, error) {
	if !p.Grants.HasOrgWide("ledger.view") {
		return Journal{}, denied()
	}
	out := Journal{Items: []JournalEntry{}}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		search := strings.TrimSpace(f.Search)
		rows, err := tx.Query(ctx,
			`SELECT e.id, to_char(e.entry_date, 'YYYY-MM-DD'), e.memo, e.source_type, e.source_id, e.facility_id, u.full_name, e.created_at,
			        e.reversal_of, EXISTS (SELECT 1 FROM ledger_entries r WHERE r.reversal_of = e.id),
			        COALESCE((SELECT sum(round(l.debit * 100)) FROM ledger_lines l WHERE l.entry_id = e.id), 0)::bigint
			   FROM ledger_entries e LEFT JOIN users u ON u.id = e.created_by
			  WHERE e.organization_id = $1 AND e.entry_date >= $2 AND e.entry_date < $3
			    AND ($4::uuid IS NULL OR EXISTS (SELECT 1 FROM ledger_lines x WHERE x.entry_id = e.id AND x.account_id = $4))
			    AND ($5 = '' OR e.source_type = $5)
			    AND ($6 = '' OR e.memo ILIKE '%' || $6 || '%')
			  ORDER BY e.entry_date DESC, e.created_at DESC, e.id DESC LIMIT $7`,
			p.OrgID, f.From, f.To, f.AccountID, f.Source, search, journalLimit+1)
		if err != nil {
			return err
		}
		index := map[uuid.UUID]int{}
		for rows.Next() {
			var e JournalEntry
			var cents int64
			if err := rows.Scan(&e.ID, &e.Date, &e.Memo, &e.SourceType, &e.SourceID, &e.FacilityID, &e.RecordedBy, &e.RecordedAt,
				&e.ReversalOf, &e.Reversed, &cents); err != nil {
				rows.Close()
				return err
			}
			e.Amount, e.Lines = money.Cents(cents).String(), []JournalLine{}
			index[e.ID] = len(out.Items)
			out.Items = append(out.Items, e)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(out.Items) > journalLimit {
			out.Truncated = true
			out.Items = out.Items[:journalLimit]
		}
		ids := make([]uuid.UUID, len(out.Items))
		for i, e := range out.Items {
			ids[i] = e.ID
		}
		lines, err := tx.Query(ctx,
			`SELECT l.entry_id, l.account_id, a.code, a.name, round(l.debit * 100)::bigint, round(l.credit * 100)::bigint
			   FROM ledger_lines l JOIN ledger_accounts a ON a.id = l.account_id
			  WHERE l.entry_id = ANY($1) ORDER BY l.entry_id, l.line_no`, ids)
		if err != nil {
			return err
		}
		defer lines.Close()
		for lines.Next() {
			var entry uuid.UUID
			var l JournalLine
			var d, c int64
			if err := lines.Scan(&entry, &l.AccountID, &l.AccountCode, &l.AccountName, &d, &c); err != nil {
				return err
			}
			l.Debit, l.Credit = money.Cents(d).String(), money.Cents(c).String()
			if i, ok := index[entry]; ok && i < len(out.Items) {
				out.Items[i].Lines = append(out.Items[i].Lines, l)
			}
		}
		return lines.Err()
	})
	return out, err
}
