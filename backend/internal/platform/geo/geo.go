// Package geo holds coordinate types and GeoJSON validation. Coordinates are
// WGS84. Plain columns and GeoJSON are used instead of PostGIS; spatial queries
// can be added later with PostGIS without changing the API.
package geo

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Point is a WGS84 coordinate as sent and returned by the API.
type Point struct {
	Lat float64 `json:"lat" binding:"gte=-90,lte=90"`
	Lng float64 `json:"lng" binding:"gte=-180,lte=180"`
}

// UnmarshalJSON requires both coordinates.
//
// Without this, a body carrying only one of them decodes the other as its zero
// value and the record is stored at longitude 0 — in the Gulf of Guinea — which
// looks like a real position and cannot be told from one later. Latitude and
// longitude 0 are themselves valid, so presence is checked with pointers rather
// than by testing for zero.
func (p *Point) UnmarshalJSON(data []byte) error {
	var raw struct {
		Lat *float64 `json:"lat"`
		Lng *float64 `json:"lng"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return errors.New("location must be an object with lat and lng")
	}
	if raw.Lat == nil || raw.Lng == nil {
		return errors.New("location needs both lat and lng")
	}
	p.Lat, p.Lng = *raw.Lat, *raw.Lng
	return nil
}

// MaxBoundaryPositions caps the size of a stored boundary.
const MaxBoundaryPositions = 5000

// ValidateBoundary checks a GeoJSON Polygon or MultiPolygon geometry
// (positions are [lng, lat], as GeoJSON requires). It is used for farm plot
// boundaries, which EUDR requires for plots of 4 ha and above.
func ValidateBoundary(raw json.RawMessage) error {
	var g struct {
		Type        string          `json:"type"`
		Coordinates json.RawMessage `json:"coordinates"`
	}
	if err := json.Unmarshal(raw, &g); err != nil || g.Type == "" {
		return errors.New("must be a GeoJSON geometry object with type and coordinates")
	}
	count := 0
	switch g.Type {
	case "Polygon":
		var poly [][][]float64
		if err := json.Unmarshal(g.Coordinates, &poly); err != nil {
			return errors.New("polygon coordinates must be [[[lng, lat], ...]]")
		}
		return validatePolygon(poly, &count)
	case "MultiPolygon":
		var multi [][][][]float64
		if err := json.Unmarshal(g.Coordinates, &multi); err != nil {
			return errors.New("multipolygon coordinates must be [[[[lng, lat], ...]]]")
		}
		if len(multi) == 0 {
			return errors.New("multipolygon has no polygons")
		}
		for _, poly := range multi {
			if err := validatePolygon(poly, &count); err != nil {
				return err
			}
		}
		return nil
	default:
		return errors.New(`type must be "Polygon" or "MultiPolygon"`)
	}
}

func validatePolygon(rings [][][]float64, count *int) error {
	if len(rings) == 0 {
		return errors.New("polygon has no rings")
	}
	for i, ring := range rings {
		if len(ring) < 4 {
			return fmt.Errorf("ring %d needs at least 4 positions", i)
		}
		for _, pos := range ring {
			if len(pos) < 2 {
				return errors.New("each position must be [lng, lat]")
			}
			if pos[0] < -180 || pos[0] > 180 || pos[1] < -90 || pos[1] > 90 {
				return errors.New("position out of range (expected [lng, lat] in WGS84)")
			}
		}
		*count += len(ring)
		if *count > MaxBoundaryPositions {
			return fmt.Errorf("boundary has more than %d positions", MaxBoundaryPositions)
		}
		first, last := ring[0], ring[len(ring)-1]
		if first[0] != last[0] || first[1] != last[1] {
			return fmt.Errorf("ring %d is not closed (first and last positions must be equal)", i)
		}
	}
	return nil
}
