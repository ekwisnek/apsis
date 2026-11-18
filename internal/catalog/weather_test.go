package catalog

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const gfzFixture = `{"metadata":{"source":"GFZ Potsdam","license":"CC BY 4.0"},"datetime":["2025-01-01T00:00:00Z","2025-01-01T03:00:00Z","2025-01-01T06:00:00Z"],"Kp":[6.333,null,-1],"status":["def","pre","pre"]}`

func alertFixture(message string) string {
	raw, _ := json.Marshal([]map[string]string{{"product_id": "K05W", "issue_datetime": "2025-01-01 01:00:00.123", "message": message}})
	return string(raw)
}

const warningFixture = "Space Weather Message Code: WARK05\r\nSerial Number: 100\r\nIssue Time: 2025 Jan 01 0100 UTC\r\n\r\nEXTENDED WARNING: Geomagnetic K-index of 5 expected\nValid From: 2025 Jan 01 0000 UTC\nNow Valid Until: 2025 Jan 01 1800 UTC\n"

func TestWeatherAdapters(t *testing.T) {
	rows := []map[string]any{}
	collect := func(r map[string]any) error { rows = append(rows, r); return nil }
	if e := readAnalysis(strings.NewReader(gfzFixture), "gfz-kp", collect); e != nil {
		t.Fatal(e)
	}
	if len(rows) != 1 || rows[0]["kp"] != 6.333 || rows[0]["quality"] != "def" || rows[0]["provider_metadata"] == nil {
		t.Fatalf("quality/gaps/metadata: %+v", rows)
	}
	rows = nil
	if e := readAnalysis(strings.NewReader(alertFixture(warningFixture)), "noaa-alerts", collect); e != nil {
		t.Fatal(e)
	}
	row := rows[0]
	if row["issued_at"] != "2025-01-01T01:00:00.123Z" || row["valid_to"] != "2025-01-01T18:00:00Z" || row["category"] != "Warning" || row["serial_number"] != "100" || row["message"] != warningFixture || row["observed_at"] != nil {
		t.Fatalf("NOAA semantics: %+v", row)
	}
	for _, kind := range []string{"WATCH", "ALERT", "CANCEL WARNING"} {
		rows = nil
		if e := readAnalysis(strings.NewReader(alertFixture(kind+": context only")), "noaa-alerts", collect); e != nil {
			t.Fatal(e)
		}
		if kind == "CANCEL WARNING" && rows[0]["category"] != "Cancellation" {
			t.Fatal("cancellation misclassified")
		}
		if rows[0]["valid_from"] != nil || rows[0]["valid_to"] != nil {
			t.Fatal("invented validity")
		}
	}
	if e := readAnalysis(strings.NewReader("[]"), "noaa-alerts", collect); e != nil {
		t.Fatal(e)
	}
	rows = nil
	if e := readAnalysis(strings.NewReader(`[["time_tag","Kp","station_count"],["2025-01-01 00:00:00.000","5.67","8"]]`), "noaa-kp", collect); e != nil {
		t.Fatal(e)
	}
	if rows[0]["kp"] != 5.67 || rows[0]["quality"] != "reported" {
		t.Fatal("NOAA table not normalized")
	}
	for _, test := range []struct{ kind, raw string }{
		{"gfz-kp", strings.Replace(gfzFixture, "6.333", "10", 1)},
		{"gfz-kp", strings.Replace(gfzFixture, `"def"`, `"predicted"`, 1)},
		{"gfz-kp", strings.Replace(gfzFixture, `"2025-01-01T00:00:00Z",`, "", 1)},
		{"noaa-alerts", "null"}, {"noaa-alerts", alertFixture(warningFixture) + "{}"},
		{"noaa-alerts", alertFixture(strings.Replace(warningFixture, "2025 Jan 01 1800", "2024 Dec 31 1800", 1))},
		{"noaa-kp", `[["time_tag","Kp"],["2025-01-01T00:00:00Z","99"]]`},
	} {
		if e := readAnalysis(strings.NewReader(test.raw), test.kind, collect); e == nil {
			t.Fatalf("invalid weather accepted: %s %s", test.kind, test.raw)
		}
	}
}

func TestWeatherWindowAndPolicy(t *testing.T) {
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	from, to, e := WeatherWindow("2024-02-29", "2024-02-29", now)
	if e != nil || to.Sub(from) != 24*time.Hour {
		t.Fatal("UTC inclusive date window")
	}
	for _, pair := range [][2]string{{"2025-02-30", "2025-03-01"}, {"2025-02-01", "2025-01-01"}, {"2020-01-01", "2026-01-01"}} {
		if _, _, e = WeatherWindow(pair[0], pair[1], now); e == nil {
			t.Fatal("invalid window accepted")
		}
	}
	u, e := url.Parse(gfzHistoryURL(now))
	if e != nil || u.Query().Get("start") != "2025-11-18T00:00:00Z" || u.Query().Get("end") != "2026-11-17T23:59:59Z" || u.Query().Get("index") != "Kp" {
		t.Fatal("unbounded GFZ query")
	}
	if PolicyMinimum("gfz-kp") != 24*time.Hour || PolicyMinimum("noaa-alerts") != 15*time.Minute {
		t.Fatal("weather safety floors")
	}
	if _, e = LoadSchedules("../../deploy/schedules.json"); e != nil {
		t.Fatal(e)
	}
}

