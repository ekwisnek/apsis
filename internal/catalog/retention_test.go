package catalog

import (
	"context"
	"encoding/json"
	"fmt"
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

func retentionPolicy() RetentionConfig {
	return RetentionConfig{RetentionWindow: RetentionWindow{AcceptedDays: 30, RejectedDays: 14}, Enabled: true, Interval: "24h", PendingWarningHours: 24, WarnBytes: 1 << 30}
}
func retentionFixture(t *testing.T, root, provider, body, state string, at time.Time) string {
	t.Helper()
	input := filepath.Join(t.TempDir(), "input.csv")
	if err := os.WriteFile(input, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	path, err := SaveSnapshot(root, input, Snapshot{Provider: provider, Kind: "satcat", Source: provider, Origin: "existing-local", Validation: state, ArchivedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	return path
}
func TestRetentionConfig(t *testing.T) {
	c := retentionPolicy()
	c.Providers = map[string]RetentionWindow{"gcat": {AcceptedDays: 90, RejectedDays: 7}}
	c.Pins = []string{"gcat/" + strings.Repeat("a", 64)}
	data, _ := json.Marshal(c)
	path := filepath.Join(t.TempDir(), "retention.json")
	os.WriteFile(path, data, 0600)
	parsed, err := LoadRetention(path)
	if err != nil || parsed.Every != 24*time.Hour {
		t.Fatal(parsed, err)
	}
	for _, change := range []func(*RetentionConfig){func(c *RetentionConfig) { c.AcceptedDays = 0 }, func(c *RetentionConfig) { c.RejectedDays = -1 }, func(c *RetentionConfig) { c.Interval = "0s" }, func(c *RetentionConfig) { c.Pins = []string{"../escape.manifest.json"} }, func(c *RetentionConfig) { c.WarnBytes = -1 }, func(c *RetentionConfig) { c.Providers = map[string]RetentionWindow{"../x": {30, 14}} }} {
		bad := retentionPolicy()
		change(&bad)
		if bad.validate() == nil {
			t.Fatal("accepted invalid retention policy", bad)
		}
	}
	for _, data := range []string{`{"unexpected":true}`, string(data) + ` {}`} {
		os.WriteFile(path, []byte(data), 0600)
		if _, err := LoadRetention(path); err == nil {
			t.Fatal("accepted malformed policy")
		}
	}
}
func TestRetentionReferenceAwarePlan(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC)
	old := now.Add(-60 * 24 * time.Hour)
	// Two expired captures share a body with a recent capture. Their expiration
	// reclaims no bytes, while the old unique body can be reclaimed exactly once.
	retentionFixture(t, root, "shared", "same", "accepted", old)
	retentionFixture(t, root, "shared", "same", "accepted", old.Add(time.Hour))
	retentionFixture(t, root, "shared", "same", "accepted", now.Add(-time.Hour))
	retentionFixture(t, root, "unique", "old unique", "accepted", old)
	retentionFixture(t, root, "unique", "latest unique", "accepted", now)
	pinned := retentionFixture(t, root, "pinned", "pinned old", "rejected", old)
	retentionFixture(t, root, "rejected", "bad", "rejected", old)
	retentionFixture(t, root, "pending", "pending", "pending", old)
	baseline := retentionFixture(t, root, "validators", "baseline", "accepted", old)
	retentionFixture(t, root, "validators", "new local seed", "accepted", now)
	retentionFixture(t, root, "override", "override old", "rejected", old)
	c := retentionPolicy()
	relative, _ := filepath.Rel(root, pinned)
	c.Pins = []string{filepath.ToSlash(relative)}
	c.Providers = map[string]RetentionWindow{"override": {90, 90}}
	c.WarnBytes = 1
	s, _ := readSnapshot(baseline)
	p, err := planRetention(root, c, now, map[string]map[string]bool{"validators": {s.SHA256: true}})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.report.Eligible) != 4 || p.report.ReclaimableBytes != int64(len("old unique")+len("bad")) {
		t.Fatal(p.report)
	}
	if len(p.report.Warnings) != 2 {
		t.Fatal(p.report.Warnings)
	}
	reasons := map[string]bool{}
	for _, item := range p.report.Protected {
		reasons[item.Reason] = true
	}
	for _, reason := range []string{"pinned", "latest accepted snapshot", "conditional-pull baseline", "pending validation", "within retention period"} {
		if !reasons[reason] {
			t.Fatal("missing protection", reason)
		}
	}
	c.Pins = []string{"pinned/" + strings.Repeat("0", 64)}
	if _, err = planRetention(root, c, now, nil); err == nil {
		t.Fatal("silently ignored missing pin")
	}
}
func TestRetentionFailsClosed(t *testing.T) {
	now := time.Now().UTC()
	c := retentionPolicy()
	for _, kind := range []string{"symlink", "missing", "corrupt", "manifest"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			path := retentionFixture(t, root, "fixture", "original", "accepted", now)
			s, _ := readSnapshot(path)
			payload := filepath.Join(filepath.Dir(path), s.Payload)
			switch kind {
			case "symlink":
				os.Remove(payload)
				os.Symlink(filepath.Join(t.TempDir(), "external"), payload)
			case "missing":
				os.Remove(payload)
			case "corrupt":
				os.WriteFile(payload, []byte("changed"), 0600)
			case "manifest":
				os.WriteFile(path, []byte("{"), 0600)
			}
			if _, err := planRetention(root, c, now, nil); err == nil {
				t.Fatal("cleanup accepted unsafe archive")
			}
		})
	}
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "manual-input.csv"), []byte("leave alone"), 0600)
	if p, err := planRetention(root, c, now, nil); err != nil || p.report.ReclaimableBytes != 0 {
		t.Fatal(p.report, err)
	}
}
func TestSnapshotRetentionIntegration(t *testing.T) {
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
	root := t.TempDir()
	c := retentionPolicy()
	now := time.Now().UTC()
	old := now.Add(-60 * 24 * time.Hour)
	var requests atomic.Int32
	var version atomic.Int32
	version.Store(1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		etag := fmt.Sprintf(`"version-%d"`, version.Load())
		w.Header().Set("ETag", etag)
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(304)
			return
		}
		body := satcatFixture
		if version.Load() == 2 {
			body = strings.Replace(body, ",TEST,", ",UPDATED,", 1)
		}
		fmt.Fprint(w, body)
	}))
	defer upstream.Close()
	provider := Provider{"retention-fixture", "satcat", "retention-fixture", upstream.URL + "/satcat.csv"}
	first, err := PullWithSnapshots(ctx, db, provider, upstream.Client(), root, false)
	if err != nil {
		t.Fatal(err)
	}
	version.Store(2)
	second, err := PullWithSnapshots(ctx, db, provider, upstream.Client(), root, false)
	if err != nil {
		t.Fatal(err)
	}
	if first.SnapshotManifest == second.SnapshotManifest {
		t.Fatal("fixture did not create distinct captures")
	}
	for _, path := range []string{first.SnapshotManifest, second.SnapshotManifest} {
		s, _ := readSnapshot(path)
		s.ArchivedAt = old
		if err = atomicJSON(path, s); err != nil {
			t.Fatal(err)
		}
	}
	// An unrelated seed provider still retains its latest accepted input.
	omm, err := SaveSnapshot(root, "testdata/omm.ndjson", Snapshot{Provider: "seed-fixture", Kind: "omm", Source: "seed-fixture", Validation: "accepted", ArchivedAt: old})
	if err != nil {
		t.Fatal(err)
	}
	manual := filepath.Join(root, "manual.csv")
	os.WriteFile(manual, []byte("manual input"), 0600)
	var rowsBefore int
	db.QueryRow(ctx, "SELECT count(*) FROM enrichment_rows").Scan(&rowsBefore)
	preview, err := PruneSnapshots(ctx, db, root, c, false, now)
	if err != nil || len(preview.Eligible) != 1 || preview.RemovedBytes != 0 {
		t.Fatal(preview, err)
	}
	s, _ := readSnapshot(first.SnapshotManifest)
	if s.ExpiredAt != nil {
		t.Fatal("dry run changed capture")
	}
	// Shared reader locks prevent pruning across independent connections/replicas.
	reader, err := archiveShared(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = PruneSnapshots(ctx, db, root, c, true, now); err == nil {
		t.Fatal("pruned while another archive operation held its lock")
	}
	reader.Rollback(ctx)
	report, err := PruneSnapshots(ctx, db, root, c, true, now)
	if err != nil || report.ExpiredCaptures != 1 || report.RemovedPayloads != 1 {
		t.Fatal(report, err)
	}
	s, _ = readSnapshot(first.SnapshotManifest)
	if s.ExpiredAt == nil {
		t.Fatal("expiration not recorded")
	}
	if _, err = os.Stat(filepath.Join(filepath.Dir(first.SnapshotManifest), s.Payload)); !os.IsNotExist(err) {
		t.Fatal("expired payload still present", err)
	}
	if _, err = RevalidateSnapshot(ctx, db, first.SnapshotManifest); err == nil || !strings.Contains(err.Error(), "intentionally expired") {
		t.Fatal("expired capture not distinguished", err)
	}
	seeded, err := SeedSnapshots(ctx, db, root, "")
	if err != nil || len(seeded) != 2 {
		t.Fatal(seeded, err)
	}
	if _, err = os.Stat(omm); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(manual); err != nil {
		t.Fatal(err)
	}
	var rowsAfter int
	db.QueryRow(ctx, "SELECT count(*) FROM enrichment_rows").Scan(&rowsAfter)
	if rowsAfter != rowsBefore {
		t.Fatal("prune/seed changed retained source history", rowsBefore, rowsAfter)
	}
	unchanged, err := PullWithSnapshots(ctx, db, provider, upstream.Client(), root, false)
	if err != nil || unchanged.HTTPStatus != 304 || unchanged.Outcome != "unchanged" {
		t.Fatal(unchanged, err)
	}
	if requests.Load() != 3 {
		t.Fatal("cleanup triggered upstream requests", requests.Load())
	}
	again, err := PruneSnapshots(ctx, db, root, c, true, now)
	if err != nil || again.RemovedBytes != 0 || again.ExpiredCaptures != 0 {
		t.Fatal("cleanup not idempotent", again, err)
	}
	// Recover a crash after durable expiration but before unlink.
	pending := retentionFixture(t, root, "crash-fixture", "crash body", "rejected", old)
	s, _ = readSnapshot(pending)
	s.ExpiredAt = &now
	atomicJSON(pending, s)
	recovered, err := PruneSnapshots(ctx, db, root, c, true, now)
	if err != nil || recovered.RemovedPayloads != 1 {
		t.Fatal("interrupted deletion not recovered", recovered, err)
	}
	// Persisted scheduling survives restarts and atomically claims across replicas.
	if err = ConfigureRetention(ctx, db, root, c, now); err != nil {
		t.Fatal(err)
	}
	var next time.Time
	db.QueryRow(ctx, "SELECT next_run FROM snapshot_retention_state WHERE archive_root=$1", root).Scan(&next)
	if err = ConfigureRetention(ctx, db, root, c, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	var after time.Time
	db.QueryRow(ctx, "SELECT next_run FROM snapshot_retention_state WHERE archive_root=$1", root).Scan(&after)
	if !after.Equal(next) {
		t.Fatal("restart shifted cleanup schedule")
	}
	due := now.Add(25 * time.Hour)
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { errs <- RunRetentionDue(ctx, db, root, c, due) }()
	}
	for i := 0; i < 2; i++ {
		if err = <-errs; err != nil {
			t.Fatal(err)
		}
	}
	var started time.Time
	db.QueryRow(ctx, "SELECT last_started,next_run FROM snapshot_retention_state WHERE archive_root=$1", root).Scan(&started, &after)
	if started.Sub(due).Abs() > time.Millisecond || after.Sub(due.Add(24*time.Hour)).Abs() > time.Millisecond {
		t.Fatal("incorrect schedule claim", started, after)
	}
	// A timestamp in the past cannot claim a second cleanup after the first claim.
	if err = RunRetentionDue(ctx, db, root, c, due); err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 3 {
		t.Fatal("scheduled cleanup fetched provider data")
	}
}

