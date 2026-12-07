package collection

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/ledger"
	"kawaa/internal/platform/money"
)

// What a delivery does to the cooperative's books. The coffee is bought, so stock goes up; the other
// side is whoever is out of pocket for it: the cooperative's cash the agent was holding, the agent's
// own money (which the cooperative owes back), or the farmer, still waiting to be paid. A reversed
// delivery undoes the entry with a mirror, so both stay on the books.

func day(t time.Time) time.Time { return t.UTC().Truncate(24 * time.Hour) }

// paidBy is the account that was drawn on when the farmer was paid in cash: the float the agent held,
// or the agent's own money.
func paidBy(cashSource string) string {
	if cashSource == "agent_own" {
		return ledger.OwedAgents
	}
	return ledger.AgentFloat
}

// postDelivery records a delivery that counts: not a late one still waiting for a decision.
func postDelivery(ctx context.Context, tx pgx.Tx, p *authz.Principal, d *Delivery) error {
	total, err := money.ParseAmount(d.TotalAmount)
	if err != nil {
		return err
	}
	credit := ledger.OwedFarmers
	if d.CashPaidAtDelivery && d.CashSource != nil {
		credit = paidBy(*d.CashSource)
	}
	_, err = ledger.PostKeys(ctx, tx, ledger.Entry{OrgID: p.OrgID, FacilityID: d.FacilityID, SessionID: d.SessionID, Date: day(d.DeviceRecordedAt),
		Memo: "Coffee bought: " + d.ReceiptNumber, SourceType: "delivery", SourceID: d.ID, ActorID: p.UserID},
		ledger.CoffeeStock, credit, total)
	return err
}

// postFarmerPayment records cash paid to a farmer for a delivery that had not been paid at the scale:
// it clears what the farmer was owed, out of the agent's float or the agent's own money.
func postFarmerPayment(ctx context.Context, tx pgx.Tx, p *authz.Principal, id, facility uuid.UUID, amount money.Cents, cashSource string, at time.Time) error {
	_, err := ledger.PostKeys(ctx, tx, ledger.Entry{OrgID: p.OrgID, FacilityID: facility, Date: day(at),
		Memo: "Farmer paid in cash", SourceType: "farmer_cash_payment", SourceID: id, ActorID: p.UserID},
		ledger.OwedFarmers, paidBy(cashSource), amount)
	return err
}

// postCommission records what an agent earned on a delivery: a cost of buying, owed to the agent.
func postCommission(ctx context.Context, tx pgx.Tx, orgID, facility, session, commission uuid.UUID, amount money.Cents) error {
	_, err := ledger.PostKeys(ctx, tx, ledger.Entry{OrgID: orgID, FacilityID: facility, SessionID: session, Date: day(time.Now()),
		Memo: "Agent commission earned", SourceType: "agent_commission", SourceID: commission},
		ledger.Commission, ledger.OwedAgents, amount)
	return err
}
