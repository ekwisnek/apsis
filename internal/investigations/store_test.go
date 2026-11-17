package investigations

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"apsis/internal/auth"
	"apsis/internal/catalog"
	"github.com/jackc/pgx/v5/pgxpool"
)

const fixture = `{"format":"apsis-investigation","version":1,"id":"saved-fixture","title":"Private study","notes":"Personal notes","created_at":"2026-11-16T00:00:00Z","updated_at":"2026-11-16T00:00:00Z","runs":[{"id":"run-1","mode":"captured","snapshot":{"tool":"history","engine":"apsis-history/1","started_at":"2026-11-16T00:00:00Z","completed_at":"2026-11-16T00:01:00Z","inputs":{},"evidence":{}}}]}`

func TestValidate(t *testing.T) {
	if _, err := Validate([]byte(fixture)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		strings.Replace(fixture, `"version":1`, `"version":2`, 1),
		strings.Replace(fixture, `"title":"Private study"`, `"title":""`, 1),
		strings.Replace(fixture, `"id":"saved-fixture"`, `"id":"../bad"`, 1),
		strings.Replace(fixture, `"mode":"captured"`, `"mode":"other"`, 1),
		strings.Replace(fixture, `"tool":"history"`, `"tool":"unknown"`, 1),
		strings.Replace(fixture, `"inputs":{}`, `"inputs":null`, 1),
		strings.Replace(fixture, `"evidence":{}`, `"evidence":[]`, 1),
		strings.Replace(fixture, `"mode":"captured"`, `"mode":"latest","derived_from":"missing"`, 1),
		strings.Replace(fixture, `"notes":"Personal notes"`, `"notes":"x","notes":"ambiguous"`, 1),
		strings.Replace(fixture, `"inputs":{}`, `"inputs":{"__proto__":{}}`, 1),
		strings.Replace(fixture, `"inputs":{}`, `"inputs":{"deep":`+strings.Repeat("[", 101)+"0"+strings.Repeat("]", 101)+`}`, 1),
		strings.Replace(fixture, `"inputs":{}`, `"inputs":{"n":1e1000000}`, 1),
		strings.Replace(fixture, `"notes":"Personal notes"`, `"notes":"\u0000"`, 1),
		strings.Replace(fixture, `"title":"Private study"`, `"title":"`+strings.Repeat("🌎", 101)+`"`, 1),
		fixture + ` {}`, `null`, string([]byte{0xff}),
	} {
		if _, err := Validate([]byte(bad)); err == nil {
			t.Fatalf("accepted invalid document: %.100s", bad)
		}
	}
	var doc map[string]any
	json.Unmarshal([]byte(fixture), &doc)
	run := doc["runs"].([]any)[0]
	doc["runs"] = []any{run, run}
	raw, _ := json.Marshal(doc)
	if _, err := Validate(raw); err == nil {
		t.Fatal("accepted duplicate runs")
	}
}
func TestRevisionPreconditions(t *testing.T) {
	valid := `"` + strings.Repeat("a", 32) + `"`
	if got, err := Preconditions(valid); err != nil || got != strings.Repeat("a", 32) {
		t.Fatal(got, err)
	}
	for _, bad := range []string{"", "*", `W/` + valid, strings.Repeat("a", 32), `"0"`, valid + "," + valid} {
		if _, err := Preconditions(bad); err == nil {
			t.Fatal("accepted unsafe precondition", bad)
		}
	}
}
func TestPrivateStorageIntegration(t *testing.T) {
	url := os.Getenv("APSIS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("APSIS_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	root, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	schema := fmt.Sprintf("saved_test_%d", time.Now().UnixNano())
	if _, err = root.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer root.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
	config, _ := pgxpool.ParseConfig(url)
	config.ConnConfig.RuntimeParams["search_path"] = schema
	db, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = catalog.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	admin, err := auth.Bootstrap(ctx, db, "admin", "saved investigation administrator password")
	if err != nil {
		t.Fatal(err)
	}
	user, err := auth.Manage(ctx, db, admin.ID, 0, "analyst", auth.Analyst, false, "saved investigation analyst password")
	if err != nil {
		t.Fatal(err)
	}
	// Fixture setup clears the required first password change, not application code.
	db.Exec(ctx, "UPDATE app_users SET must_change_password=false WHERE id=$1", user.ID)
	limits := Limits{Count: 10, Bytes: 1 << 20}
	raw := []byte(fixture)
	saved, err := Save(ctx, db, user.ID, raw, "", limits)
	if err != nil {
		t.Fatal(err)
	}
	if saved.ID != "saved-fixture" || saved.RunCount != 1 || !RevisionPattern.MatchString(saved.Revision) {
		t.Fatal(saved)
	}
	list, err := List(ctx, db, admin.ID)
	if err != nil || len(list) != 0 {
		t.Fatal("administrator saw someone else's work", list, err)
	}
	if _, err = Get(ctx, db, admin.ID, saved.ID); err != ErrNotFound {
		t.Fatal("cross-owner read", err)
	}
	if _, err = Save(ctx, db, admin.ID, raw, saved.Revision, limits); err != ErrNotFound {
		t.Fatal("cross-owner update", err)
	}
	if err = Delete(ctx, db, admin.ID, saved.ID, saved.Revision); err != ErrNotFound {
		t.Fatal("cross-owner delete", err)
	}
	got, err := Get(ctx, db, user.ID, saved.ID)
	if err != nil || string(got.Document) != fixture {
		t.Fatal("stored evidence changed", err)
	}
	// Duplicate creates cannot overwrite, and exactly one competing update wins.
	if _, err = Save(ctx, db, user.ID, raw, "", limits); err != ErrConflict {
		t.Fatal("duplicate create overwrote work", err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, e := Save(ctx, db, user.ID, raw, saved.Revision, limits); results <- e }()
	}
	wg.Wait()
	close(results)
	success, conflict := 0, 0
	for e := range results {
		if e == nil {
			success++
		} else if e == ErrConflict {
			conflict++
		} else {
			t.Fatal(e)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatal("concurrent edits not protected", success, conflict)
	}
	latest, _ := Get(ctx, db, user.ID, saved.ID)
	if err = Delete(ctx, db, user.ID, saved.ID, saved.Revision); err != ErrConflict {
		t.Fatal("stale delete removed new work", err)
	}
	if err = Delete(ctx, db, user.ID, saved.ID, latest.Revision); err != nil {
		t.Fatal(err)
	}
	recreated, err := Save(ctx, db, user.ID, raw, "", limits)
	if err != nil {
		t.Fatal(err)
	}
	if recreated.Revision == saved.Revision {
		t.Fatal("recreated record reused revision")
	}
	if _, err = Save(ctx, db, user.ID, raw, latest.Revision, limits); err != ErrConflict {
		t.Fatal("old revision updated recreated record", err)
	}
	// Quotas apply to a whole account, including concurrent creates.
	second := []byte(strings.Replace(fixture, "saved-fixture", "second", 1))
	if _, err = Save(ctx, db, user.ID, second, "", Limits{Count: 1, Bytes: 1 << 20}); err != ErrQuota {
		t.Fatal("count limit ignored", err)
	}
	if _, err = Save(ctx, db, user.ID, raw, recreated.Revision, Limits{Count: 10, Bytes: 1}); err != ErrQuota {
		t.Fatal("byte limit ignored", err)
	}
	if err = auth.Delete(ctx, db, admin.ID, user.ID, "analyst"); err != nil {
		t.Fatal(err)
	}
	list, err = List(ctx, db, user.ID)
	if err != nil || len(list) != 0 {
		t.Fatal("account deletion retained private documents", list, err)
	}
	if _, err = Save(ctx, db, user.ID, raw, "", limits); err != ErrAccount {
		t.Fatal("saved after account deletion", err)
	}
}
