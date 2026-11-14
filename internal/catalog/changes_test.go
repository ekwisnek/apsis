package catalog

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestChangesIntegration(t *testing.T) {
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
	if _, err = db.Exec(ctx, "TRUNCATE imports,objects,enrichment_imports RESTART IDENTITY CASCADE"); err != nil {
		t.Fatal(err)
	}
	since := time.Now().Add(-time.Minute)
	path := filepath.Join(t.TempDir(), "elements.ndjson")
	add := func(payload, source string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(payload+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Import(ctx, db, path, source); err != nil {
			t.Fatal(err)
		}
	}
	add(valid, "alpha")
	add(valid, "beta")
	digest, err := Changes(ctx, db, since, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if digest.Total != 0 || digest.Baselines != 2 {
		t.Fatalf("initial snapshots: %+v", digest)
	}
	if len(digest.Snapshots) != 2 {
		t.Fatalf("baseline snapshot evidence missing: %+v", digest.Snapshots)
	}
	cutoff := time.Now()
	// Revisions at the same epoch are changes; a different source is a baseline.
	revised := strings.Replace(valid, "15.5", "15.6", 1)
	add(revised, "alpha")
	add(revised, "alpha")
	// A snapshot containing a different object must record addition and absence.
	add(strings.Replace(valid, "25544", "25545", 1), "alpha")
	digest, err = Changes(ctx, db, since, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	narrowed, err := Changes(ctx, db, cutoff, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if narrowed.Total != 3 || narrowed.Baselines != 0 || len(narrowed.Snapshots) != 3 {
		t.Fatalf("comparison must retain the preceding snapshot as evidence: %+v", narrowed)
	}
	counts := map[string]int{}
	for _, change := range digest.Changes {
		counts[change.Kind]++
		if change.Kind != "baseline" && (change.PreviousSHA256 == "" || change.SHA256 == "") {
			t.Fatal("missing source provenance")
		}
	}
	if digest.Total != 3 || counts["elements"] != 1 || counts["added"] != 1 || counts["absent"] != 1 {
		t.Fatalf("unexpected changes: %+v %+v", counts, digest)
	}
	empty, err := Changes(ctx, db, time.Now().Add(time.Second), time.Now().Add(2*time.Second))
	if err != nil || empty.Total != 0 || len(empty.Changes) != 0 {
		t.Fatalf("empty window: %+v %v", empty, err)
	}
	// Validate metadata deltas and exclusion of uncertain identities.
	_, err = db.Exec(ctx, `INSERT INTO enrichment_imports(kind,source,filename,sha256,observed_at) VALUES ('satcat','metadata-test','a','a',now()),('satcat','metadata-test','b','b',now());
 INSERT INTO enrichment_rows(import_id,row_number,record_key,norad_id,designator,fields,payload,caution)
 SELECT id,1,'25544',25544,'','{"ownership":"US"}','{}','' FROM enrichment_imports WHERE sha256='a';
 INSERT INTO enrichment_rows(import_id,row_number,record_key,norad_id,designator,fields,payload,caution)
 SELECT id,1,'25544',25544,'','{"ownership":"CA"}','{}','' FROM enrichment_imports WHERE sha256='b'`)
	if err != nil {
		t.Fatal(err)
	}
	digest, err = Changes(ctx, db, since, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range digest.Changes {
		if c.Kind == "metadata" {
			found = true
			if string(c.Before) != `{"ownership": "US"}` || string(c.After) != `{"ownership": "CA"}` {
				t.Fatalf("wrong fields: %+v", c)
			}
		}
	}
	if !found {
		t.Fatal("metadata change missing")
	}
	// A newly cautioned record still exists in the source. It must not create
	// a false absence or an automatically accepted metadata change.
	_, err = db.Exec(ctx, `INSERT INTO enrichment_imports(kind,source,filename,sha256,observed_at) VALUES ('satcat','metadata-test','c','c',now());
 INSERT INTO enrichment_rows(import_id,row_number,record_key,norad_id,designator,fields,payload,caution)
 SELECT id,1,'25544',25544,'','{"ownership":"FR"}','{}','Uncertain identity' FROM enrichment_imports WHERE sha256='c'`)
	if err != nil {
		t.Fatal(err)
	}
	digest, err = Changes(ctx, db, since, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range digest.Changes {
		if c.SHA256 == "c" {
			t.Fatalf("uncertain row emitted a change: %+v", c)
		}
	}

}
