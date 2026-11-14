package catalog

import (
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5/pgxpool"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Run only against a disposable database: this test truncates the catalog.
func TestImportIntegration(t *testing.T) {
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
	if _, err = db.Exec(ctx, "TRUNCATE import_elements,elements,objects,imports RESTART IDENTITY CASCADE"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "snapshot.ndjson")
	save := func(s string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	save(valid + "\n")
	a, err := Import(ctx, db, path, "test")
	if err != nil || a.Records != 1 {
		t.Fatalf("import: %v %v", a, err)
	}
	b, err := Import(ctx, db, path, "test")
	if err != nil || !b.Duplicate || b.ID != a.ID {
		t.Fatalf("duplicate: %v %v", b, err)
	}
	if _, err = Import(ctx, db, path, "other-source"); err != nil {
		t.Fatal(err)
	}
	save(valid + "\n{broken\n")
	if _, err = Import(ctx, db, path, "invalid"); err == nil {
		t.Fatal("expected rollback")
	}
	var imports, elements, observations int
	_ = db.QueryRow(ctx, "SELECT count(*) FROM imports").Scan(&imports)
	_ = db.QueryRow(ctx, "SELECT count(*) FROM elements").Scan(&elements)
	_ = db.QueryRow(ctx, "SELECT count(*) FROM import_elements").Scan(&observations)
	if imports != 2 || elements != 1 || observations != 2 {
		t.Fatalf("counts: %d %d %d", imports, elements, observations)
	}
	save(strings.Replace(valid, "2026-11-13", "2026-11-12", 1) + "\n")
	if _, err = Import(ctx, db, path, "older"); err != nil {
		t.Fatal(err)
	}
	save(strings.Replace(valid, "15.5", "15.6", 1) + "\n")
	if _, err = Import(ctx, db, path, "revision"); err != nil {
		t.Fatal(err)
	}
	var historyCount int
	if err = db.QueryRow(ctx, "SELECT count(*) FROM elements").Scan(&historyCount); err != nil || historyCount != 3 {
		t.Fatalf("history: %d %v", historyCount, err)
	}
	records, err := Catalog(ctx, db)
	if err != nil || len(records) != 1 {
		t.Fatalf("catalog: %v %v", records, err)
	}
	if records[0].ElementID < 1 || len(records[0].ElementSHA256) != 64 || len(records[0].Sources) != 1 || records[0].Sources[0].Source != "revision" || len(records[0].Sources[0].SHA256) != 64 {
		t.Fatalf("missing exact element/source references: %+v", records[0])
	}
	var storedHash string
	if err = db.QueryRow(ctx, "SELECT sha256 FROM elements WHERE id=$1", records[0].ElementID).Scan(&storedHash); err != nil || storedHash != records[0].ElementSHA256 {
		t.Fatalf("element reference mismatch: %s %v", storedHash, err)
	}
	var latest map[string]any
	if err = json.Unmarshal(records[0].OMM, &latest); err != nil {
		t.Fatal(err)
	}
	if latest["MEAN_MOTION"] != 15.6 || !strings.HasPrefix(records[0].Epoch, "2026-11-13") {
		t.Fatalf("wrong latest revision: %v", latest)
	}
}
