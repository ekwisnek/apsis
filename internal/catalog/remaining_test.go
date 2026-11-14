package catalog

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestDeploymentSchedules(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "schedules.json")
	if disabled, err := LoadSchedules(""); err != nil || len(disabled.Tasks) != 0 {
		t.Fatal("development must be offline by default")
	}
	for _, tc := range []struct {
		json  string
		valid bool
	}{
		{`{"max_backoff":"168h","tasks":[{"provider":"satcat","interval":"24h"}]}`, true},
		{`{"max_backoff":"168h","tasks":[{"provider":"satcat","interval":"1h"}]}`, false},
		{`{"max_backoff":"168h","tasks":[{"provider":"omm-active","interval":"2h"}]}`, true},
		{`{"max_backoff":"168h","tasks":[{"provider":"unknown","interval":"24h"}]}`, false},
		{`{"max_backoff":"168h","tasks":[{"provider":"gcat","interval":"24h"},{"provider":"gcat","interval":"24h"}]}`, false},
		{`{"max_backoff":"1h","tasks":[{"provider":"gcat","interval":"24h"}]}`, false},
		{`{"max_backoff":"168h","typo":true,"tasks":[]}`, false},
	} {
		if err := os.WriteFile(path, []byte(tc.json), 0600); err != nil {
			t.Fatal(err)
		}
		_, err := LoadSchedules(path)
		if (err == nil) != tc.valid {
			t.Fatalf("%s: %v", tc.json, err)
		}
	}
	now := time.Now()
	if retry := parseRetryAfter("3600", now); retry == nil || !retry.Equal(now.Add(time.Hour)) {
		t.Fatal("Retry-After seconds")
	}
	if retry := parseRetryAfter(now.Add(time.Hour).UTC().Format(http.TimeFormat), now); retry == nil || !retry.After(now) {
		t.Fatal("Retry-After HTTP date")
	}
	if parseRetryAfter("bad", now) != nil {
		t.Fatal("invalid Retry-After")
	}
}

func TestDictionaryReaders(t *testing.T) {
	for _, tc := range []struct{ kind, input, code, name string }{
		{"satcat-owners", `<table><tr><th>Source Code</th><th>Source Description</th></tr><tr><td>US</td><td><a href="ignored">United States</a> &amp; partners</td></tr></table>`, "US", "United States & partners"},
		{"satcat-sites", "Code,Name\nTESTSITE,Test Launch Site\n", "TESTSITE", "Test Launch Site"},
		{"gcat-orgs", "# Updated fixture\n#Code\tName\tEName\nNRL\tLocal Name\tNaval Research Laboratory\n", "NRL", "Naval Research Laboratory"},
	} {
		var entries []dictionaryEntry
		err := readDictionary(strings.NewReader(tc.input), tc.kind, func(e dictionaryEntry) error { entries = append(entries, e); return nil })
		if err != nil || len(entries) != 1 || entries[0].Code != tc.code || entries[0].Name != tc.name {
			t.Fatalf("%+v %v", entries, err)
		}
	}
	if err := readDictionary(strings.NewReader("<html>error</html>"), "satcat-sites", func(dictionaryEntry) error { return nil }); err == nil {
		t.Fatal("accepted error page")
	}
}

