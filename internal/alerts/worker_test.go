package alerts

import (
	"apsis/internal/auth"
	"apsis/internal/catalog"
	"context"
	"encoding/json"
	"fmt"
	"github.com/jackc/pgx/v5/pgxpool"
	"math"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func testDB(t *testing.T) (context.Context, *pgxpool.Pool, int64) {
	t.Helper()
	url := os.Getenv("APSIS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("APSIS_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	root, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("alerts_%d", time.Now().UnixNano())
	if _, err = root.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	cfg, _ := pgxpool.ParseConfig(url)
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close(); root.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); root.Close() })
	if err = catalog.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	u, err := auth.Bootstrap(ctx, db, "admin", "alert tests administrator password")
	if err != nil {
		t.Fatal(err)
	}
	return ctx, db, u.ID
}
func testConfig() Config {
	return Config{Enabled: true, Poll: "1s", Every: "1m", Timeout: "30s", RetryMax: "1h", BrowserPollSeconds: 10, RetentionDays: 90, MaxEvents: 2000, Batch: 10}
}
func importElement(t *testing.T, ctx context.Context, db *pgxpool.Pool, source string, epoch time.Time, perigee, inc float64) {
	t.Helper()
	data, err := os.ReadFile("../catalog/testdata/omm.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	line := []byte{}
	for _, b := range data {
		if b == '\n' {
			break
		}
		line = append(line, b)
	}
	if err = json.Unmarshal(line, &m); err != nil {
		t.Fatal(err)
	}
	m["NORAD_CAT_ID"] = 25544
	m["EPOCH"] = epoch.UTC().Format(time.RFC3339Nano)
	m["ECCENTRICITY"] = 0.001
	m["INCLINATION"] = inc
	a := (6378.135 + perigee) / (1 - 0.001)
	m["MEAN_MOTION"] = math.Sqrt(398600.8/(a*a*a)) * 86400 / (2 * math.Pi)
	raw, _ := json.Marshal(m)
	path := filepath.Join(t.TempDir(), "omm.ndjson")
	os.WriteFile(path, raw, 0600)
	if _, err = catalog.Import(ctx, db, path, source); err != nil {
		t.Fatal(err)
	}
}
func makeRule(t *testing.T, ctx context.Context, db *pgxpool.Pool, owner int64, kind string) Rule {
	t.Helper()
	list := &Watchlist{Name: "Watch", Objects: []int64{25544, 999999}}
	if _, err := Save(ctx, db, owner, "", "", list, nil, false); err != nil {
		t.Fatal(err)
	}
	rule := Rule{Name: "Rule", WatchlistID: list.ID, Kind: kind, Enabled: true, Settings: Thresholds{Distance: 10, Horizon: 72, Perigee: 200, Inclination: 0.1, MaxAge: 72}}
	if kind == "orbital-change" {
		rule.Settings.Perigee = 5
	}
	if _, err := Save(ctx, db, owner, "", "", nil, &rule, false); err != nil {
		t.Fatal(err)
	}
	return rule
}
func countEvents(t *testing.T, ctx context.Context, db *pgxpool.Pool, want int) {
	t.Helper()
	var n int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM alert_events").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != want {
		t.Fatalf("events %d want %d", n, want)
	}
}
func TestElementsJobsAndLifecycle(t *testing.T) {
	ctx, db, owner := testDB(t)
	now := time.Now().UTC()
	c := testConfig()
	if err := Configure(ctx, db, c); err != nil {
		t.Fatal(err)
	}
	importElement(t, ctx, db, "public-gp", now.Add(-2*time.Hour), 500, 51)
	r := makeRule(t, ctx, db, owner, "low-perigee")
	if err := RunDue(ctx, db, c, now); err != nil {
		t.Fatal(err)
	}
	countEvents(t, ctx, db, 0)
	importElement(t, ctx, db, "public-gp", now.Add(-time.Hour), 150, 51)
	// Independent workers race the same persisted due job. Exactly one transition commits.
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); errs <- RunDue(ctx, db, c, now) }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	countEvents(t, ctx, db, 1)
	if err := RunDue(ctx, db, c, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	countEvents(t, ctx, db, 1)
	importElement(t, ctx, db, "public-gp", now.Add(-50*time.Minute), 140, 51)
	if err := RunDue(ctx, db, c, now); err != nil {
		t.Fatal(err)
	}
	countEvents(t, ctx, db, 1)
	importElement(t, ctx, db, "public-gp", now.Add(-45*time.Minute), -10, 51)
	if err := RunDue(ctx, db, c, now); err != nil {
		t.Fatal(err)
	}
	countEvents(t, ctx, db, 1)
	importElement(t, ctx, db, "public-gp", now.Add(-30*time.Minute), 500, 51)
	if err := RunDue(ctx, db, c, now); err != nil {
		t.Fatal(err)
	}
	importElement(t, ctx, db, "public-gp", now.Add(-20*time.Minute), 145, 51)
	if err := RunDue(ctx, db, c, now); err != nil {
		t.Fatal(err)
	}
	countEvents(t, ctx, db, 2)
	rules, err := Rules(ctx, db, owner)
	if err != nil {
		t.Fatal(err)
	}
	var summary map[string]any
	json.Unmarshal(rules[0].Summary, &summary)
	if summary["objects_without_eligible_elements"] != float64(1) {
		t.Fatal(summary)
	}
	events, err := Inbox(ctx, db, owner, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = Mark(ctx, db, owner, events[0].ID, false); err != nil {
		t.Fatal(err)
	}
	events, _ = Inbox(ctx, db, owner, 0, false)
	if events[0].ReadAt == nil || events[0].AcknowledgedAt != nil {
		t.Fatal("read implies acknowledgment")
	}
	if err = Mark(ctx, db, owner, events[0].ID, true); err != nil {
		t.Fatal(err)
	}
	// Captured event evidence survives raw-source expiry and later orbital updates.
	original := string(events[0].Evidence)
	importElement(t, ctx, db, "public-gp", now.Add(-10*time.Minute), 130, 51)
	if err = RunDue(ctx, db, c, now); err != nil {
		t.Fatal(err)
	}
	events, _ = Inbox(ctx, db, owner, 0, false)
	if string(events[0].Evidence) != original {
		t.Fatal("evidence changed")
	}
	// Disabling stops processing. Re-enabling establishes a baseline without replay.
	r.Enabled = false
	if _, err = Save(ctx, db, owner, r.ID, r.Revision, nil, &r, false); err != nil {
		t.Fatal(err)
	}
	importElement(t, ctx, db, "public-gp", now.Add(-9*time.Minute), 600, 51)
	if err = RunDue(ctx, db, c, now); err != nil {
		t.Fatal(err)
	}
	countEvents(t, ctx, db, 2)
	r.Enabled = true
	if _, err = Save(ctx, db, owner, r.ID, r.Revision, nil, &r, false); err != nil {
		t.Fatal(err)
	}
	if err = RunDue(ctx, db, c, now); err != nil {
		t.Fatal(err)
	}
	countEvents(t, ctx, db, 2)
	changes := makeRule(t, ctx, db, owner, "orbital-change")
	if err = RunDue(ctx, db, c, now); err != nil {
		t.Fatal(err)
	}
	importElement(t, ctx, db, "public-gp", now.Add(-8*time.Minute), 610, 51.5)
	if err = RunDue(ctx, db, c, now); err != nil {
		t.Fatal(err)
	}
	countEvents(t, ctx, db, 3)
	if _, err = Save(ctx, db, owner, changes.ID, changes.Revision, nil, nil, true); err != nil {
		t.Fatal(err)
	}
	countEvents(t, ctx, db, 2)
	// Retention removes inbox entries, not active condition/deduplication state.
	db.Exec(ctx, "UPDATE alert_events SET created_at=$1", now.Add(-100*24*time.Hour))
	if err = RunDue(ctx, db, c, now); err != nil {
		t.Fatal(err)
	}
	countEvents(t, ctx, db, 0)
}
func importReport(t *testing.T, ctx context.Context, db *pgxpool.Pool, source string, tca time.Time, distance, probability float64, name string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "socrates.csv")
	body := fmt.Sprintf("NORAD_CAT_ID_1,NORAD_CAT_ID_2,TCA,TCA_RANGE,TCA_RELATIVE_SPEED,MAX_PROB,OBJECT_NAME_1\n900,25544,%s,%g,7,%g,%s\n", tca.Format(time.RFC3339Nano), distance, probability, name)
	os.WriteFile(path, []byte(body), 0600)
	if _, err := catalog.ImportAnalysis(ctx, db, path, "socrates", source, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
}
func TestPublishedReportsAndDeduplication(t *testing.T) {
	ctx, db, owner := testDB(t)
	now := time.Now().UTC()
	c := testConfig()
	Configure(ctx, db, c)
	tca := now.Add(time.Hour)
	importReport(t, ctx, db, "public-socrates", tca, 5, 0.01, "Baseline")
	r := makeRule(t, ctx, db, owner, "conjunction")
	if err := RunDue(ctx, db, c, now); err != nil {
		t.Fatal(err)
	}
	countEvents(t, ctx, db, 0)
	importReport(t, ctx, db, "public-socrates", tca, 4, 0.01, "Update")
	if err := RunDue(ctx, db, c, now); err != nil {
		t.Fatal(err)
	}
	countEvents(t, ctx, db, 1)
	importReport(t, ctx, db, "public-socrates", tca, 4, 0.01, "Renamed only")
	if err := RunDue(ctx, db, c, now); err != nil {
		t.Fatal(err)
	}
	countEvents(t, ctx, db, 1)
	importReport(t, ctx, db, "public-socrates", tca, 4, 0.02, "Probability update")
	if err := RunDue(ctx, db, c, now); err != nil {
		t.Fatal(err)
	}
	countEvents(t, ctx, db, 2)
	importReport(t, ctx, db, "public-socrates", tca.Add(time.Hour), 6, 0.01, "New encounter")
	if err := RunDue(ctx, db, c, now); err != nil {
		t.Fatal(err)
	}
	countEvents(t, ctx, db, 3)
	events, _ := Inbox(ctx, db, owner, 0, false)
	var evidence map[string]any
	json.Unmarshal(events[0].Evidence, &evidence)
	report := evidence["report"].(map[string]any)
	if report["maximum_probability"] != 0.01 || report["collision_probability"] != nil {
		t.Fatal("probability semantics", evidence)
	}
	// CDM imports are deliberately outside the public alert pipeline.
	path := filepath.Join(t.TempDir(), "report.json")
	raw := fmt.Sprintf(`[{"primary_id":25544,"secondary_id":777,"tca":%q,"miss_distance_km":0.1}]`, tca.Format(time.RFC3339Nano))
	os.WriteFile(path, []byte(raw), 0600)
	if _, err := catalog.ImportAnalysis(ctx, db, path, "cdm", "not-public-alert-input", now); err != nil {
		t.Fatal(err)
	}
	if err := RunDue(ctx, db, c, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	countEvents(t, ctx, db, 3)
	// A source batch is atomic. Broad rules fail visibly and retain their cursor.
	rows := "NORAD_CAT_ID_1,NORAD_CAT_ID_2,TCA,TCA_RANGE,TCA_RELATIVE_SPEED\n"
	for i := 0; i < 2001; i++ {
		rows += fmt.Sprintf("25544,%d,%s,1,7\n", 1000+i, tca.Format(time.RFC3339Nano))
	}
	path = filepath.Join(t.TempDir(), "broad.csv")
	os.WriteFile(path, []byte(rows), 0600)
	if _, err := catalog.ImportAnalysis(ctx, db, path, "socrates", "public-socrates", now); err != nil {
		t.Fatal(err)
	}
	if err := RunDue(ctx, db, c, now); err != nil {
		t.Fatal(err)
	}
	rules, _ := Rules(ctx, db, owner)
	if rules[0].Failures != 1 || rules[0].LastError == "" || !rules[0].Pending {
		t.Fatal(rules)
	}
	countEvents(t, ctx, db, 3)
	// Deleting a watchlist cascades jobs, conditions, rules and notifications.
	lists, _ := Lists(ctx, db, owner)
	if _, err := Save(ctx, db, owner, r.WatchlistID, lists[0].Revision, &Watchlist{}, nil, true); err != nil {
		t.Fatal(err)
	}
	countEvents(t, ctx, db, 0)
	rules, _ = Rules(ctx, db, owner)
	if len(rules) != 0 {
		t.Fatal(rules)
	}
}
func TestValidationAndConfig(t *testing.T) {
	for _, w := range []Watchlist{{Name: "", Objects: []int64{1}}, {Name: "Bad", Objects: []int64{1, 1}}, {Name: "Bad", Objects: []int64{-1}}, {Name: "Bad"}} {
		if ValidateWatchlist(&w) == nil {
			t.Fatal(w)
		}
	}
	w := Watchlist{Name: "Watch", Objects: []int64{2, 1}}
	if ValidateWatchlist(&w) != nil || w.Objects[0] != 1 {
		t.Fatal(w)
	}
	if c, err := LoadConfig(""); err != nil || c.Enabled {
		t.Fatal(c, err)
	}
	if c, err := LoadConfig("../../deploy/alerts.json"); err != nil || !c.Enabled {
		t.Fatal(c, err)
	}
	for _, raw := range []string{`{"enabled":true,"poll_interval":"0s"}`, `{"enabled":true,"unknown":1}`, `{} {}`} {
		path := filepath.Join(t.TempDir(), "config.json")
		os.WriteFile(path, []byte(raw), 0600)
		if _, err := LoadConfig(path); err == nil {
			t.Fatal(raw)
		}
	}
}

func TestInterruptedJobPersistsRetry(t *testing.T) {
	ctx, db, owner := testDB(t)
	now := time.Now().UTC()
	c := testConfig()
	if err := Configure(ctx, db, c); err != nil {
		t.Fatal(err)
	}
	importElement(t, ctx, db, "public-gp", now.Add(-time.Hour), 500, 51)
	rule := makeRule(t, ctx, db, owner, "low-perigee")
	// Interrupt after the claim, during condition writes, rather than before a job starts.
	_, err := db.Exec(ctx, `CREATE FUNCTION delay_alert_condition() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_sleep(3); RETURN NEW; END $$; CREATE TRIGGER delay_condition BEFORE INSERT ON alert_conditions FOR EACH ROW EXECUTE FUNCTION delay_alert_condition()`)
	if err != nil {
		t.Fatal(err)
	}
	c.Timeout = "1s"
	if err = RunDue(ctx, db, c, now); err == nil {
		t.Fatal("expected timeout")
	}
	rules, err := Rules(ctx, db, owner)
	if err != nil {
		t.Fatal(err)
	}
	if rules[0].Initialized || rules[0].Failures != 1 || rules[0].LastError == "" || !rules[0].NextRun.After(now) {
		t.Fatalf("retry not persisted: %+v", rules[0])
	}
	countEvents(t, ctx, db, 0)
	if _, err = db.Exec(ctx, `DROP TRIGGER delay_condition ON alert_conditions`); err != nil {
		t.Fatal(err)
	}
	c.Timeout = "30s"
	if err = RunDue(ctx, db, c, now); err != nil {
		t.Fatal(err)
	}
	rules, _ = Rules(ctx, db, owner)
	if rules[0].Failures != 1 {
		t.Fatal("retry bypassed its delay")
	}
	if err = RunDue(ctx, db, c, rules[0].NextRun.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	rules, _ = Rules(ctx, db, owner)
	if !rules[0].Initialized || rules[0].Failures != 0 || rules[0].ID != rule.ID {
		t.Fatal(rules)
	}
}
