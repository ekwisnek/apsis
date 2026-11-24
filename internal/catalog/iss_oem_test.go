package catalog

import (
	"strings"
	"testing"
	"time"
)

func TestISSOEMParser(t *testing.T) {
	const file = `<?xml version="1.0"?>
<ndm><oem version="2.0"><header><CREATION_DATE>2026-324T18:19:10.319Z</CREATION_DATE></header><body><segment>
<metadata><OBJECT_ID>1998-067-A</OBJECT_ID><CENTER_NAME>EARTH</CENTER_NAME><REF_FRAME>EME2000</REF_FRAME>
<TIME_SYSTEM>UTC</TIME_SYSTEM><START_TIME>2026-324T12:00:00.000Z</START_TIME><STOP_TIME>2026-324T12:04:00.000Z</STOP_TIME></metadata>
<data><stateVector><EPOCH>2026-324T12:00:00.000Z</EPOCH>
<X units="km">6800</X><Y units="km">0</Y><Z units="km">0</Z>
<X_DOT units="km/s">0</X_DOT><Y_DOT units="km/s">7.6</Y_DOT><Z_DOT units="km/s">0</Z_DOT></stateVector>
<stateVector><EPOCH>2026-324T12:04:00.000Z</EPOCH>
<X units="km">6550</X><Y units="km">1800</Y><Z units="km">0</Z>
<X_DOT units="km/s">-2</X_DOT><Y_DOT units="km/s">7.3</Y_DOT><Z_DOT units="km/s">0</Z_DOT></stateVector>
</data></segment></body></oem></ndm>`
	var rows []map[string]any
	if err := readAnalysis(strings.NewReader(file), issOEMKind, func(row map[string]any) error {
		rows = append(rows, row)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0]["epoch"].(time.Time).Format(time.RFC3339) != "2026-11-20T12:00:00Z" ||
		rows[0]["position_km"] != [3]float64{6800, 0, 0} || rows[0]["velocity_km_s"] != [3]float64{0, 7.6, 0} {
		t.Fatalf("unexpected ISS OEM rows: %#v", rows)
	}
	for name, damaged := range map[string]string{
		"frame":          strings.Replace(file, "EME2000", "TEME", 1),
		"units":          strings.Replace(file, `units="km"`, `units="m"`, 1),
		"object":         strings.Replace(file, "1998-067-A", "1998-067-B", 1),
		"duplicate time": strings.Replace(file, "<EPOCH>2026-324T12:04", "<EPOCH>2026-324T12:00", 1),
		"trailing XML":   file + "<ndm/>",
	} {
		t.Run(name, func(t *testing.T) {
			if err := readISSOEM(strings.NewReader(damaged), func(map[string]any) error { return nil }); err == nil {
				t.Fatal("accepted invalid OEM")
			}
		})
	}
}
