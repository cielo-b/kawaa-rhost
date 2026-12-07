package farmers

import "testing"

func TestNormalizeName(t *testing.T) {
	cases := map[string]string{
		"Uwimana Marie":           "marie uwimana",
		"  MARIE   uwimana ":      "marie uwimana",
		"Marie-Claire Uwimana":    "claire marie uwimana",
		"Habimana J. Bosco":       "bosco habimana j",
		"Nshimiyimana  Jean-Paul": "jean nshimiyimana paul",
	}
	for in, want := range cases {
		if got := NormalizeName(in); got != want {
			t.Errorf("NormalizeName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFarmerNumberAndNationalID(t *testing.T) {
	if got := formatFarmerNumber(42); got != "F000042" {
		t.Fatalf("got %s", got)
	}
	if got := formatFarmerNumber(12345678); got != "F12345678" {
		t.Fatalf("got %s", got)
	}
	if got := normalizeNationalID("1 1990 8 0012345 6 78"); got != "1199080012345678" {
		t.Fatalf("got %s", got)
	}
}

func TestEUDRStatus(t *testing.T) {
	small, big := "1.5", "4.0000"
	if s := eudrStatus(Farm{AreaHectares: &small}); s != "location_required" {
		t.Fatalf("small plot without location: %s", s)
	}
	if s := eudrStatus(Farm{AreaHectares: &big}); s != "polygon_required" {
		t.Fatalf("4 ha plot without boundary: %s", s)
	}
	if s := eudrStatus(Farm{AreaHectares: &big, Boundary: []byte(`{}`)}); s != "ok" {
		t.Fatalf("plot with boundary: %s", s)
	}
}
