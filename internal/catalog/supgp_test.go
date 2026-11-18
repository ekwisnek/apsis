package catalog

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func supgpFixture() string {
	return "[" + strings.Replace(valid, `"OBJECT_NAME":"TEST"`, `"OBJECT_NAME":"TEST [PM]","CLASSIFICATION_TYPE":"C","DATA_SOURCE":"ISS-E","RMS":0.002`, 1) + "]"
}

// Synthetic CSV matches the provider's OMM column format; no upstream calls.
func supgpCSVFixture() string {
	var rows []map[string]any
	_ = json.Unmarshal([]byte(supgpFixture()), &rows)
	keys := []string{}
	for key := range rows[0] {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var out strings.Builder
	writer := csv.NewWriter(&out)
	_ = writer.Write(keys)
	values := []string{}
	for _, key := range keys {
		values = append(values, fmt.Sprint(rows[0][key]))
	}
	_ = writer.Write(values)
	writer.Flush()
	return out.String()
}
func TestSupGPCSV(t *testing.T) {
	var csvRow, jsonRow map[string]any
	if e := readSupGP(strings.NewReader(supgpCSVFixture()), func(row map[string]any) error { csvRow = row; return nil }); e != nil {
		t.Fatal(e)
	}
	_ = readSupGP(strings.NewReader(supgpFixture()), func(row map[string]any) error { jsonRow = row; return nil })
	for key, want := range jsonRow {
		if fmt.Sprint(csvRow[key]) != fmt.Sprint(want) {
			t.Fatalf("lost %s: %v != %v", key, csvRow[key], want)
		}
	}
	for _, raw := range []string{
		"", "NORAD_CAT_ID,EPOCH\n", "NORAD_CAT_ID,EPOCH,EPOCH\n1,a,a\n",
		supgpCSVFixture() + "broken,row\n",
		strings.Replace(supgpCSVFixture(), "15.5", "NaN", 1),
		strings.Replace(supgpCSVFixture(), "25544", "1234567890", 1),
	} {
		if e := readSupGP(strings.NewReader(raw), func(map[string]any) error { return nil }); e == nil {
			t.Fatalf("invalid CSV accepted: %q", raw)
		}
	}
}

func TestSupGPParser(t *testing.T) {
	var row map[string]any
	if e := readSupGP(strings.NewReader(supgpFixture()), func(r map[string]any) error { row = r; return nil }); e != nil {
		t.Fatal(e)
	}
	if row["DATA_SOURCE"] != "ISS-E" || row["CLASSIFICATION_TYPE"] != "C" || row["OBJECT_NAME"] != "TEST [PM]" || row["RMS"] == nil {
		t.Fatal("supplemental metadata lost")
	}
	for _, raw := range []string{"[]", "<html>error</html>", supgpFixture() + `{}`, strings.Replace(supgpFixture(), `"BSTAR":0.0001`, `"BSTAR":null`, 1), strings.Replace(supgpFixture(), `"RMS":0.002`, `"RMS":0.002,"EPHEMERIS_TYPE":4`, 1), strings.Replace(supgpFixture(), `"RMS":0.002`, `"RMS":0.002,"VALID_FROM":"bad"`, 1)} {
		if e := readSupGP(strings.NewReader(raw), func(map[string]any) error { return nil }); e == nil {
			t.Fatal("invalid supplemental snapshot accepted")
		}
	}
}
func TestSupGPIsolationIntegration(t *testing.T) {
	url := os.Getenv("APSIS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("APSIS_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	db, e := pgxpool.New(ctx, url)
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
	path := filepath.Join(dir, "gp.ndjson")
	if e = os.WriteFile(path, []byte(valid+"\n"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = Import(ctx, db, path, "baseline-gp"); e != nil {
		t.Fatal(e)
	}
	path = filepath.Join(dir, "supplemental.json")
	save := func(raw string) ImportResult {
		t.Helper()
		if e = os.WriteFile(path, []byte(raw), 0600); e != nil {
			t.Fatal(e)
		}
		result, e := ImportSnapshot(ctx, db, path, "supgp", "test-supgp", time.Now())
		if e != nil {
			t.Fatal(e)
		}
		return result
	}
	first := save(strings.Replace(supgpFixture(), "15.5", "15.6", 1))
	duplicate := save(strings.Replace(supgpFixture(), "15.5", "15.6", 1))
	if !duplicate.Duplicate || duplicate.ID != first.ID {
		t.Fatal("raw snapshot duplicate not recognized")
	}
	save(strings.Replace(supgpFixture(), "15.5", "15.7", 1))
	records, e := Catalog(ctx, db)
	if e != nil || len(records) != 1 || !strings.Contains(string(records[0].OMM), `"MEAN_MOTION": 15.5`) && !strings.Contains(string(records[0].OMM), `"MEAN_MOTION":15.5`) {
		t.Fatalf("SupGP replaced default catalog: %v", e)
	}
	sources, e := SupGPSources(ctx, db, 25544)
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := json.Marshal(sources[0]["data"])
	var solutions []map[string]any
	if e = json.Unmarshal(raw, &solutions); e != nil {
		t.Fatal(e)
	}
	if len(solutions) != 2 || solutions[0]["sha256"] == solutions[1]["sha256"] {
		t.Fatal("same-epoch revisions lost")
	}
	bad := strings.TrimSuffix(supgpFixture(), "]") + `,{"NORAD_CAT_ID":null}]`
	if e = os.WriteFile(path, []byte(bad), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = ImportSnapshot(ctx, db, path, "supgp", "invalid", time.Now()); e == nil {
		t.Fatal("malformed snapshot imported")
	}
	var count int
	if e = db.QueryRow(ctx, "SELECT count(*) FROM enrichment_imports").Scan(&count); e != nil || count != 2 {
		t.Fatal("partial supplemental import committed")
	}
	// The same catalog ID can retain independent operator sources in CSV.
	if e = os.WriteFile(path, []byte(strings.Replace(supgpCSVFixture(), "ISS-E", "Intelsat-E", 1)), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = ImportSnapshot(ctx, db, path, "supgp", "celestrak-supgp-intelsat-e", time.Now()); e != nil {
		t.Fatal(e)
	}
	sources, e = SupGPSources(ctx, db, 25544)
	if e != nil {
		t.Fatal(e)
	}
	raw, _ = json.Marshal(sources[0]["data"])
	if e = json.Unmarshal(raw, &solutions); e != nil || len(solutions) != 3 {
		t.Fatalf("independent CSV source lost: %v", e)
	}
	found := false
	for _, solution := range solutions {
		if solution["source"] == "celestrak-supgp-intelsat-e" {
			found = true
		}
	}
	if !found {
		t.Fatal("CSV source provenance lost")
	}
	save(strings.Replace(supgpFixture(), "25544", "123456789", 1))
	records, e = Catalog(ctx, db)
	if e != nil || len(records) != 1 {
		t.Fatal("unmatched supplemental ID entered Explore")
	}
}
func TestSupGPPullSafetyIntegration(t *testing.T) {
	url := os.Getenv("APSIS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("APSIS_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	db, e := pgxpool.New(ctx, url)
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
			w.WriteHeader(503)
			return
		}
		fmt.Fprint(w, supgpCSVFixture())
	}))
	defer upstream.Close()
	provider := func(name, kind string) Provider { return Provider{name, kind, name, upstream.URL + "/sup-gp.php"} }
	first, e := PullWithSnapshots(ctx, db, provider("supgp-iss", "supgp"), upstream.Client(), t.TempDir(), false)
	if e != nil || first.Outcome != "imported" || first.SnapshotManifest == "" {
		t.Fatalf("initial SupGP pull: %+v %v", first, e)
	}
	deferred, e := PullWithSnapshots(ctx, db, provider("supgp-iss", "supgp"), upstream.Client(), t.TempDir(), true)
	if e != nil || deferred.Outcome != "deferred" || calls.Load() != 1 {
		t.Fatal("SupGP floor bypassed by backfill")
	}
	if _, e = PullWithSnapshots(ctx, db, provider("supgp-starlink", "supgp"), upstream.Client(), "", false); e == nil {
		t.Fatal("expected HTTP failure")
	}
	for _, p := range []Provider{provider("omm-active", "omm-json"), provider("satcat", "satcat"), provider("supgp-intelsat", "supgp")} {
		r, e := PullWithSnapshots(ctx, db, p, upstream.Client(), "", false)
		if e != nil || r.Outcome != "deferred" || calls.Load() != 2 {
			t.Fatal("CelesTrak family did not stop after HTTP failure")
		}
	}
}