func TestRemainingStoriesIntegration(t *testing.T) {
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
	if _, err = db.Exec(ctx, "TRUNCATE objects,imports,enrichment_imports,schedule_state RESTART IDENTITY CASCADE"); err != nil {
		t.Fatal(err)
	}
	if _, err = Import(ctx, db, "testdata/omm.ndjson", "synthetic-omm"); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	snapshot := now.Add(-24 * time.Hour)
	if _, err = ImportEnrichment(ctx, db, "testdata/satcat.csv", "satcat", "synthetic-satcat", snapshot); err != nil {
		t.Fatal(err)
	}
	if _, err = ImportEnrichment(ctx, db, "testdata/gcat.tsv", "gcat", "synthetic-gcat", snapshot); err != nil {
		t.Fatal(err)
	}
	observations, err := Enrichment(ctx, db, 25544, false)
	if err != nil {
		t.Fatal(err)
	}
	var primary, attached int64
	for _, o := range observations {
		if o.RecordKey == "S25544" {
			primary = o.ID
		}
		if o.RecordKey == "A00001" {
			attached = o.ID
		}
	}
	decide := func(id int64, action string) {
		t.Helper()
		if _, e := Decide(ctx, db, Decision{ObservationID: id, ObjectID: 25544, Action: action, Reviewer: "Test operator", Reason: "Synthetic evidence for this association"}); e != nil {
			t.Fatal(e)
		}
	}
	decide(primary, "reject")
	decide(attached, "approve")
	types, err := TypeIndex(ctx, db)
	if err != nil || !reflect.DeepEqual(types[25544], []string{"Component", "Payload"}) {
		t.Fatalf("classification after review: %v %v", types, err)
	}
	decide(attached, "reject")
	history, err := DecisionHistory(ctx, db, attached)
	if err != nil || len(history) != 2 || history[1].Action != "approve" {
		t.Fatalf("decision audit: %+v %v", history, err)
	}
	types, err = TypeIndex(ctx, db)
	if err != nil || !reflect.DeepEqual(types[25544], []string{"Payload"}) {
		t.Fatal(types, err)
	}
	facets, err := FacetIndex(ctx, db)
	if err != nil || !reflect.DeepEqual(facets[25544]["ownership"], []string{"TEST"}) || !reflect.DeepEqual(facets[25544]["launch_year"], []string{"1998"}) || !reflect.DeepEqual(facets[25544]["operational_status"], []string{"Operational"}) || len(facets[25544]["owner"]) != 0 {
		t.Fatalf("filter facets include rejected facts or incorrect year/status: %v %v", facets, err)
	}
	path := filepath.Join(t.TempDir(), "dictionary.csv")
	if err = os.WriteFile(path, []byte("Code,Name\nTEST,Test Ownership Organization\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = ImportDictionary(ctx, db, path, "satcat-owners", "synthetic-dictionary", snapshot); err != nil {
		t.Fatal(err)
	}
	if repeated, e := ImportDictionary(ctx, db, path, "satcat-owners", "synthetic-dictionary", snapshot); e != nil || !repeated.Duplicate {
		t.Fatal(repeated, e)
	}
	observations, err = Enrichment(ctx, db, 25544, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range observations {
		if o.Kind == "satcat" && (len(o.Names["ownership"]) != 1 || o.Names["ownership"][0].Name != "Test Ownership Organization" || o.Fields["ownership"] != "TEST") {
			t.Fatal(o)
		}
	}
	// New source revisions need new decisions; old decisions remain auditable.
	if err = os.WriteFile(path, []byte(strings.Replace(gcatFixture, "Synthetic GCAT station", "Updated synthetic station", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = ImportEnrichment(ctx, db, path, "gcat", "synthetic-gcat", now); err != nil {
		t.Fatal(err)
	}
	if _, err = Decide(ctx, db, Decision{ObservationID: attached, ObjectID: 25544, Action: "approve", Reviewer: "Test operator", Reason: "Old revision"}); err == nil {
		t.Fatal("accepted superseded observation")
	}
	c := ScheduleConfig{Backoff: 168 * time.Hour, Tasks: []ScheduleTask{{Provider: "satcat", Every: 24 * time.Hour}}}
	if err = ConfigureSchedules(ctx, db, c, now); err != nil {
		t.Fatal(err)
	}
	calls := 0
	runner := func(context.Context, *pgxpool.Pool, Provider, *http.Client) (PullResult, error) {
		calls++
		retry := now.Add(72 * time.Hour)
		return PullResult{HTTPStatus: 429, RetryAfter: &retry}, errors.New("synthetic rate limit")
	}
	if err = RunDue(ctx, db, c, now, runner); err != nil || calls != 0 {
		t.Fatal("task must not pull at first deployment", err, calls)
	}
	if err = RunDue(ctx, db, c, now.Add(24*time.Hour), runner); err != nil || calls != 1 {
		t.Fatal(err, calls)
	}
	var halted bool
	var next time.Time
	if err = db.QueryRow(ctx, "SELECT halted,next_run FROM schedule_state WHERE provider='satcat'").Scan(&halted, &next); err != nil || !halted || next.Before(now.Add(72*time.Hour)) {
		t.Fatal(halted, next, err)
	}
	if err = RunDue(ctx, db, c, now.Add(96*time.Hour), runner); err != nil || calls != 1 {
		t.Fatal("halted provider retried", err, calls)
	}
	if err = ResumeSchedule(ctx, db, "satcat"); err != nil {
		t.Fatal(err)
	}
	// Latest OMM stays separate from all metadata and review updates.
	records, err := Catalog(ctx, db)
	if err != nil || len(records) != 2 {
		t.Fatal(len(records), err)
	}
}
