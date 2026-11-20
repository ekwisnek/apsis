package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func discosFixture(t *testing.T) []byte {
	t.Helper()
	raw, e := os.ReadFile("testdata/discos-page.json")
	if e != nil {
		t.Fatal(e)
	}
	return raw
}
func discosTestDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	connection := os.Getenv("APSIS_TEST_DATABASE_URL")
	if connection == "" {
		t.Skip("APSIS_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	root, e := pgxpool.New(ctx, connection)
	if e != nil {
		t.Fatal(e)
	}
	schema := fmt.Sprintf("discos_%d", time.Now().UnixNano())
	if _, e = root.Exec(ctx, "CREATE SCHEMA "+schema); e != nil {
		t.Fatal(e)
	}
	config, e := pgxpool.ParseConfig(connection)
	if e != nil {
		t.Fatal(e)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	db, e := pgxpool.NewWithConfig(ctx, config)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close(); root.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); root.Close() })
	if e = Migrate(ctx, db); e != nil {
		t.Fatal(e)
	}
	return db
}
func discosTestConfig(t *testing.T) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "discos.json")
	if e := os.WriteFile(path, []byte(`{"request_interval":"1s","max_wait":"1s","max_pages":3}`), 0600); e != nil {
		t.Fatal(e)
	}
	t.Setenv("ESA_DISCOS_TOKEN", "synthetic-secret-token")
	t.Setenv("APSIS_DISCOS_CONFIG_FILE", path)
}
func TestDISCOSParsingAndBands(t *testing.T) {
	raw := discosFixture(t)
	page, e := parseDiscosPage(raw)
	if e != nil {
		t.Fatal(e)
	}
	mass, size := discosBands(page.Data[0])
	if mass != "1,000–<10,000 kg" || size != "10 m or more" {
		t.Fatal(mass, size)
	}
	mass, size = discosBands(page.Data[2])
	if mass != "Unknown" || size != "Unknown" {
		t.Fatal("unknown dimensions invented")
	}
	for _, invalid := range []string{"null", "{}", string(raw) + "{}", strings.Replace(string(raw), "1234.567", "-1", 1), strings.Replace(string(raw), "25544", "25544.5", 1), strings.Replace(string(raw), `"type":"object"`, `"type":"launch"`, 1), strings.Replace(string(raw), `"pageSize":100`, `"pageSize":101`, 1)} {
		if _, e := parseDiscosPage([]byte(invalid)); e == nil {
			t.Fatal("invalid source accepted")
		}
	}
	// No credential or path from an upstream pagination link can choose a new destination.
	page.Meta.Pagination.TotalPages = 2
	current := "https://discosweb.esoc.esa.int/api/objects?page[number]=1"
	for _, link := range []string{"https://evil.invalid/api/objects?page[number]=2", "http://discosweb.esoc.esa.int/api/objects?page[number]=2", "/api/files?page[number]=2", "?page[number]=1", "?page[number]=3", "?page[number]=2&page[size]=101", "?page[number]=2&token=secret", "?page[number]=2&fields[object]=name,mission", "?page[number]=2&fields[object]=", "?page[number]=2&fields[object]=mass&fields[object]=name", "?page[number]=2&page[number]=3"} {
		page.Links["next"], _ = json.Marshal(link)
		if _, e := discosNextURL(current, page); e == nil {
			t.Fatal("unsafe next link", link)
		}
	}
	page.Links["next"] = json.RawMessage(`{"href":"/api/objects?page[number]=2"}`)
	next, e := discosNextURL(current, page)
	if e != nil || !strings.Contains(next, "page%5Bsize%5D=100") {
		t.Fatal(next, e)
	}
	parsed, e := url.Parse(next)
	if e != nil || parsed.Query().Get("fields[object]") != "cosparId,satno,mass,width,height,depth,diameter,span" {
		t.Fatal("sparse fieldset lost when next link omits it", next, e)
	}
	page.Links["next"], _ = json.Marshal("?page[number]=2&fields[object]=" + discosObjectFields)
	if _, e = discosNextURL(current, page); e != nil {
		t.Fatal("valid echoed sparse fieldset rejected", e)
	}
	page.Links["next"] = json.RawMessage(`null`)
	if _, e = discosNextURL(current, page); e == nil {
		t.Fatal("partial collection accepted")
	}
}

