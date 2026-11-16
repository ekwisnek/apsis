package catalog

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Only the explicitly configured disposable test database is used.
func TestGPCoverageIntegration(t *testing.T) {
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
	_, err = db.Exec(ctx, "TRUNCATE schedule_state,pull_runs,import_elements,elements,objects,imports RESTART IDENTITY CASCADE")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Exec(ctx, "DELETE FROM schedule_state WHERE provider LIKE 'omm-%'")
	var calls atomic.Int32
	var fail atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if fail.Load() {
			w.WriteHeader(403)
			return
		}
		fmt.Fprintf(w, "[%s]", valid)
	}))
	defer upstream.Close()
	provider := func(name string) Provider { return Provider{name, "omm-json", name, upstream.URL + "/gp.php"} }
	for _, name := range []string{"omm-active", "omm-debris"} {
		result, e := PullWithSnapshots(ctx, db, provider(name), upstream.Client(), t.TempDir(), false)
		if e != nil || result.Records != 1 {
			t.Fatalf("%s: %+v %v", name, result, e)
		}
	}
	var elements, observations int
	_ = db.QueryRow(ctx, "SELECT count(*) FROM elements").Scan(&elements)
	_ = db.QueryRow(ctx, "SELECT count(*) FROM import_elements").Scan(&observations)
	if elements != 1 || observations != 2 {
		t.Fatalf("overlap lost: %d elements %d observations", elements, observations)
	}
	result, err := PullWithSnapshots(ctx, db, provider("omm-active"), upstream.Client(), t.TempDir(), true)
	if err != nil || result.Outcome != "deferred" || calls.Load() != 2 {
		t.Fatalf("backfill bypassed floor: %+v %v", result, err)
	}
	lock, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, err = lock.Exec(ctx, "SELECT pg_advisory_xact_lock(72819304,0)")
	if err != nil {
		t.Fatal(err)
	}
	result, err = PullWithSnapshots(ctx, db, provider("omm-analyst"), upstream.Client(), "", false)
	_ = lock.Rollback(ctx)
	if err != nil || result.Outcome != "deferred" || calls.Load() != 2 {
		t.Fatalf("family lock: %+v %v", result, err)
	}
	fail.Store(true)
	_, err = PullWithSnapshots(ctx, db, provider("omm-rocket-bodies"), upstream.Client(), "", false)
	if err == nil {
		t.Fatal("expected HTTP failure")
	}
	result, err = PullWithSnapshots(ctx, db, provider("omm-analyst"), upstream.Client(), "", false)
	if err != nil || result.Outcome != "deferred" || result.Message == "" || calls.Load() != 3 {
		t.Fatalf("family pause: %+v %v", result, err)
	}
}

func TestCoverageSchedules(t *testing.T) {
	for _, p := range Providers() {
		if isGPProvider(p.Name) && PolicyMinimum(p.Name) != 2*time.Hour {
			t.Fatalf("unsafe GP floor: %s", p.Name)
		}
	}
	config, err := LoadSchedules("../../deploy/schedules.json")
	if err != nil {
		t.Fatal(err)
	}
	_ = config
	if PolicyMinimum("socrates") != 12*time.Hour {
		t.Fatal("unsafe SOCRATES floor")
	}
}
