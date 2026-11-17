package locations

import (
	"math"
	"testing"
)

func ptr(n float64) *float64 { return &n }
func TestGeometryValidation(t *testing.T) {
	valid := []Document{
		{Name: "Zero", Kind: "place", Latitude: ptr(0), Longitude: ptr(0)},
		{Name: "Site", Kind: "place", Latitude: ptr(-90), Longitude: ptr(180), Elevation: 9000},
		{Name: "Dateline", Kind: "region", Polygon: [][]float64{{179, -5}, {-179, -5}, {-179, 5}, {179, 5}}},
		{Name: "Closed", Kind: "region", Polygon: [][]float64{{0, 0}, {2, 0}, {2, 2}, {0, 0}}},
	}
	for _, d := range valid {
		if err := Validate(&d); err != nil {
			t.Fatal(d, err)
		}
		if d.Kind == "region" && len(d.Polygon) < 4 {
			t.Fatal("unclosed region")
		}
	}
	invalid := []Document{
		{Name: "", Kind: "place", Latitude: ptr(0), Longitude: ptr(0)},
		{Name: "Bad", Kind: "place", Latitude: ptr(91), Longitude: ptr(0)},
		{Name: "Bad", Kind: "place", Latitude: ptr(0)},
		{Name: "Bad", Kind: "place", Latitude: ptr(math.NaN()), Longitude: ptr(0)},
		{Name: "Bad", Kind: "place", Latitude: ptr(0), Longitude: ptr(0), Elevation: math.Inf(1)},
		{Name: "Bad", Kind: "place", Latitude: ptr(0), Longitude: ptr(0), Polygon: [][]float64{{0, 0}, {1, 0}, {1, 1}}},
		{Name: "Bad", Kind: "region", Latitude: ptr(0), Polygon: [][]float64{{0, 0}, {1, 0}, {1, 1}}},
		{Name: "Bad", Kind: "region", Polygon: [][]float64{{0, 0}, {1, 1}, {2, 2}}},
		{Name: "Bad", Kind: "region", Polygon: [][]float64{{0, 0}, {2, 2}, {0, 2}, {2, 0}}},
		{Name: "Bad", Kind: "region", Polygon: [][]float64{{0, 0}, {2, 0}, {1, 1}, {2, 2}, {0, 2}, {1, 1}}},
		{Name: "Bad", Kind: "region", Polygon: [][]float64{{0, 0}, {0, 0}, {2, 1}}},
		{Name: "Bad", Kind: "region", Polygon: [][]float64{{0, 0}, {120, 0}, {-120, 10}}},
		{Name: "Bad", Kind: "region", Polygon: [][]float64{{0, 0}, {2, 0}, {2, 91}}},
		{Name: "Bad", Kind: "region", Polygon: [][]float64{{0, 0, 1}, {2, 0}, {2, 2}}},
		{Name: "Bad\x00", Kind: "place", Latitude: ptr(0), Longitude: ptr(0)},
	}
	for i, d := range invalid {
		if err := Validate(&d); err == nil {
			t.Fatalf("accepted invalid geometry %d", i)
		}
	}
}