func TestDISCOSImportPrivacyAndHistory(t *testing.T) {
	db := discosTestDB(t)
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "private.json")
	save := func(pages [][]byte, at time.Time) (ImportResult, error) {
		t.Helper()
		raw, _ := json.Marshal(discosArchive{discosArchiveFormat, pages})
		if e := os.WriteFile(path, raw, 0600); e != nil {
			t.Fatal(e)
		}
		return ImportSnapshot(ctx, db, path, "discos", "synthetic-discos", at)
	}
	first, e := save([][]byte{discosFixture(t)}, time.Now().Add(-time.Hour))
	if e != nil {
		t.Fatal(e)
	}
	repeated, e := save([][]byte{discosFixture(t)}, time.Now())
	if e != nil || !repeated.Duplicate || first.ID != repeated.ID {
		t.Fatal("duplicate import", e)
	}
	// Establish a catalog designator for the exact NORAD association.
	if _, e = db.Exec(ctx, `INSERT INTO objects(norad_id) VALUES(25544); INSERT INTO elements(norad_id,epoch,payload,sha256) VALUES(25544,now(),'{"OBJECT_ID":"1998-067A"}','synthetic')`); e != nil {
		t.Fatal(e)
	}
	summary, e := DISCOSObjectSummary(ctx, db, 25544)
	if e != nil || len(summary.Profiles) != 1 || summary.IdentityConflicts != 1 {
		t.Fatal(summary, e)
	}
	public, _ := json.Marshal(summary)
	for _, private := range []string{"1234.567", "12.345", "900001", "SYNTHETIC PRIVATE ORIGINAL", `"properties"`, `"shape"`, `"cosparId"`} {
		if bytes.Contains(public, []byte(private)) {
			t.Fatal("private source data leaked", private)
		}
	}
	if !bytes.Contains(public, []byte("We acknowledge ESA's efforts")) {
		t.Fatal("portable attribution missing")
	}
	var mixed int
	if e = db.QueryRow(ctx, "SELECT (SELECT count(*) FROM enrichment_rows)+(SELECT count(*) FROM analysis_rows)").Scan(&mixed); e != nil || mixed != 0 {
		t.Fatal("restricted source entered public/fused tables", mixed, e)
	}
	var page map[string]any
	json.Unmarshal(discosFixture(t), &page)
	page["data"] = []any{}
	empty, _ := json.Marshal(page)
	newer, e := save([][]byte{empty}, time.Now())
	if e != nil || newer.ID == first.ID {
		t.Fatal(e)
	}
	summary, e = DISCOSObjectSummary(ctx, db, 25544)
	if e != nil || len(summary.Profiles) != 0 {
		t.Fatal("old records resurrected after replacement", e)
	}
	var retained int
	if e = db.QueryRow(ctx, "SELECT count(*) FROM discos_records WHERE import_id=$1", first.ID).Scan(&retained); e != nil || retained != 3 {
		t.Fatal("history lost", e)
	}
	page["links"] = map[string]any{"next": "/api/objects?page[number]=2"}
	page["meta"] = map[string]any{"pagination": map[string]int{"totalPages": 2, "currentPage": 1, "pageSize": 100}}
	partial, _ := json.Marshal(page)
	if _, e = save([][]byte{partial}, time.Now()); e == nil {
		t.Fatal("partial offline archive accepted")
	}
	var imports int
	if e = db.QueryRow(ctx, "SELECT count(*) FROM enrichment_imports").Scan(&imports); e != nil || imports != 2 {
		t.Fatal("failed import not atomic", imports, e)
	}
}

func TestDISCOSArchiveBoundsStillEnforced(t *testing.T) {
	response := &http.Response{Body: io.NopCloser(strings.NewReader(strings.Repeat("x", (4<<20)+1)))}
	result := PullResult{}
	archive, _, e := collectDiscos(context.Background(), nil, nil, response, discosURL, discosConfig{MaxPages: 2000}, &result)
	if e == nil || archive != nil || result.Reason != "response_too_large" {
		t.Fatal("oversized page bypassed archive safety", result, e)
	}
}

