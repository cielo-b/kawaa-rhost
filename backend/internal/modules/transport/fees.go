package transport

import (
	"fmt"
	"sort"

	"kawaa/internal/platform/money"
)

// Calc is an approved transport rate in exact units, ready for fee calculation.
type Calc struct {
	Model         string // per_kg | per_sack | per_trip | per_kg_with_min
	Rate          money.Cents
	Minimum       money.Cents // per_kg_with_min only
	Payer         string      // cooperative | farmer | split
	FarmerShareBP int64       // split only, basis points (2500 = 25%)
	Currency      string
}

// CalcFromRate converts an API rate into exact units.
func CalcFromRate(r Rate) (Calc, error) {
	c := Calc{Model: r.Model, Payer: r.Payer, Currency: r.Currency}
	var err error
	if c.Rate, err = money.ParseAmount(r.Rate); err != nil {
		return c, fmt.Errorf("rate: %w", err)
	}
	if r.MinimumPerTrip != nil {
		if c.Minimum, err = money.ParseAmount(*r.MinimumPerTrip); err != nil {
			return c, fmt.Errorf("minimum_per_trip: %w", err)
		}
	}
	if r.FarmerSharePercent != nil {
		if c.FarmerShareBP, err = money.ParsePercent(*r.FarmerSharePercent); err != nil {
			return c, fmt.Errorf("farmer_share_percent: %w", err)
		}
	}
	return c, nil
}

// TripFee is the fee for one trip (one transporter handover at a site), from
// the total net weight and number of sacks delivered on that trip.
func TripFee(c Calc, total money.Grams, sacks int) money.Cents {
	switch c.Model {
	case "per_kg":
		return money.PerKg(c.Rate, total, c.Currency)
	case "per_sack":
		return money.Round(c.Rate*money.Cents(sacks), c.Currency)
	case "per_trip":
		return money.Round(c.Rate, c.Currency)
	case "per_kg_with_min":
		fee := money.PerKg(c.Rate, total, c.Currency)
		if min := money.Round(c.Minimum, c.Currency); fee < min {
			return min
		}
		return fee
	}
	return 0
}

// Split divides a fee between the farmer (deducted from their payment) and the
// cooperative (an expense), according to who pays.
func Split(c Calc, fee money.Cents) (farmer, cooperative money.Cents) {
	switch c.Payer {
	case "farmer":
		return fee, 0
	case "split":
		farmer = money.Percent(fee, c.FarmerShareBP, c.Currency)
		return farmer, fee - farmer
	default:
		return 0, fee
	}
}

// Allocate shares a trip's fee among the farmers on that trip in proportion to
// their weights. It works in the currency's smallest unit and gives leftover
// units to the largest remainders, so the shares always add up to fee exactly.
func Allocate(fee money.Cents, weights []money.Grams, currency string) []money.Cents {
	out := make([]money.Cents, len(weights))
	var total int64
	for _, w := range weights {
		total += int64(w)
	}
	if total == 0 || fee <= 0 {
		return out
	}
	unit := money.MinorUnit(currency)
	units := int64(fee / unit)
	type rem struct {
		i int
		r int64
	}
	rems := make([]rem, len(weights))
	var assigned int64
	for i, w := range weights {
		exact := units * int64(w)
		out[i] = money.Cents(exact/total) * unit
		assigned += exact / total
		rems[i] = rem{i, exact % total}
	}
	sort.SliceStable(rems, func(a, b int) bool { return rems[a].r > rems[b].r })
	for k := int64(0); k < units-assigned; k++ {
		out[rems[k].i] += unit
	}
	return out
}
