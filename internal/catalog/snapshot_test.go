package catalog

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestRawSnapshotIntegrity(t *testing.T) {
	root := t.TempDir()
	raw := filepath.Join(t.TempDir(), "raw.csv")
	input := []byte("Code,Name\r\nTEST,\"Name, with punctuation\"\r\n")
	if err := os.WriteFile(raw, input, 0600); err != nil {
		t.Fatal(err)
	}
	path, err := SaveSnapshot(root, raw, Snapshot{Provider: "test-provider", Kind: "satcat-owners", Source: "test", Origin: "existing-local", Validation: "accepted"})
	if err != nil {
		t.Fatal(err)
	}
	s, err := readSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	payload := filepath.Join(filepath.Dir(path), s.Payload)
	archived, err := os.ReadFile(payload)
	if err != nil || !bytes.Equal(input, archived) {
		t.Fatal("raw bytes changed", err)
	}
	if err = validatePayload(path, s); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(payload, []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = validatePayload(path, s); err == nil {
		t.Fatal("accepted modified raw data")
	}
	if _, err = SaveSnapshot(root, raw, s); err == nil {
		t.Fatal("overwrote a corrupted existing payload")
	}
	if _, err = SaveSnapshot(root, raw, Snapshot{Provider: "../escape", Kind: "satcat", Source: "test"}); err == nil {
		t.Fatal("accepted path traversal")
	}
}

func TestSnapshotSeedIntegration(t *testing.T) {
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
	root := t.TempDir()
	ommPath, err := SaveSnapshot(root, "testdata/omm.ndjson", Snapshot{Provider: "omm-fixture", Kind: "omm", Source: "test-omm", Origin: "existing-local", Validation: "accepted"})
	if err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path == "/bad" {
			fmt.Fprint(w, "<html>upstream error page</html>")
			return
		}
		w.Header().Set("ETag", `"fixture"`)
		fmt.Fprint(w, satcatFixture)
	}))
	defer upstream.Close()
	provider := Provider{"snapshot-fixture", "satcat", "test-satcat", upstream.URL + "/satcat.csv"}
	captured, err := PullWithSnapshots(ctx, db, provider, upstream.Client(), root, false)
	if err != nil {
		t.Fatal(err)
	}
	if captured.SnapshotManifest == "" {
		t.Fatal("pull did not archive response")
	}
	metadata, err := readSnapshot(captured.SnapshotManifest)
	if err != nil || metadata.Validation != "accepted" {
		t.Fatal(metadata, err)
	}
	original, err := os.ReadFile(filepath.Join(filepath.Dir(captured.SnapshotManifest), metadata.Payload))
	if err != nil || string(original) != satcatFixture {
		t.Fatal("response bytes reconstructed or changed", err)
	}
	// An explicit missing-response backfill cannot repeatedly refresh a provider.
	available, err := PullWithSnapshots(ctx, db, provider, upstream.Client(), root, true)
	if err != nil || available.Outcome != "available" || requests.Load() != 1 {
		t.Fatal(available, requests.Load(), err)
	}
	seeded, err := SeedSnapshots(ctx, db, root, "")
	if err != nil || len(seeded) != 2 {
		t.Fatal(seeded, err)
	}
	repeated, err := SeedSnapshots(ctx, db, root, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range repeated {
		if r.Import == nil || !r.Import.Duplicate {
			t.Fatal("repeat seed is not idempotent", r)
		}
	}
	if requests.Load() != 1 {
		t.Fatal("offline seed contacted a provider")
	}
	provider.Name = "rejected-fixture"
	provider.URL = upstream.URL + "/bad"
	failed, err := PullWithSnapshots(ctx, db, provider, upstream.Client(), root, false)
	if err == nil {
		t.Fatal("invalid source imported")
	}
	bad, e := readSnapshot(failed.SnapshotManifest)
	if e != nil || bad.Validation != "rejected" {
		t.Fatal(bad, e)
	}
	seeded, err = SeedSnapshots(ctx, db, root, "")
	if err != nil || len(seeded) != 3 {
		t.Fatal(seeded, err)
	}
	for _, r := range seeded {
		if r.Validation == "rejected" && r.Import != nil {
			t.Fatal("rejected raw data was seeded")
		}
	}
	// Hash checks happen for the whole chosen archive before importing any file.
	omm, err := readSnapshot(ommPath)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(filepath.Dir(ommPath), omm.Payload), []byte("modified"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = SeedSnapshots(ctx, db, root, ""); err == nil {
		t.Fatal("accepted corrupt seed bundle")
	}
}
