package catalog

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func satNOGSFixture(t *testing.T, kind string) string {
	t.Helper()
	raw, e := os.ReadFile("testdata/" + kind + ".json")
	if e != nil {
		t.Fatal(e)
	}
	return string(raw)
}
func TestSatNOGSNormalization(t *testing.T) {
	for _, kind := range []string{"satnogs-satellites", "satnogs-transmitters"} {
		rows := []map[string]any{}
		if e := readAnalysis(strings.NewReader(satNOGSFixture(t, kind)), kind, func(row map[string]any) error { rows = append(rows, row); return nil }); e != nil {
			t.Fatal(e)
		}
		if len(rows) != 3 || rows[0]["original"] == nil || rows[0]["attribution"].(DataAttribution).LicenseID != "CC-BY-SA-4.0" {
			t.Fatal("source/license metadata lost")
		}
		if rows[1]["norad_cat_id"] != nil || rows[1]["norad_follow_id"] != float64(25544) {
			t.Fatal("follow ID inferred as identity")
		}
		if rows[0]["citation"] == nil || rows[0]["updated"] != "2026-11-13T00:00:00Z" {
			t.Fatal("citation/timestamp lost")
		}
		if e := readAnalysis(strings.NewReader("[]"), kind, func(map[string]any) error { return nil }); e != nil {
			t.Fatal(e)
		}
	}
	satellite := satNOGSFixture(t, "satnogs-satellites")
	transmitter := satNOGSFixture(t, "satnogs-transmitters")
	for _, test := range []struct{ kind, raw string }{
		{"satnogs-satellites", "null"}, {"satnogs-satellites", `{"results":[],"next":"https://example.invalid/page2"}`},
		{"satnogs-satellites", satellite + "{}"}, {"satnogs-satellites", strings.Replace(satellite, "25544", "25544.5", 1)},
		{"satnogs-satellites", strings.Replace(satellite, "TEST-0000-0000-0000-0001", "bad/path", 1)},
		{"satnogs-satellites", strings.Replace(satellite, "TEST-0000-0000-0000-0002", "TEST-0000-0000-0000-0001", 1)},
		{"satnogs-transmitters", strings.Replace(transmitter, "145825000", "40000000001", 1)},
		{"satnogs-transmitters", strings.Replace(transmitter, `"unconfirmed":false`, `"unconfirmed":"false"`, 1)},
		{"satnogs-transmitters", strings.Replace(transmitter, `"downlink_high":145825000`, `"downlink_high":100`, 1)},
	} {
		if e := readAnalysis(strings.NewReader(test.raw), test.kind, func(map[string]any) error { return nil }); e == nil {
			t.Fatalf("invalid %s accepted", test.kind)
		}
	}
}

