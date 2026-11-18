package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"apsis/internal/catalog"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestSatNOGSAPI(t *testing.T) {
	connection := os.Getenv("APSIS_TEST_DATABASE_URL")
	if connection == "" {
		t.Skip("APSIS_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	root, e := pgxpool.New(ctx, connection)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	schema := fmt.Sprintf("satnogs_api_%d", time.Now().UnixNano())
	if _, e = root.Exec(ctx, "CREATE SCHEMA "+schema); e != nil {
		t.Fatal(e)
	}
	defer root.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
	config, _ := pgxpool.ParseConfig(connection)
	config.ConnConfig.RuntimeParams["search_path"] = schema
	db, e := pgxpool.NewWithConfig(ctx, config)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if e = catalog.Migrate(ctx, db); e != nil {
		t.Fatal(e)
	}
	for _, kind := range []string{"satnogs-satellites", "satnogs-transmitters"} {
		if _, e = catalog.ImportSnapshot(ctx, db, "../catalog/testdata/"+kind+".json", kind, kind, time.Now()); e != nil {
			t.Fatal(e)
		}
	}
	handler := New(db)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("GET", "/api/objects/25544/satnogs?download=1", nil))
	if response.Code != 200 || response.Header().Get("Link") != "<"+catalog.SatNOGSLicenseURL+">; rel=\"license\"" || response.Header().Get("Content-Disposition") == "" {
		t.Fatalf("anonymous licensed download: %d %v", response.Code, response.Header())
	}
	var data struct {
		Attribution  catalog.DataAttribution `json:"attribution"`
		Satellites   []map[string]any        `json:"satellites"`
		Transmitters []map[string]any        `json:"transmitters"`
	}
	if e = json.Unmarshal(response.Body.Bytes(), &data); e != nil || data.Attribution.LicenseID != "CC-BY-SA-4.0" || len(data.Satellites) != 1 || len(data.Transmitters) != 2 {
		t.Fatal("download source/license shape", e)
	}
	for _, r := range append(data.Satellites, data.Transmitters...) {
		if r["attribution"] == nil || r["original"] == nil || r["provenance"] == nil {
			t.Fatal("record-level attribution not portable")
		}
	}
	for _, id := range []string{"0", "bad", "1000000000"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest("GET", "/api/objects/"+id+"/satnogs", nil))
		if response.Code != 400 {
			t.Fatalf("invalid ID %s: %d", id, response.Code)
		}
	}
}
