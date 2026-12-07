package transport

import (
	"testing"

	"kawaa/internal/platform/money"
)

func TestTripFee(t *testing.T) {
	kg := func(s string) money.Grams { g, _ := money.ParseWeight(s); return g }
	rwf := func(c money.Cents) string { return c.Format("RWF") }

	perKg := Calc{Model: "per_kg", Rate: 1500, Currency: "RWF"}    // 15 RWF/kg
	if got := rwf(TripFee(perKg, kg("120.5"), 3)); got != "1808" { // 1807.5 -> 1808
		t.Fatalf("per_kg: %s", got)
	}
	perSack := Calc{Model: "per_sack", Rate: 50000, Currency: "RWF"} // 500 RWF/sack
	if got := rwf(TripFee(perSack, kg("120"), 3)); got != "1500" {
		t.Fatalf("per_sack: %s", got)
	}
	perTrip := Calc{Model: "per_trip", Rate: 200000, Currency: "RWF"}
	if got := rwf(TripFee(perTrip, kg("5"), 1)); got != "2000" {
		t.Fatalf("per_trip: %s", got)
	}
	withMin := Calc{Model: "per_kg_with_min", Rate: 1500, Minimum: 50000, Currency: "RWF"}
	if got := rwf(TripFee(withMin, kg("10"), 1)); got != "500" { // 150 < minimum 500
		t.Fatalf("minimum applies: %s", got)
	}
	if got := rwf(TripFee(withMin, kg("100"), 2)); got != "1500" {
		t.Fatalf("above minimum: %s", got)
	}
}

func TestSplit(t *testing.T) {
	fee := money.Cents(100100) // 1,001 RWF
	if f, c := Split(Calc{Payer: "cooperative", Currency: "RWF"}, fee); f != 0 || c != fee {
		t.Fatal("cooperative pays all")
	}
	if f, c := Split(Calc{Payer: "farmer", Currency: "RWF"}, fee); f != fee || c != 0 {
		t.Fatal("farmer pays all")
	}
	f, c := Split(Calc{Payer: "split", FarmerShareBP: 2500, Currency: "RWF"}, fee)
	if f.Format("RWF") != "250" || c.Format("RWF") != "751" || f+c != fee {
		t.Fatalf("25%% split: farmer %s coop %s", f.Format("RWF"), c.Format("RWF"))
	}
}

func TestAllocateSumsExactly(t *testing.T) {
	// 1,000 RWF over three farmers of 1, 1 and 1 kg: 334 + 333 + 333.
	got := Allocate(100000, []money.Grams{1000, 1000, 1000}, "RWF")
	var sum money.Cents
	for _, g := range got {
		sum += g
		if g%100 != 0 {
			t.Fatalf("RWF shares must be whole francs: %v", got)
		}
	}
	if sum != 100000 {
		t.Fatalf("shares must add up to the fee: %v", got)
	}
	// Proportional: 30 kg and 10 kg share 1,000 RWF as 750 / 250.
	got = Allocate(100000, []money.Grams{30000, 10000}, "RWF")
	if got[0].Format("RWF") != "750" || got[1].Format("RWF") != "250" {
		t.Fatalf("proportional: %v", got)
	}
	if got := Allocate(100000, []money.Grams{0, 0}, "RWF"); got[0] != 0 || got[1] != 0 {
		t.Fatal("zero weight gets nothing")
	}
}
