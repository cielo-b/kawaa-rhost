// Package money does exact arithmetic on prices, amounts and weights.
//
// Amounts are int64 hundredths ("cents") of the currency unit and weights are
// int64 grams, so no floating point is ever involved. The API exchanges them as
// decimal strings ("600", "600.50", "62.375"). Totals are rounded half-up to
// the currency's precision: RWF has no minor unit, so RWF results are whole
// francs.
package money

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Cents is an amount in hundredths of the currency unit.
type Cents int64

// Grams is a weight in grams.
type Grams int64

var (
	amountPattern = regexp.MustCompile(`^\d{1,10}(\.\d{1,2})?$`)
	weightPattern = regexp.MustCompile(`^\d{1,7}(\.\d{1,3})?$`)
	// Currencies without minor units (ISO 4217 exponent 0) used in the region.
	zeroDecimal = map[string]bool{"RWF": true, "UGX": true, "BIF": true, "JPY": true}
)

// ParseAmount parses a non-negative decimal amount with up to 2 decimals.
func ParseAmount(s string) (Cents, error) {
	s = strings.TrimSpace(s)
	if !amountPattern.MatchString(s) {
		return 0, fmt.Errorf("must be a decimal string with up to 2 decimals, e.g. \"600\" or \"600.50\"")
	}
	whole, frac, _ := strings.Cut(s, ".")
	frac = (frac + "00")[:2]
	w, _ := strconv.ParseInt(whole, 10, 64)
	f, _ := strconv.ParseInt(frac, 10, 64)
	return Cents(w*100 + f), nil
}

// ParseWeight parses a non-negative weight in kg with up to 3 decimals.
func ParseWeight(s string) (Grams, error) {
	s = strings.TrimSpace(s)
	if !weightPattern.MatchString(s) {
		return 0, fmt.Errorf("must be a decimal string in kg with up to 3 decimals, e.g. \"62.5\"")
	}
	whole, frac, _ := strings.Cut(s, ".")
	frac = (frac + "000")[:3]
	w, _ := strconv.ParseInt(whole, 10, 64)
	f, _ := strconv.ParseInt(frac, 10, 64)
	return Grams(w*1000 + f), nil
}

// String formats an amount with 2 decimals ("600.00").
func (c Cents) String() string {
	sign := ""
	if c < 0 {
		sign, c = "-", -c
	}
	return fmt.Sprintf("%s%d.%02d", sign, c/100, c%100)
}

// Format renders an amount at the currency's precision ("600" for RWF).
func (c Cents) Format(currency string) string {
	if zeroDecimal[strings.ToUpper(currency)] {
		return strconv.FormatInt(int64(c)/100, 10)
	}
	return c.String()
}

// String formats a weight in kg with 3 decimals ("62.500").
func (g Grams) String() string { return fmt.Sprintf("%d.%03d", g/1000, g%1000) }

// divRoundHalfUp divides non-negative a by positive b, rounding half up.
func divRoundHalfUp(a, b int64) int64 { return (a + b/2) / b }

// MinorUnit is the smallest payable amount: 1 RWF (100 cents) or 0.01 USD.
func MinorUnit(currency string) Cents {
	if zeroDecimal[strings.ToUpper(currency)] {
		return 100
	}
	return 1
}

// Round rounds an amount half-up to the currency's precision.
func Round(c Cents, currency string) Cents {
	if zeroDecimal[strings.ToUpper(currency)] {
		return Cents(divRoundHalfUp(int64(c), 100) * 100)
	}
	return c
}

// PerKg returns rate x weight (rate is per kg), rounded to the currency.
func PerKg(rate Cents, w Grams, currency string) Cents {
	return Round(Cents(divRoundHalfUp(int64(rate)*int64(w), 1000)), currency)
}

// Percent returns pct% of c (pct in hundredths of a percent, e.g. 2500 = 25%),
// rounded to the currency.
func Percent(c Cents, pctBasisPoints int64, currency string) Cents {
	return Round(Cents(divRoundHalfUp(int64(c)*pctBasisPoints, 10000)), currency)
}

// ParsePercent parses "25" or "12.5" into basis points (2500, 1250).
func ParsePercent(s string) (int64, error) {
	c, err := ParseAmount(s)
	if err != nil {
		return 0, err
	}
	return int64(c), nil
}