func TestSatNOGSDatasetIntegration(t *testing.T) {
	connection := os.Getenv("APSIS_TEST_DATABASE_URL")
	if connection == "" {
		t.Skip("APSIS_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	db, e := pgxpool.New(ctx, connection)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if e = Migrate(ctx, db); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec(ctx, "TRUNCATE imports,elements,objects,enrichment_imports RESTART IDENTITY CASCADE"); e != nil {
		t.Fatal(e)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "source.json")
	if e = os.WriteFile(path, []byte(valid+"\n"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = Import(ctx, db, path, "baseline-gp"); e != nil {
		t.Fatal(e)
	}
	save := func(kind, raw string) ImportResult {
		t.Helper()
		if e = os.WriteFile(path, []byte(raw), 0600); e != nil {
			t.Fatal(e)
		}
		r, e := ImportSnapshot(ctx, db, path, kind, kind, time.Now())
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	for _, kind := range []string{"satnogs-satellites", "satnogs-transmitters"} {
		raw := satNOGSFixture(t, kind)
		first := save(kind, raw)
		repeat := save(kind, raw)
		if !repeat.Duplicate || repeat.ID != first.ID {
			t.Fatal("duplicate import")
		}
	}
	data, e := SatNOGSObject(ctx, db, 25544)
	if e != nil {
		t.Fatal(e)
	}
	if len(data["satellites"].([]map[string]any)) != 1 || len(data["transmitters"].([]map[string]any)) != 2 || data["identity_conflicts"] != 1 {
		t.Fatalf("identity matching: %+v", data)
	}
	for _, record := range data["transmitters"].([]map[string]any) {
		if record["description"] == "FOLLOW ID RADIO" {
			t.Fatal("follow ID matched")
		}
		if record["provenance"] == nil || record["attribution"] == nil {
			t.Fatal("download provenance/license lost")
		}
	}
	var analysisRows, satRows int
	if e = db.QueryRow(ctx, "SELECT count(*) FROM analysis_rows").Scan(&analysisRows); e != nil {
		t.Fatal(e)
	}
	if e = db.QueryRow(ctx, "SELECT count(*) FROM satnogs_records").Scan(&satRows); e != nil || satRows != 6 || analysisRows != 0 {
		t.Fatal("SatNOGS material entered mixed analysis rows")
	}
	catalog, e := Catalog(ctx, db)
	if e != nil || len(catalog) != 1 || catalog[0].ID != 25544 {
		t.Fatal("metadata changed GP catalog")
	}
	save("satnogs-satellites", strings.Replace(satNOGSFixture(t, "satnogs-satellites"), "CI satellite metadata", "Revised source name", 1))
	data, e = SatNOGSObject(ctx, db, 25544)
	if e != nil || data["satellites"].([]map[string]any)[0]["name"] != "Revised source name" {
		t.Fatal("latest source revision not selected")
	}
	// Complete empty transmitter snapshots replace current visibility, while history remains.
	save("satnogs-transmitters", "[]")
	data, e = SatNOGSObject(ctx, db, 25544)
	if e != nil || len(data["transmitters"].([]map[string]any)) != 0 {
		t.Fatal("withdrawn transmitter remained current")
	}
	if e = db.QueryRow(ctx, "SELECT count(*) FROM satnogs_records").Scan(&satRows); e != nil || satRows != 9 {
		t.Fatal("source history removed")
	}
	historical := strings.Replace(satNOGSFixture(t, "satnogs-satellites"), "CI satellite metadata", "Historical source name", 1)
	if e = os.WriteFile(path, []byte(historical), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = ImportSnapshot(ctx, db, path, "satnogs-satellites", "satnogs-satellites", time.Now().AddDate(-1, 0, 0)); e != nil {
		t.Fatal(e)
	}
	data, e = SatNOGSObject(ctx, db, 25544)
	if e != nil || data["satellites"].([]map[string]any)[0]["name"] != "Revised source name" {
		t.Fatal("historical backfill replaced current metadata")
	}
	bad := strings.Replace(satNOGSFixture(t, "satnogs-satellites"), "TEST-0000-0000-0000-0002", "TEST-0000-0000-0000-0001", 1)
	if e = os.WriteFile(path, []byte(bad), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = ImportSnapshot(ctx, db, path, "satnogs-satellites", "invalid-source", time.Now()); e == nil {
		t.Fatal("partial invalid snapshot committed")
	}
	if e = db.QueryRow(ctx, "SELECT count(*) FROM satnogs_records").Scan(&satRows); e != nil || satRows != 12 {
		t.Fatal("invalid snapshot leaked partial rows")
	}
	if e = os.WriteFile(path, []byte(satNOGSFixture(t, "satnogs-satellites")), 0600); e != nil {
		t.Fatal(e)
	}
	manifest, e := SaveSnapshot(t.TempDir(), path, Snapshot{Provider: "satnogs-satellites", Kind: "satnogs-satellites", Source: "satnogs-db", Validation: "accepted"})
	if e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(manifest)
	if e != nil {
		t.Fatal(e)
	}
	var snapshot Snapshot
	if e = json.Unmarshal(raw, &snapshot); e != nil || snapshot.Attribution == nil || snapshot.Attribution.LicenseURL != SatNOGSLicenseURL || !strings.Contains(snapshot.Attribution.Changes, "unchanged") {
		t.Fatal("raw archive attribution missing")
	}
}

func TestSatNOGSPullSafetyIntegration(t *testing.T) {
	connection := os.Getenv("APSIS_TEST_DATABASE_URL")
	if connection == "" {
		t.Skip("APSIS_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	db, e := pgxpool.New(ctx, connection)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if e = Migrate(ctx, db); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec(ctx, "TRUNCATE schedule_state,pull_runs,enrichment_imports RESTART IDENTITY CASCADE"); e != nil {
		t.Fatal(e)
	}
	defer db.Exec(ctx, "TRUNCATE schedule_state")
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) > 1 {
			w.WriteHeader(429)
			return
		}
		w.Write([]byte(satNOGSFixture(t, "satnogs-satellites")))
	}))
	defer upstream.Close()
	provider := Provider{"satnogs-satellites", "satnogs-satellites", "test-satnogs", upstream.URL + "/satellites/"}
	result, e := PullWithSnapshots(ctx, db, provider, upstream.Client(), t.TempDir(), false)
	if e != nil || result.Outcome != "imported" {
		t.Fatal(result, e)
	}
	result, e = PullWithSnapshots(ctx, db, provider, upstream.Client(), t.TempDir(), true)
	if e != nil || result.Outcome != "deferred" || calls.Load() != 1 {
		t.Fatal("backfill bypassed daily metadata floor")
	}
	provider.Name, provider.Kind = "satnogs-transmitters", "satnogs-transmitters"
	if _, e = PullWithSnapshots(ctx, db, provider, upstream.Client(), "", false); e == nil {
		t.Fatal("expected HTTP failure")
	}
	provider.Name, provider.Kind = "satnogs-satellites", "satnogs-satellites"
	result, e = PullWithSnapshots(ctx, db, provider, upstream.Client(), "", false)
	if e != nil || result.Outcome != "deferred" || calls.Load() != 2 || !strings.Contains(result.Message, "satnogs-transmitters") {
		t.Fatal("SatNOGS family did not pause", result, e)
	}
	if PolicyMinimum("satnogs-satellites") != 24*time.Hour || PolicyMinimum("satnogs-transmitters") != 24*time.Hour {
		t.Fatal("unsafe metadata floors")
	}
	if _, e = LoadSchedules("../../deploy/schedules.json"); e != nil {
		t.Fatal(e)
	}
}
