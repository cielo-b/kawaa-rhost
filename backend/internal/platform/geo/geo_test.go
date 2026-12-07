package geo

import "testing"

func TestValidateBoundary(t *testing.T) {
	ok := []string{
		`{"type":"Polygon","coordinates":[[[29.59,-1.43],[29.60,-1.43],[29.60,-1.44],[29.59,-1.43]]]}`,
		`{"type":"MultiPolygon","coordinates":[[[[29.59,-1.43],[29.60,-1.43],[29.60,-1.44],[29.59,-1.43]]]]}`,
	}
	for _, s := range ok {
		if err := ValidateBoundary([]byte(s)); err != nil {
			t.Errorf("expected valid: %s: %v", s, err)
		}
	}
	bad := []string{
		`{"type":"Point","coordinates":[29.59,-1.43]}`,
		`{"type":"Polygon","coordinates":[[[29.59,-1.43],[29.60,-1.43],[29.60,-1.44],[29.61,-1.45]]]}`,   // not closed
		`{"type":"Polygon","coordinates":[[[29.59,-1.43],[29.60,-1.43],[29.59,-1.43]]]}`,                 // too few
		`{"type":"Polygon","coordinates":[[[-1.43,229.59],[29.60,-1.43],[29.60,-1.44],[-1.43,229.59]]]}`, // out of range
		`{"type":"Polygon","coordinates":"nope"}`,
		`[]`,
	}
	for _, s := range bad {
		if err := ValidateBoundary([]byte(s)); err == nil {
			t.Errorf("expected invalid: %s", s)
		}
	}
}