func TestWeatherHistoryIntegration(t *testing.T) {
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
	if _, e = db.Exec(ctx, "TRUNCATE enrichment_imports CASCADE"); e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(t.TempDir(), "weather.json")
	save := func(kind, raw string) {
		t.Helper()
		if e = os.WriteFile(file, []byte(raw), 0600); e != nil {
			t.Fatal(e)
		}
		if _, e = ImportSnapshot(ctx, db, file, kind, kind, time.Now()); e != nil {
			t.Fatal(e)
		}
	}
	save("gfz-kp", strings.Replace(gfzFixture, `"def"`, `"pre"`, 1))
	save("gfz-kp", gfzFixture)                                                  // definitive revision of the same time, retained alongside original import
	save("gfz-kp", strings.Replace(gfzFixture, "2025-01-01", "2025-01-02", -1)) // latest snapshot no longer contains Jan 1
	save("noaa-alerts", alertFixture(warningFixture))
	save("noaa-alerts", "[]") // absence does not erase past bulletins
	from, to, _ := WeatherWindow("2025-01-01", "2025-01-01", time.Now())
	sources, e := WeatherSources(ctx, db, from, to)
	if e != nil {
		t.Fatal(e)
	}
	observations, events := 0, 0
	for _, source := range sources {
		if source["sha256"] == "" || source["truncated"] != false {
			t.Fatal("missing selection provenance")
		}
		for _, row := range source["data"].([]map[string]any) {
			if row["snapshot_sha256"] == nil || row["snapshot_imported_at"] == nil {
				t.Fatal("missing raw provenance")
			}
			if row["observed_at"] == "2025-01-01T00:00:00Z" {
				observations++
				if row["quality"] != "def" {
					t.Fatal("revision ordering")
				}
			}
			if row["product_id"] == "K05W" {
				events++
			}
		}
	}
	if observations != 1 || events != 1 {
		t.Fatalf("history lost or duplicates returned: %d %d", observations, events)
	}
	save("noaa-alerts", alertFixture(strings.Replace(warningFixture, "WARNING: Geomagnetic", "WARNING: revised Geomagnetic", 1)))
	sources, e = WeatherSources(ctx, db, from, to)
	if e != nil {
		t.Fatal(e)
	}
	events = 0
	for _, s := range sources {
		for _, r := range s["data"].([]map[string]any) {
			if r["product_id"] == "K05W" {
				events++
				if !strings.Contains(r["message"].(string), "revised") {
					t.Fatal("bulletin revision lost")
				}
			}
		}
	}
	if events != 1 {
		t.Fatal("bulletin revisions duplicated")
	}
	var total int
	if e = db.QueryRow(ctx, "SELECT count(*) FROM enrichment_imports").Scan(&total); e != nil || total != 6 {
		t.Fatal("prior raw imports lost", total, e)
	}
	// Select the latest revision before testing validity overlap: a revision can
	// move an old-issued bulletin out of the requested interval.
	old := strings.Replace(alertFixture(warningFixture), "2025-01-01 01:00:00.123", "2024-12-20 01:00:00.123", 1)
	old = strings.Replace(old, "K05W", "K06W", 1)
	save("noaa-alerts", old)
	save("noaa-alerts", strings.Replace(old, "2025 Jan 01", "2025 Jan 03", -1))
	sources, e = WeatherSources(ctx, db, from, to)
	if e != nil {
		t.Fatal(e)
	}
	for _, s := range sources {
		for _, r := range s["data"].([]map[string]any) {
			if r["product_id"] == "K06W" {
				t.Fatal("superseded validity resurrected")
			}
		}
	}

	// Bound the merged response, including padding, rather than silently letting
	// many snapshots accumulate into an unbounded browser payload.
	_, e = db.Exec(ctx, `INSERT INTO analysis_rows(import_id,row_number,data)
 SELECT (SELECT min(id) FROM enrichment_imports WHERE kind='gfz-kp'),100+n,
 jsonb_build_object('observed_at',to_char('2025-01-01T00:00:00Z'::timestamptz+n*interval '1 second','YYYY-MM-DD"T"HH24:MI:SS"Z"'),'kp',4)
 FROM generate_series(1,10001) n`)
	if e != nil {
		t.Fatal(e)
	}
	sources, e = WeatherSources(ctx, db, from, to)
	if e != nil {
		t.Fatal(e)
	}
	returned := 0
	for _, source := range sources {
		if source["truncated"] != true {
			t.Fatal("truncation not disclosed")
		}
		returned += len(source["data"].([]map[string]any))
	}
	if returned != 10000 {
		t.Fatalf("unbounded weather response: %d", returned)
	}

}
