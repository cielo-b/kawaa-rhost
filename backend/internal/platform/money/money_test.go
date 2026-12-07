package money

import "testing"

func TestParseAndFormat(t *testing.T) {
	c, err := ParseAmount("600.5")
	if err != nil || c != 60050 || c.String() != "600.50" {
		t.Fatalf("got %v %v", c, err)
	}
	if c.Format("RWF") != "600" || c.Format("USD") != "600.50" {
		t.Fatalf("format: %s %s", c.Format("RWF"), c.Format("USD"))
	}
	for _, bad := range []string{"-1", "1.234", "abc", "", "1e5"} {
		if _, err := ParseAmount(bad); err == nil {
			t.Errorf("ParseAmount(%q) should fail", bad)
		}
	}
	g, err := ParseWeight("62.375")
	if err != nil || g != 62375 || g.String() != "62.375" {
		t.Fatalf("weight: %v %v", g, err)
	}
	if _, err := ParseWeight("1.2345"); err == nil {
		t.Fatal("4 decimals must fail")
	}
}

func TestPerKgRounding(t *testing.T) {
	// 62.375 kg x 600 RWF = 37,425 RWF exactly.
	if got := PerKg(60000, 62375, "RWF"); got != 3742500 {
		t.Fatalf("got %s", got)
	}
	// 0.333 kg x 15 RWF = 4.995 -> 5 RWF (half-up to whole francs).
	if got := PerKg(1500, 333, "RWF"); got.Format("RWF") != "5" {
		t.Fatalf("got %s", got.Format("RWF"))
	}
	// Same in USD keeps cents: 0.333 x 15.00 = 4.995 -> 5.00 (cents half-up: 499.5 -> 500).
	if got := PerKg(1500, 333, "USD"); got.String() != "5.00" {
		t.Fatalf("got %s", got)
	}
	// 12.5% of 1,001 RWF = 125.125 -> 125 RWF.
	if got := Percent(100100, 1250, "RWF"); got.Format("RWF") != "125" {
		t.Fatalf("got %s", got.Format("RWF"))
	}
}
