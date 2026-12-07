package transport

import "kawaa/internal/platform/money"

// WeightLimit is the difference a cooperative allows between two weighings of
// the same coffee: a percentage of the first, kept between an optional floor
// and ceiling in grams.
type WeightLimit struct {
	PercentBP int64 // hundredths of a percent
	Min, Max  *money.Grams
}

// Allowed is the largest difference, either way, that is not flagged.
func (l WeightLimit) Allowed(sent money.Grams) money.Grams {
	allowed := money.Grams(int64(sent) * l.PercentBP / 10000)
	if l.Min != nil && allowed < *l.Min {
		allowed = *l.Min
	}
	if l.Max != nil && allowed > *l.Max {
		allowed = *l.Max
	}
	return allowed
}

// parseWeightLimit reads the three columns of organizations.
func parseWeightLimit(percent string, minKg, maxKg *string) (WeightLimit, error) {
	bp, err := money.ParsePercent(percent)
	if err != nil {
		return WeightLimit{}, err
	}
	limit := WeightLimit{PercentBP: bp}
	for _, v := range []struct {
		text *string
		into **money.Grams
	}{{minKg, &limit.Min}, {maxKg, &limit.Max}} {
		if v.text == nil {
			continue
		}
		g, err := money.ParseWeight(*v.text)
		if err != nil {
			return WeightLimit{}, err
		}
		*v.into = &g
	}
	return limit, nil
}
