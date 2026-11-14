package catalog

import (
	"context"
	"github.com/jackc/pgx/v5/pgxpool"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const socratesFixture = "NORAD_CAT_ID_1,OBJECT_NAME_1,DSE_1,NORAD_CAT_ID_2,OBJECT_NAME_2,DSE_2,TCA,TCA_RANGE,TCA_RELATIVE_SPEED,MAX_PROB,DILUTION\n25544,ISS,1.5,900,TEST,2.5,2026-11-16 06:37:53.845,0.011,7.176,1.000E+00,0.000\n"

func TestAnalysisParsers(t *testing.T) {
	tests := []struct{ kind, raw string }{{"socrates", socratesFixture}, {"noaa-kp", `[{"time_tag":"2026-11-14T00:00:00","Kp":3.33}]`}, {"noaa-f107", `[{"time_tag":"2026-11-14T00:00:00Z","flux":120.5}]`}, {"cdm", `[{"primary_id":25544,"secondary_id":900,"tca":"2026-11-14T00:00:00-04:00","miss_distance_km":0.25,"collision_probability":0.00001}]`}}
	for _, test := range tests {
		count := 0
		err := readAnalysis(strings.NewReader(test.raw), test.kind, func(row map[string]any) error {
			count++
			if test.kind == "socrates" {
				if row["maximum_probability"] != float64(1) || row["collision_probability"] != nil || row["miss_distance_km"] != 0.011 || row["tca"] != "2026-11-16T06:37:53.845Z" {
					t.Fatalf("units/probability semantics: %+v", row)
				}
			}
			return nil
		})
		if err != nil || count != 1 {
			t.Fatalf("%s: %v %d", test.kind, err, count)
		}
	}
	for _, raw := range []string{strings.Replace(socratesFixture, "1.000E+00", "1.100E+00", 1), strings.Replace(socratesFixture, "0.011", "NaN", 1), "<html>error</html>"} {
		if err := readAnalysis(strings.NewReader(raw), "socrates", func(map[string]any) error { return nil }); err == nil {
			t.Fatal("accepted invalid SOCRATES data")
		}
	}
	if err := readAnalysis(strings.NewReader(`[{"time_tag":"2026-11-14T00:00:00","Kp":10}]`), "noaa-kp", func(map[string]any) error { return nil }); err == nil {
		t.Fatal("accepted invalid Kp")
	}
}
func TestAnalysisSnapshotIntegration(t *testing.T) {
	url := os.Getenv("APSIS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("APSIS_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	db, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, "TRUNCATE enrichment_imports CASCADE"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "socrates.csv")
	if err = os.WriteFile(path, []byte(socratesFixture), 0600); err != nil {
		t.Fatal(err)
	}
	result, err := ImportAnalysis(ctx, db, path, "socrates", "test-source", time.Now())
	if err != nil || result.Records != 1 {
		t.Fatalf("import: %+v %v", result, err)
	}
	again, err := ImportAnalysis(ctx, db, path, "socrates", "test-source", time.Now())
	if err != nil || !again.Duplicate || again.ID != result.ID {
		t.Fatalf("duplicate: %+v %v", again, err)
	}
	data, err := AnalysisSources(ctx, db, "conjunctions", 25544)
	if err != nil || len(data) != 1 {
		t.Fatalf("source data: %+v %v", data, err)
	}
	if len(data[0]["sha256"].(string)) != 64 || data[0]["returned_count"] != 1 {
		t.Fatalf("missing provenance: %+v", data)
	}
	if err = os.WriteFile(path, []byte(socratesFixture+"bad,row\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = ImportAnalysis(ctx, db, path, "socrates", "test-source", time.Now()); err == nil {
		t.Fatal("expected atomic rejection")
	}
	var count int
	if err = db.QueryRow(ctx, "SELECT count(*) FROM enrichment_imports WHERE kind='socrates'").Scan(&count); err != nil || count != 1 {
		t.Fatalf("partial import: %d %v", count, err)
	}
	if err = Migrate(ctx, db); err != nil {
		t.Fatalf("migration with retained analysis kinds: %v", err)
	}
}
