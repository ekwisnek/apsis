package catalog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
)

// Normalize accepts CelesTrak OMM JSON, including numeric fields encoded as strings.
// The original input is retained separately by the importer for provenance.
func Normalize(raw []byte) (map[string]any, int64, time.Time, error) {
	var m map[string]any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(&m); err != nil {
		return nil, 0, time.Time{}, err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return nil, 0, time.Time{}, fmt.Errorf("expected exactly one JSON object")
	}
	if m == nil {
		return nil, 0, time.Time{}, fmt.Errorf("expected an OMM object")
	}
	for _, key := range []string{"NORAD_CAT_ID", "MEAN_MOTION", "ECCENTRICITY", "INCLINATION", "RA_OF_ASC_NODE", "ARG_OF_PERICENTER", "MEAN_ANOMALY", "BSTAR", "MEAN_MOTION_DOT", "MEAN_MOTION_DDOT", "ELEMENT_SET_NO", "REV_AT_EPOCH", "EPHEMERIS_TYPE"} {
		value, ok := m[key]
		if !ok {
			if key == "ELEMENT_SET_NO" || key == "REV_AT_EPOCH" || key == "EPHEMERIS_TYPE" {
				continue
			}
			return nil, 0, time.Time{}, fmt.Errorf("missing %s", key)
		}
		n, err := strconv.ParseFloat(fmt.Sprint(value), 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return nil, 0, time.Time{}, fmt.Errorf("invalid %s", key)
		}
		m[key] = n
	}
	id := m["NORAD_CAT_ID"].(float64)
	if id <= 0 || id > 999999999 || math.Trunc(id) != id {
		return nil, 0, time.Time{}, fmt.Errorf("invalid NORAD_CAT_ID")
	}
	for key, bounds := range map[string][2]float64{"MEAN_MOTION": {0, 100}, "ECCENTRICITY": {0, 1}, "INCLINATION": {0, 180}, "RA_OF_ASC_NODE": {0, 360}, "ARG_OF_PERICENTER": {0, 360}, "MEAN_ANOMALY": {0, 360}} {
		n := m[key].(float64)
		if n < bounds[0] || n > bounds[1] || (key == "MEAN_MOTION" && n == 0) || (key == "ECCENTRICITY" && n == 1) {
			return nil, 0, time.Time{}, fmt.Errorf("out of range %s", key)
		}
	}
	for key, expected := range map[string]string{"CENTER_NAME": "EARTH", "REF_FRAME": "TEME", "TIME_SYSTEM": "UTC", "MEAN_ELEMENT_THEORY": "SGP4"} {
		if v, ok := m[key]; ok && v != expected {
			return nil, 0, time.Time{}, fmt.Errorf("unsupported %s: %v", key, v)
		}
	}
	epochText, _ := m["EPOCH"].(string)
	if !strings.HasSuffix(epochText, "Z") && !strings.ContainsAny(epochText[min(10, len(epochText)):], "+-") {
		epochText += "Z"
	}
	epoch, err := time.Parse(time.RFC3339Nano, epochText)
	if err != nil {
		return nil, 0, time.Time{}, fmt.Errorf("invalid EPOCH: %w", err)
	}
	m["EPOCH"] = epoch.UTC().Format(time.RFC3339Nano)
	if value := m["OBJECT_NAME"]; value != nil {
		name, ok := value.(string)
		if !ok {
			return nil, 0, time.Time{}, fmt.Errorf("invalid OBJECT_NAME")
		}
		if strings.TrimSpace(name) == "" {
			m["OBJECT_NAME"] = fmt.Sprintf("NORAD %d", int64(id))
		}
	} else {
		m["OBJECT_NAME"] = fmt.Sprintf("NORAD %d", int64(id))
	}
	return m, int64(id), epoch, nil
}
