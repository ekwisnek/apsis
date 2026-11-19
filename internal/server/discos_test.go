package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"apsis/internal/catalog"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestDISCOSPublicProjection(t *testing.T) {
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
	schema := fmt.Sprintf("discos_api_%d", time.Now().UnixNano())
	if _, e = root.Exec(ctx, "CREATE SCHEMA "+schema); e != nil {
		t.Fatal(e)
	}
	defer root.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
	config, e := pgxpool.ParseConfig(connection)
	if e != nil {
		t.Fatal(e)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	db, e := pgxpool.NewWithConfig(ctx, config)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if e = catalog.Migrate(ctx, db); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile("../catalog/testdata/discos-page.json")
	if e != nil {
		t.Fatal(e)
	}
	archive, _ := json.Marshal(map[string]any{"format": "apsis-private-discos-pages-v1", "pages": [][]byte{raw}})
	path := filepath.Join(t.TempDir(), "private.json")
	if e = os.WriteFile(path, archive, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = catalog.ImportSnapshot(ctx, db, path, "discos", "synthetic-discos", time.Now()); e != nil {
		t.Fatal(e)
	}
	handler := New(db)
	for _, suffix := range []string{"", "?download=1", "?raw=1"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest("GET", "/api/objects/25544/discos"+suffix, nil))
		if response.Code != 200 || response.Header().Get("Content-Disposition") != "" {
			t.Fatal("unexpected raw/download behavior", response.Code)
		}
		var summary catalog.DISCOSSummary
		if e = json.Unmarshal(response.Body.Bytes(), &summary); e != nil || len(summary.Profiles) != 2 || summary.Attribution.LicenseID != "ESA-DISCOS-terms" {
			t.Fatal("derived projection missing", e)
		}
		for _, secret := range []string{"SYNTHETIC PRIVATE ORIGINAL", "1234.567", "2.345", "900001", `"properties"`, `"attributes"`, `"original"`} {
			if strings.Contains(response.Body.String(), secret) {
				t.Fatal("source data in public API", secret)
			}
		}
	}
	// Existing public export paths cannot acquire private DISCOS material.
	for _, route := range []string{"/api/catalog", "/api/objects/25544/enrichment", "/api/objects/25544/satnogs?download=1", "/api/changes", "/api/ssa-data?kind=weather"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest("GET", route, nil))
		if response.Code != 200 {
			t.Fatal(route, response.Code, response.Body.String())
		}
		if strings.Contains(response.Body.String(), "synthetic-discos") || strings.Contains(response.Body.String(), "1234.567") {
			t.Fatal("restricted source entered existing export", route)
		}
	}
	for _, id := range []string{"0", "bad", "1000000000"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest("GET", "/api/objects/"+id+"/discos", nil))
		if response.Code != 400 {
			t.Fatal("invalid ID accepted")
		}
	}
}