func TestDISCOSPaginatedPullAndBudget(t *testing.T) {
	db := discosTestDB(t)
	discosTestConfig(t)
	ctx := context.Background()
	var calls atomic.Int32
	var first map[string]any
	json.Unmarshal(discosFixture(t), &first)
	first["links"] = map[string]any{"next": "/api/objects?page[number]=2"}
	first["meta"] = map[string]any{"pagination": map[string]int{"totalPages": 2, "currentPage": 1, "pageSize": 100}}
	var second map[string]any
	json.Unmarshal(discosFixture(t), &second)
	second["data"] = []any{}
	second["meta"] = map[string]any{"pagination": map[string]int{"totalPages": 2, "currentPage": 2, "pageSize": 100}}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer synthetic-secret-token" || r.Header.Get("DiscosWeb-Api-Version") != "2" || r.URL.Query().Get("page[size]") != "100" || r.URL.Query().Get("fields[object]") != "cosparId,satno,mass,width,height,depth,diameter,span" {
			t.Error("missing API contract headers/size/sparse fieldset")
		}
		w.Header().Set("Content-Type", "application/vnd.api+json")
		if r.URL.Query().Get("page[number]") == "2" {
			json.NewEncoder(w).Encode(second)
		} else {
			json.NewEncoder(w).Encode(first)
		}
	}))
	defer upstream.Close()
	root := t.TempDir()
	provider := Provider{"discos-objects", "discos", "synthetic-discos", strings.Replace(discosURL, "https://discosweb.esoc.esa.int", upstream.URL, 1)}
	started := time.Now()
	result, e := PullWithSnapshots(ctx, db, provider, upstream.Client(), root, false)
	if e != nil || result.Outcome != "imported" || result.Records != 3 || calls.Load() != 2 || time.Since(started) < time.Second {
		t.Fatalf("paginated import: %+v %v calls %d", result, e, calls.Load())
	}
	snapshot, e := readSnapshot(result.SnapshotManifest)
	if e != nil || snapshot.Distribution != "private-source-material-no-redistribution" || snapshot.Attribution == nil {
		t.Fatal("private archive metadata", snapshot, e)
	}
	stat, e := os.Stat(filepath.Join(filepath.Dir(result.SnapshotManifest), snapshot.Payload))
	if e != nil || stat.Mode().Perm() != 0600 {
		t.Fatal("raw payload permissions", e)
	}
	stat, e = os.Stat(filepath.Dir(result.SnapshotManifest))
	if e != nil || stat.Mode().Perm() != 0700 {
		t.Fatal("raw directory permissions", e)
	}
	repeated, e := PullWithSnapshots(ctx, db, provider, upstream.Client(), root, true)
	if e != nil || repeated.Outcome != "available" || calls.Load() != 2 {
		t.Fatal("backfill made another request", repeated, e)
	}
	// Resume/restarts cannot discard a server-supplied account window.
	until := time.Now().Add(48 * time.Hour)
	if _, e = db.Exec(ctx, "UPDATE discos_request_state SET next_eligible=$1", until); e != nil {
		t.Fatal(e)
	}
	if e = ResumeSchedule(ctx, db, "discos-objects"); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec(ctx, "UPDATE pull_runs SET started_at=now()-interval '2 days'"); e != nil {
		t.Fatal(e)
	}
	blocked, e := PullWithSnapshots(ctx, db, provider, upstream.Client(), root, false)
	if e != nil || blocked.Reason != "rate_limit" || calls.Load() != 2 || blocked.RunID != 0 {
		t.Fatal("persisted quota bypassed", blocked, e)
	}
	t.Setenv("ESA_DISCOS_TOKEN", "")
	blocked, e = PullWithSnapshots(ctx, db, provider, upstream.Client(), root, false)
	if e != nil || blocked.Reason != "not_configured" || calls.Load() != 2 {
		t.Fatal("missing credential did not fail closed", e)
	}
}

