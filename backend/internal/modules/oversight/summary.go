package oversight

// Every cooperative a regulator oversees on one page, so it can see where to look first. Each line is
// the brief form of that cooperative's report for its latest season: the same warnings and the same
// figures, worked out by the same code, with the parts the page does not show left out.

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/money"
)

// summaryWorkers is how many cooperatives are read at once, at most. It is also held to half the
// database connections, so one regulator opening the page does not starve everybody else.
const summaryWorkers = 8

type SummaryRow struct {
	CooperativeID uuid.UUID `json:"cooperative_id"`
	Code          string    `json:"code"`
	Name          string    `json:"name"`
	District      *string   `json:"district"`
	// SeasonID and SeasonName are the latest season, which activity is counted in; null without one.
	SeasonID   *uuid.UUID `json:"season_id"`
	SeasonName *string    `json:"season_name"`
	Currency   string     `json:"currency"`
	Warnings   []Warning  `json:"warnings"`
	// Each figure is null where the report card it comes from is not open to the reader.
	BoughtKg      *string `json:"bought_kg"`
	FarmersOwed   *string `json:"farmers_owed"`
	WorkersOwed   *string `json:"workers_owed"`
	BuyersOverdue *string `json:"buyers_overdue"`
	Loans         *string `json:"loans"`
	Farmers       *int    `json:"farmers"`
}

// Summary lists the cooperatives with their warnings and main figures, those with the most to look
// into first.
func (s *Service) Summary(ctx context.Context, p *authz.Principal) ([]SummaryRow, error) {
	// This is where the reader and each grant are checked, once for all of them.
	coops, err := s.Cooperatives(ctx, p)
	if err != nil {
		return nil, err
	}
	own, err := s.ownMinimums(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]SummaryRow, len(coops))
	err = inParallel(ctx, len(coops), max(1, min(summaryWorkers, int(s.pool.Config().MaxConns)/2)),
		func(ctx context.Context, i int) (err error) {
			out[i], err = s.summaryRow(ctx, p, coops[i], own)
			return err
		})
	if err != nil {
		return nil, err
	}
	// Cooperatives arrive by name, which the stable sort keeps among equals.
	slices.SortStableFunc(out, func(a, b SummaryRow) int { return len(b.Warnings) - len(a.Warnings) })
	return out, nil
}

func (s *Service) summaryRow(ctx context.Context, p *authz.Principal, c Cooperative, own minimums) (SummaryRow, error) {
	row := SummaryRow{CooperativeID: c.ID, Code: c.Code, Name: c.Name, District: c.District}
	err := s.inCooperative(ctx, p, c.ID, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT id, name FROM coffee_sessions WHERE organization_id = $1 AND status <> 'draft'
			ORDER BY starts_on DESC, id DESC LIMIT 1`, c.ID).Scan(&row.SeasonID, &row.SeasonName)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		r, err := build(ctx, tx, reportRequest{p: p, coop: c.ID, scopes: c.Scopes, season: row.SeasonID, own: own, brief: true})
		if err != nil {
			return err
		}
		row.Currency, row.Warnings = r.Currency, r.Warnings
		if r.Coffee != nil {
			var total money.Grams
			for _, x := range r.Coffee {
				kg, err := money.ParseWeight(x.BoughtKg)
				if err != nil {
					return err
				}
				total += kg
			}
			kg := total.String()
			row.BoughtKg = &kg
		}
		if r.FarmerPayment != nil {
			row.FarmersOwed = &r.FarmerPayment.Owed
		}
		if r.Workers != nil {
			row.WorkersOwed = &r.Workers.Owed
		}
		if r.Buyers != nil {
			row.BuyersOverdue = &r.Buyers.Total.Overdue
		}
		if r.Finance != nil {
			row.Loans = &r.Finance.Loans
		}
		if r.Members != nil {
			row.Farmers = &r.Members.Total
		}
		return nil
	})
	return row, err
}

// inParallel runs do for 0 to n-1, no more than limit at a time. The first failure cancels the rest
// and is the one returned.
func inParallel(ctx context.Context, n, limit int, do func(context.Context, int) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		wg    sync.WaitGroup
		once  sync.Once
		first error
	)
	slots := make(chan struct{}, limit)
	for i := range n {
		slots <- struct{}{}
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			if err := do(ctx, i); err != nil {
				once.Do(func() { first = err; cancel() })
			}
		}()
	}
	wg.Wait()
	if first != nil {
		return first
	}
	return context.Cause(ctx)
}

func (h *Handler) summary(c *gin.Context) error {
	res, err := h.svc.Summary(c.Request.Context(), authz.From(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": res})
	return nil
}
