package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"apsis/internal/auth"
	"apsis/internal/catalog"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestInvestigationAPI(t *testing.T) {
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
	schema := fmt.Sprintf("private_api_%d", time.Now().UnixNano())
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
	admin, err := auth.Bootstrap(ctx, db, "admin", "private API administrator password")
	if err != nil {
		t.Fatal(err)
	}
	other, err := auth.Manage(ctx, db, admin.ID, 0, "other", auth.Analyst, false, "private API analyst password")
	if err != nil {
		t.Fatal(err)
	}
	db.Exec(ctx, "UPDATE app_users SET must_change_password=false WHERE id=$1", other.ID)
	handler := New(db, Settings{FreshHours: 72, StaleHours: 336, InvestigationCount: 2, InvestigationBytes: 1 << 20})
	call := func(method, path string, body any, cookie *http.Cookie, csrf, revision string) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://example.com")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		req.Header.Set("X-CSRF-Token", csrf)
		if revision != "" {
			req.Header.Set("If-Match", revision)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
	login := func(name, password string) (*http.Cookie, string) {
		w := call("POST", "/api/auth/login", map[string]string{"username": name, "password": password}, nil, "", "")
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		var result struct {
			Token string `json:"csrf_token"`
		}
		json.Unmarshal(w.Body.Bytes(), &result)
		return w.Result().Cookies()[0], result.Token
	}
	cookie, csrf := login("admin", "private API administrator password")
	otherCookie, otherCSRF := login("other", "private API analyst password")
	var doc any
	json.Unmarshal([]byte(`{"format":"apsis-investigation","version":1,"id":"private-1","title":"Private notes","notes":"My analysis","created_at":"2026-11-16T00:00:00Z","updated_at":"2026-11-16T00:00:00Z","runs":[{"id":"run-1","mode":"captured","snapshot":{"tool":"history","engine":"apsis-history/1","started_at":"2026-11-16T00:00:00Z","completed_at":"2026-11-16T00:01:00Z","inputs":{},"evidence":{}}}]}`), &doc)
	for _, path := range []string{"/api/investigations", "/api/investigations/private-1"} {
		if w := call("GET", path, nil, nil, "", ""); w.Code != 401 {
			t.Fatal("anonymous access", path, w.Code)
		}
	}
	if w := call("POST", "/api/investigations", doc, nil, "", ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w := call("POST", "/api/investigations", doc, cookie, "", ""); w.Code != 403 {
		t.Fatal("missing CSRF accepted", w.Code)
	}
	created := call("POST", "/api/investigations", doc, cookie, csrf, "")
	if created.Code != 201 || created.Header().Get("Content-Type") != "application/json" || created.Header().Get("Location") != "/api/investigations/private-1" {
		t.Fatal(created.Code, created.Body.String(), created.Header())
	}
	etag := created.Header().Get("ETag")
	if w := call("GET", "/api/investigations/private-1", nil, cookie, "", ""); w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(w.Code)
	}
	for _, method := range []string{"GET", "PUT", "DELETE"} {
		w := call(method, "/api/investigations/private-1", doc, otherCookie, otherCSRF, etag)
		if w.Code != 404 {
			t.Fatal("cross-account access", method, w.Code, w.Body.String())
		}
	}
	if w := call("GET", "/api/investigations", nil, otherCookie, "", ""); w.Code != 200 || w.Body.String() != "[]\n" {
		t.Fatal("private list leak", w.Code, w.Body.String())
	}
	for _, method := range []string{"PUT", "DELETE"} {
		if w := call(method, "/api/investigations/private-1", doc, cookie, csrf, ""); w.Code != 428 {
			t.Fatal("missing precondition accepted", method, w.Code)
		}
	}
	if w := call("PUT", "/api/investigations/private-1", doc, cookie, csrf, "*"); w.Code != 400 {
		t.Fatal("wildcard update", w.Code)
	}
	updated := call("PUT", "/api/investigations/private-1", doc, cookie, csrf, etag)
	if updated.Code != 200 {
		t.Fatal(updated.Code, updated.Body.String())
	}
	next := updated.Header().Get("ETag")
	if next == etag {
		t.Fatal("update did not change revision")
	}
	if w := call("PUT", "/api/investigations/private-1", doc, cookie, csrf, etag); w.Code != 409 {
		t.Fatal("stale update", w.Code)
	}
	if w := call("DELETE", "/api/investigations/private-1", nil, cookie, csrf, etag); w.Code != 409 {
		t.Fatal("stale deletion", w.Code)
	}
	if w := call("DELETE", "/api/investigations/private-1", nil, cookie, csrf, next); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if w := call("GET", "/api/investigations/private-1", nil, cookie, "", ""); w.Code != 404 {
		t.Fatal(w.Code)
	}
	// Password-change requirements apply to this private resource too.
	db.Exec(ctx, "UPDATE app_users SET must_change_password=true WHERE id=$1", other.ID)
	if w := call("GET", "/api/investigations", nil, otherCookie, "", ""); w.Code != 403 {
		t.Fatal("temporary password allowed access", w.Code)
	}
}
