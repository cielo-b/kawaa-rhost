package transport

import (
	"testing"

	"kawaa/internal/platform/money"
)

func TestWeightLimit(t *testing.T) {
	g := func(v money.Grams) *money.Grams { return &v }
	onePercent := WeightLimit{PercentBP: 100}
	bounded := WeightLimit{PercentBP: 100, Min: g(500), Max: g(10_000)}
	for _, c := range []struct {
		name  string
		limit WeightLimit
		sent  money.Grams
		want  money.Grams
	}{
		{"percentage alone", onePercent, 80_000, 800},
		{"small load: at least the floor", bounded, 20_000, 500},
		{"between the two", bounded, 640_000, 6_400},
		{"big load: at most the ceiling", bounded, 3_000_000, 10_000},
		{"a ceiling alone", WeightLimit{PercentBP: 100, Max: g(1_000)}, 640_000, 1_000},
		{"nothing allowed", WeightLimit{}, 80_000, 0},
	} {
		if got := c.limit.Allowed(c.sent); got != c.want {
			t.Errorf("%s: allowed %d g, want %d", c.name, got, c.want)
		}
	}
	// Either way: losing or gaining more than allowed is flagged, exactly the
	// limit is not.
	for delivered, flagged := range map[money.Grams]bool{79_200: false, 79_199: true, 80_800: false, 80_801: true} {
		if v := CompareWeights(80_000, delivered, onePercent); v.Flagged != flagged || v.Allowed != 800 {
			t.Errorf("80 kg weighed as %d g: flagged %v (allowed %d), want %v", delivered, v.Flagged, v.Allowed, flagged)
		}
	}
}
