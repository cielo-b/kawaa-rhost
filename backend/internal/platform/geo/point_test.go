package geo_test

import (
	"encoding/json"
	"testing"

	"kawaa/internal/platform/geo"
)

func TestPointRequiresBothCoordinates(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		body string
		ok   bool
		lat  float64
		lng  float64
	}{
		{name: "both given", body: `{"lat":-1.4985,"lng":29.5962}`, ok: true, lat: -1.4985, lng: 29.5962},
		// Zero is a real coordinate, so it must survive the presence check.
		{name: "zero is a position", body: `{"lat":0,"lng":0}`, ok: true},
		{name: "longitude missing", body: `{"lat":-1.4985}`},
		{name: "latitude missing", body: `{"lng":29.5962}`},
		{name: "empty object", body: `{}`},
		{name: "null coordinate", body: `{"lat":-1.4985,"lng":null}`},
		{name: "not an object", body: `[-1.4985,29.5962]`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var p geo.Point
			err := json.Unmarshal([]byte(c.body), &p)
			if c.ok {
				if err != nil {
					t.Fatalf("expected %s to decode, got %v", c.body, err)
				}
				if p.Lat != c.lat || p.Lng != c.lng {
					t.Fatalf("got %v, want {%v %v}", p, c.lat, c.lng)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected %s to be refused, got %v", c.body, p)
			}
		})
	}
}