func TestDISCOSPageFailureKeepsCatalog(t *testing.T) {
	for _, test := range []struct {
		name     string
		status   int
		redirect bool
	}{{"quota", 429, false}, {"unauthorized", 401, false}, {"redirect", 302, true}} {
		t.Run(test.name, func(t *testing.T) {
			db := discosTestDB(t)
			discosTestConfig(t)
			var calls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Content-Type", "application/vnd.api+json")
				w.Header().Set("Retry-After", "3600")
				w.Header().Set("X-RateLimit-Remaining", "0")
				w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(time.Now().Add(2*time.Hour).Unix(), 10))
				if test.redirect {
					w.Header().Set("Location", "http://example.invalid/private")
				}
				w.WriteHeader(test.status)
				w.Write([]byte(`{"errors":[{"detail":"SYNTHETIC PRIVATE ERROR"}]}`))
			}))
			defer upstream.Close()
			result, e := PullWithSnapshots(context.Background(), db, Provider{"discos-objects", "discos", "synthetic", upstream.URL + "/api/objects?page[number]=1"}, upstream.Client(), t.TempDir(), false)
			if e == nil || !result.Halted || result.HTTPStatus != test.status || calls.Load() != 1 {
				t.Fatal("HTTP failure did not stop", result, e)
			}
			history, e := PullHistoryForProvider(context.Background(), db, "discos-objects")
			if e != nil {
				t.Fatal(e)
			}
			raw, _ := json.Marshal(history)
			if bytes.Contains(raw, []byte("SYNTHETIC PRIVATE ERROR")) || bytes.Contains(raw, []byte("synthetic-secret-token")) || !bytes.Contains(raw, []byte("credential_bearing_request")) {
				t.Fatal("private diagnostics escaped")
			}
			next, e := discosNext(context.Background(), db)
			if e != nil || next.Before(time.Now().Add(119*time.Minute)) {
				t.Fatal("server reset not persisted", next, e)
			}
		})
	}
}

func TestDISCOSInterruptedCollectionAndConcurrentPull(t *testing.T) {
	db := discosTestDB(t)
	discosTestConfig(t)
	ctx := context.Background()
	archive, _ := json.Marshal(discosArchive{discosArchiveFormat, [][]byte{discosFixture(t)}})
	path := filepath.Join(t.TempDir(), "baseline.json")
	if e := os.WriteFile(path, archive, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := ImportDISCOS(ctx, db, path, "synthetic", time.Now().Add(-time.Hour)); e != nil {
		t.Fatal(e)
	}
	var first map[string]any
	json.Unmarshal(discosFixture(t), &first)
	first["links"] = map[string]any{"next": "/api/objects?page[number]=2"}
	first["meta"] = map[string]any{"pagination": map[string]int{"totalPages": 2, "currentPage": 1, "pageSize": 100}}
	entered, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/vnd.api+json")
		if r.URL.Query().Get("page[number]") == "1" {
			close(entered)
			<-release
			json.NewEncoder(w).Encode(first)
			return
		}
		w.Header().Set("Retry-After", "7200")
		w.WriteHeader(429)
		w.Write([]byte(`{"errors":[{"detail":"PRIVATE SECOND PAGE ERROR"}]}`))
	}))
	defer upstream.Close()
	provider := Provider{"discos-objects", "discos", "synthetic", upstream.URL + "/api/objects?page[number]=1"}
	root := t.TempDir()
	type outcome struct {
		result PullResult
		err    error
	}
	finished := make(chan outcome, 1)
	go func() {
		r, e := PullWithSnapshots(ctx, db, provider, upstream.Client(), root, false)
		finished <- outcome{r, e}
	}()
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("first request did not begin")
	}
	busy, e := PullWithSnapshots(ctx, db, provider, upstream.Client(), root, false)
	close(release)
	if e == nil || busy.Reason != "provider_busy" || busy.RunID != 0 {
		t.Fatal("concurrent pull not locked", busy, e)
	}
	out := <-finished
	if out.err == nil || out.result.HTTPStatus != 429 || out.result.Reason != "http_error" || !out.result.Halted || calls.Load() != 2 {
		t.Fatal("second-page failure lost", out, calls.Load())
	}
	var count int
	if e = db.QueryRow(ctx, "SELECT count(*) FROM enrichment_imports WHERE kind='discos'").Scan(&count); e != nil || count != 1 {
		t.Fatal("partial replacement imported", count, e)
	}
	summary, e := DISCOSObjectSummary(ctx, db, 25544)
	if e != nil || len(summary.Profiles) != 2 {
		t.Fatal("last complete snapshot lost", summary, e)
	}
	history, e := PullHistory(ctx, db)
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := json.Marshal(history)
	if bytes.Contains(raw, []byte("PRIVATE SECOND PAGE ERROR")) {
		t.Fatal("later authenticated error body leaked")
	}
	if paths, _ := filepath.Glob(filepath.Join(root, "discos-objects", "*.manifest.json")); len(paths) != 0 {
		t.Fatal("partial collection archived as complete")
	}
}