func TestRetentionSharedPayloadDeletionIntegration(t *testing.T) {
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
	root := t.TempDir()
	now := time.Now().UTC()
	c := retentionPolicy()
	first := retentionFixture(t, root, "dedup-fixture", "shared bytes", "rejected", now.Add(-60*24*time.Hour))
	retentionFixture(t, root, "dedup-fixture", "shared bytes", "rejected", now.Add(-59*24*time.Hour))
	retentionFixture(t, root, "dedup-fixture", "shared bytes", "rejected", now)
	s, _ := readSnapshot(first)
	payload := filepath.Join(filepath.Dir(first), s.Payload)
	report, err := PruneSnapshots(ctx, db, root, c, true, now)
	if err != nil || report.ExpiredCaptures != 2 || report.RemovedPayloads != 0 || report.ReclaimableBytes != 0 {
		t.Fatal(report, err)
	}
	if _, err = os.Stat(payload); err != nil {
		t.Fatal("deleted body referenced by live capture", err)
	}
	c.Pins = []string{"dedup-fixture/" + filepath.Base(first)}
	if _, err = PruneSnapshots(ctx, db, root, c, true, now); err == nil {
		t.Fatal("pin restored expired capture")
	}
	c.Pins = nil
	report, err = PruneSnapshots(ctx, db, root, c, true, now.Add(20*24*time.Hour))
	if err != nil || report.ExpiredCaptures != 1 || report.RemovedPayloads != 1 || report.RemovedBytes != int64(len("shared bytes")) {
		t.Fatal("did not delete exactly one unreferenced shared body", report, err)
	}
}
