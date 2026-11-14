package catalog

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPullIntegration(t *testing.T) {
	t.Setenv("APSIS_SNAPSHOT_DIR", "")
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
	if _, err = db.Exec(ctx, "TRUNCATE pull_runs,enrichment_rows,enrichment_imports,import_elements,elements,objects,imports RESTART IDENTITY CASCADE"); err != nil {
		t.Fatal(err)
	}
	var mode atomic.Int32
	modified := "Fri, 13 Nov 2026 00:00:00 GMT"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() == "" {
			t.Error("missing user agent")
		}
		if mode.Load() > 0 && mode.Load() < 6 && (r.Header.Get("If-None-Match") != `"fixture-v1"` || r.Header.Get("If-Modified-Since") != modified) {
			t.Error("missing conditional headers")
		}
		switch mode.Load() {
		case 1, 6:
			w.WriteHeader(304)
		case 3:
			fmt.Fprint(w, "<html>not a catalog</html>")
		case 4:
			w.WriteHeader(503)
		case 5:
			w.Header().Set("Content-Length", strconv.Itoa(maxSnapshotBytes+1))
			w.WriteHeader(200)
		default:
			w.Header().Set("ETag", `"fixture-v1"`)
			w.Header().Set("Last-Modified", modified)
			fmt.Fprint(w, satcatFixture)
		}
	}))
	defer upstream.Close()
	provider := Provider{"synthetic-pull", "satcat", "synthetic-pull", upstream.URL + "/satcat.csv"}
	for i, want := range []string{"imported", "unchanged", "unchanged", "failed", "failed", "failed"} {
		mode.Store(int32(i))
		result, e := Pull(ctx, db, provider, upstream.Client())
		if result.Outcome != want || ((e != nil) != (want == "failed")) {
			t.Fatalf("pull %d: %+v %v", i, result, e)
		}
	}
	var count int
	var snapshot time.Time
	if err = db.QueryRow(ctx, "SELECT count(*),max(observed_at) FROM enrichment_imports").Scan(&count, &snapshot); err != nil || count != 1 || snapshot.Format(time.RFC3339) != "2026-11-13T00:00:00Z" {
		t.Fatalf("imports: %d %v %v", count, snapshot, err)
	}
	history, err := PullHistory(ctx, db)
	if err != nil || len(history) != 6 {
		t.Fatalf("history: %+v %v", history, err)
	}
	if history[0]["outcome"] != "failed" || history[5]["sha256"] == "" || history[5]["source_url"] != provider.URL {
		t.Fatal(history)
	}
	path := filepath.Join(t.TempDir(), "omm.ndjson")
	if err = os.WriteFile(path, []byte(valid+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = Import(ctx, db, path, "synthetic-omm"); err != nil {
		t.Fatal(err)
	}
	observations, err := Enrichment(ctx, db, 25544, false)
	if err != nil || len(observations) != 1 {
		t.Fatalf("%+v %v", observations, err)
	}
	if observations[0].SourceURL != provider.URL || observations[0].FetchedAt == nil || observations[0].ETag != `"fixture-v1"` {
		t.Fatal(observations[0])
	}
	// Concurrent tasks for the same provider are rejected before network access.
	lock, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = lock.Exec(ctx, "SELECT pg_advisory_xact_lock(72819303,hashtext($1))", provider.Name); err != nil {
		t.Fatal(err)
	}
	if _, err = Pull(ctx, db, provider, upstream.Client()); err == nil {
		t.Fatal("expected provider lock rejection")
	}
	_ = lock.Rollback(ctx)
	// A 304 from a provider that has never been imported cannot create success.
	mode.Store(6)
	provider.Name = "new-provider"
	if _, err = Pull(ctx, db, provider, upstream.Client()); err == nil {
		t.Fatal("accepted 304 without prior snapshot")
	}
}
