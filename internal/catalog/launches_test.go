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

func launchFixture(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/launches.json")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
func TestLaunchParser(t *testing.T) {
	fixture := launchFixture(t)
	var got map[string]any
	if err := readLaunches(strings.NewReader(fixture), func(row map[string]any) error { got = row; return nil }); err != nil {
		t.Fatal(err)
	}
	if got["family"] != "2026-001" || got["page_has_more"] != true || got["precision"] != "Minute" || got["vehicle"] != "Example vehicle" {
		t.Fatalf("lost source semantics: %+v", got)
	}
	for _, raw := range []string{`<html>no data</html>`, `{}`, `{"count":0,"results":null}`, strings.Replace(fixture, "2026-11-16T12:00:00Z", "invalid", 1), strings.Replace(fixture, "12345678-1234-1234-1234-123456789abc", "not-an-id", 1), fixture + `{}`} {
		if err := readLaunches(strings.NewReader(raw), func(map[string]any) error { return nil }); err == nil {
			t.Fatal("accepted invalid launch response")
		}
	}
	if err := readLaunches(strings.NewReader(`{"count":0,"next":null,"results":[]}`), func(map[string]any) error { t.Fatal("unexpected row"); return nil }); err != nil {
		t.Fatal(err)
	}
	vague := strings.Replace(fixture, `"launch_designator":"2026-001"`, `"launch_designator":"uncertain"`, 1)
	vague = strings.Replace(vague, `"net_precision":{"name":"Minute"}`, `"net_precision":null`, 1)
	if err := readLaunches(strings.NewReader(vague), func(row map[string]any) error {
		if row["family"] != "" || row["precision"] != "" {
			t.Fatal("inferred missing identity/precision")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestLaunchHistoryIntegration(t *testing.T) {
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
	if _, err = db.Exec(ctx, "TRUNCATE enrichment_imports RESTART IDENTITY CASCADE"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "launches.json")
	fixture := launchFixture(t)
	save := func(raw string) ImportResult {
		t.Helper()
		if e := os.WriteFile(path, []byte(raw), 0600); e != nil {
			t.Fatal(e)
		}
		result, e := ImportSnapshot(ctx, db, path, "ll2", "test-launches", time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC))
		if e != nil {
			t.Fatal(e)
		}
		return result
	}
	first := save(fixture)
	duplicate := save(fixture)
	if !duplicate.Duplicate || duplicate.ID != first.ID {
		t.Fatal("launch snapshot not deduplicated")
	}
	second := save(strings.ReplaceAll(fixture, "2026-11-16", "2026-11-17"))
	if second.ID == first.ID {
		t.Fatal("schedule revision lost")
	}
	if err = os.WriteFile(path, []byte(`{"bad":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = ImportSnapshot(ctx, db, path, "ll2", "test-launches", time.Time{}); err == nil {
		t.Fatal("expected atomic rejection")
	}
	sources, err := AnalysisSources(ctx, db, "launch-events", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 1 {
		t.Fatalf("sources: %+v", sources)
	}
	raw, _ := json.Marshal(sources[0]["data"])
	var rows []map[string]any
	if err = json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0]["previous_net"] != "2026-11-16T12:00:00Z" || rows[0]["net"] != "2026-11-17T12:00:00Z" || rows[0]["previous_sha256"] == "" {
		t.Fatalf("revision/provenance: %s", raw)
	}
}

func TestLaunchPullSafetyIntegration(t *testing.T) {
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
	if _, err = db.Exec(ctx, "TRUNCATE schedule_state,pull_runs,enrichment_imports RESTART IDENTITY CASCADE"); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(ctx, "DELETE FROM schedule_state WHERE provider LIKE 'launches-%'")
	var calls atomic.Int32
	fixture := launchFixture(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if calls.Load() > 1 {
			w.Header().Set("Retry-After", "7200")
			w.WriteHeader(429)
			return
		}
		_, _ = w.Write([]byte(fixture))
	}))
	defer server.Close()
	provider := func(name string) Provider { return Provider{name, "ll2", name, server.URL + "/launches.json"} }
	result, err := PullWithSnapshots(ctx, db, provider("launches-upcoming"), server.Client(), t.TempDir(), false)
	if err != nil || result.Records != 1 {
		t.Fatalf("initial launch pull: %+v %v", result, err)
	}
	result, err = PullWithSnapshots(ctx, db, provider("launches-upcoming"), server.Client(), t.TempDir(), true)
	if err != nil || result.Outcome != "deferred" || calls.Load() != 1 {
		t.Fatal("backfill bypassed launch floor")
	}
	result, err = PullWithSnapshots(ctx, db, provider("launches-recent"), server.Client(), "", false)
	if err == nil || result.RetryAfter == nil {
		t.Fatal("missing HTTP failure/retry-after")
	}
	result, err = PullWithSnapshots(ctx, db, provider("launches-upcoming"), server.Client(), "", false)
	if err != nil || result.Outcome != "deferred" || result.Message == "" || calls.Load() != 2 {
		t.Fatal("launch family pause failed")
	}
}
