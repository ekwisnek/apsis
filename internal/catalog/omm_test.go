package catalog

import (
	"encoding/json"
	"testing"
)

const valid = `{"OBJECT_NAME":"TEST","NORAD_CAT_ID":25544,"EPOCH":"2026-11-13T18:04:46.804800","MEAN_MOTION":15.5,"ECCENTRICITY":0.0004,"INCLINATION":51.6,"RA_OF_ASC_NODE":100,"ARG_OF_PERICENTER":30,"MEAN_ANOMALY":60,"BSTAR":0.0001,"MEAN_MOTION_DOT":0.00001,"MEAN_MOTION_DDOT":0}`

func TestNormalize(t *testing.T) {
	m, id, epoch, err := Normalize([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	if id != 25544 || epoch.Nanosecond() != 804800000 || m["EPOCH"] != "2026-11-13T18:04:46.8048Z" {
		t.Fatalf("unexpected normalized record: %v", m)
	}
	var strings map[string]any
	_ = json.Unmarshal([]byte(valid), &strings)
	strings["NORAD_CAT_ID"] = "25544"
	strings["MEAN_MOTION"] = "15.5"
	raw, _ := json.Marshal(strings)
	if _, _, _, err = Normalize(raw); err != nil {
		t.Fatal(err)
	}
}
func TestRejectInvalid(t *testing.T) {
	for _, tc := range []struct {
		key   string
		value any
	}{{"EPOCH", "bad"}, {"NORAD_CAT_ID", 2.5}, {"ECCENTRICITY", 1}, {"MEAN_MOTION", 0}, {"INCLINATION", 181}, {"REF_FRAME", "GCRF"}, {"MEAN_ELEMENT_THEORY", "KEPLER"}, {"OBJECT_NAME", 42}, {"BSTAR", nil}} {
		t.Run(tc.key, func(t *testing.T) {
			var m map[string]any
			_ = json.Unmarshal([]byte(valid), &m)
			m[tc.key] = tc.value
			raw, _ := json.Marshal(m)
			if _, _, _, err := Normalize(raw); err == nil {
				t.Fatal("expected invalid record")
			}
		})
	}
}

func TestUnnamedAnalyst(t *testing.T) {
	for _, name := range []any{nil, "", "  "} {
		var record map[string]any
		_ = json.Unmarshal([]byte(valid), &record)
		record["NORAD_CAT_ID"] = "123456789"
		record["OBJECT_NAME"] = name
		raw, _ := json.Marshal(record)
		normalized, id, _, err := Normalize(raw)
		if err != nil || id != 123456789 || normalized["OBJECT_NAME"] != "NORAD 123456789" {
			t.Fatalf("fallback: %v %v", normalized, err)
		}
		delete(record, "OBJECT_NAME")
		raw, _ = json.Marshal(record)
		if _, _, _, err = Normalize(raw); err != nil {
			t.Fatal(err)
		}
	}
}
