package catalog

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestLifecycleSemantics(t *testing.T) {
	for _, tc := range []struct{ status, center, want string }{{"R", "Earth", "Reported natural reentry"}, {"D", "Earth", "Reported active deorbit"}, {"L", "Earth", "Reported landing"}, {"LF", "Earth", "Reported failed landing"}, {"DK", "Earth", ""}, {"E", "Earth", ""}, {"N", "Earth", ""}, {"OX", "Earth", ""}, {"R", "Moon", ""}} {
		row, e := parseEnrichment("gcat", map[string]string{"JCAT": "S60001", "Satcat": "60001", "Piece": "2026-001A", "Type": "P", "Status": tc.status, "Primary": tc.center, "DDate": "2026 Nov 10"})
		if e != nil {
			t.Fatal(e)
		}
		if got := lifecycleEvent("gcat", row.Fields); got != tc.want {
			t.Fatalf("%s %s: %s", tc.status, tc.center, got)
		}
		if row.Fields["decay_date"] != "" {
			t.Fatal("GCAT phase end became a generic decay date")
		}
	}
	for _, tc := range []struct{ kind, raw, want string }{{"gcat", "2026 Nov 10", "2026-11-10"}, {"gcat", "2026 Nov 10 2359:59", "2026-11-10"}, {"gcat", "2026 Nov 10?", ""}, {"gcat", "2026 Nov 10 2359s", ""}, {"gcat", "2026 Nov", ""}, {"gcat", "2026 Nov 10 2500", ""}, {"satcat", "2026-11-10", "2026-11-10"}, {"satcat", "2026-02-30", ""}} {
		if got := lifecycleDay(tc.kind, tc.raw); got != tc.want {
			t.Fatalf("%s: %q", tc.raw, got)
		}
	}
}
func TestLifecycleExactTime(t *testing.T) {
	if got := lifecycleInstant("gcat", "2026 Nov 10 2359"); got != "2026-11-10T23:59:00Z" {
		t.Fatal("lost exact source time")
	}
	if lifecycleInstant("gcat", "2026 Nov 10 2359?") != "" || lifecycleInstant("gcat", "2026 Nov 10 2359s") != "" {
		t.Fatal("uncertain time promoted")
	}
	if got := lifecycleInstant("satcat", "2026-11-10T22:00:00-02:00"); got != "2026-11-11T00:00:00Z" {
		t.Fatal("event timezone lost")
	}
}

func TestLifecycleRetainedIntegration(t *testing.T) {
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
	if _, e = db.Exec(ctx, "TRUNCATE enrichment_imports,imports,elements,objects RESTART IDENTITY CASCADE"); e != nil {
		t.Fatal(e)
	}
	dir := t.TempDir()
	omm := filepath.Join(dir, "omm.ndjson")
	if e = os.WriteFile(omm, []byte(valid+"\n"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = Import(ctx, db, omm, "test-lifecycle"); e != nil {
		t.Fatal(e)
	}
	satcat := "NORAD_CAT_ID,OBJECT_NAME,OBJECT_ID,DECAY_DATE,OPS_STATUS_CODE,ORBIT_CENTER\n25544,RETAINED,1998-067A,2026-10-01,D,EA\n60001,SOURCE ONLY,2026-001A,2026-11-10,D,EA\n60002,OLD,2026-002A,1970-01-01,D,EA\n60003,MOON,2026-003A,2026-11-10,D,MO\n60004,UNDATED,2026-004A,,D,EA\n"
	gcat := "#JCAT\tSatcat\tPiece\tName\tType\tStatus\tPrimary\tDDate\nS60001\t60001\t2026-001A\tSOURCE ONLY\tP\tR  \tEarth\t2026 Nov 11\nS60005\t60005\t2026-005A\tUNCERTAIN\tP\tR\tEarth\t2026 Nov 10?\nS60006\t60006\t2026-006A\tDOCKED\tP\tDK\tEarth\t2026 Nov 10\n"
	for _, tc := range []struct{ kind, raw string }{{"satcat", satcat}, {"gcat", gcat}} {
		path := filepath.Join(dir, tc.kind)
		if e = os.WriteFile(path, []byte(tc.raw), 0600); e != nil {
			t.Fatal(e)
		}
		if _, e = ImportEnrichment(ctx, db, path, tc.kind, "test-"+tc.kind, time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)); e != nil {
			t.Fatal(e)
		}
	}
	// Older imports must hydrate from their immutable raw columns without repulling.
	if _, e = db.Exec(ctx, "UPDATE enrichment_rows SET fields=fields-'phase_end_date'-'central_body'-'lifecycle_event'-'lifecycle_date'-'lifecycle_day'"); e != nil {
		t.Fatal(e)
	}
	sources, e := LifecycleSources(ctx, db, "2026-11-01", "2026-11-30")
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := json.Marshal(sources[0]["data"])
	var reports []LifecycleReport
	if e = json.Unmarshal(raw, &reports); e != nil {
		t.Fatal(e)
	}
	if len(reports) != 5 {
		t.Fatalf("lifecycle coverage: %s", raw)
	}
	found := false
	for _, r := range reports {
		if r.NORAD != nil && *r.NORAD == 25544 {
			found = r.TargetID != nil && *r.TargetID == 25544 && r.DateDay == "2026-10-01"
		}
		if r.Name == "OLD" || r.Name == "MOON" || r.Name == "DOCKED" {
			t.Fatal("out-of-scope event included")
		}
		if r.Name == "UNCERTAIN" && r.DateDay != "" {
			t.Fatal("vague date promoted")
		}
	}
	if !found {
		t.Fatal("matched terminal context outside date window lost")
	}
	if sources[0]["truncated"] != false {
		t.Fatal("unexpected truncation")
	}
}
