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

func TestLocationAPI(t *testing.T) {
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
	schema := fmt.Sprintf("locations_api_%d", time.Now().UnixNano())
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

	place := map[string]any{"name": "Private site", "notes": "Personal coordinates", "kind": "place", "latitude": 42.0, "longitude": -75.0, "elevation": 350.0}
	for _, path := range []string{"/api/locations", "/api/locations/missing"} {
		if w := call("GET", path, nil, nil, "", ""); w.Code != 401 {
			t.Fatal("anonymous", path, w.Code)
		}
	}
	if w := call("POST", "/api/locations", place, cookie, "", ""); w.Code != 403 {
		t.Fatal("CSRF", w.Code)
	}
	created := call("POST", "/api/locations", place, otherCookie, otherCSRF, "")
	if created.Code != 201 || created.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(created.Code, created.Body.String())
	}
	var saved struct {
		ID       string `json:"id"`
		Revision string `json:"revision"`
	}
	json.Unmarshal(created.Body.Bytes(), &saved)
	path := "/api/locations/" + saved.ID
	revision := `"` + saved.Revision + `"`
	if w := call("GET", "/api/locations", nil, cookie, "", ""); w.Body.String() != "[]\n" {
		t.Fatal("admin sees other account", w.Body.String())
	}
	for _, method := range []string{"GET", "PUT", "DELETE"} {
		if w := call(method, path, place, cookie, csrf, revision); w.Code != 404 {
			t.Fatal("owner isolation", method, w.Code)
		}
	}
	if w := call("PUT", path, place, otherCookie, otherCSRF, ""); w.Code != 428 {
		t.Fatal("precondition", w.Code)
	}
	if w := call("PUT", path, place, otherCookie, otherCSRF, `"bad"`); w.Code != 400 {
		t.Fatal("invalid revision", w.Code)
	}
	place["name"] = "Updated site"
	updated := call("PUT", path, place, otherCookie, otherCSRF, revision)
	if updated.Code != 200 {
		t.Fatal(updated.Code, updated.Body.String())
	}
	if w := call("DELETE", path, nil, otherCookie, otherCSRF, revision); w.Code != 409 {
		t.Fatal("stale delete", w.Code)
	}
	if w := call("PUT", path, place, otherCookie, otherCSRF, revision); w.Code != 409 {
		t.Fatal("stale update", w.Code)
	}
	if w := call("POST", "/api/locations", map[string]any{"name": "Bad", "kind": "place", "latitude": 91, "longitude": 0}, otherCookie, otherCSRF, ""); w.Code != 400 {
		t.Fatal("coordinates", w.Code)
	}
	if w := call("POST", "/api/locations", map[string]any{"name": "Bad", "kind": "place", "latitude": 0, "longitude": 0, "owner_id": admin.ID}, otherCookie, otherCSRF, ""); w.Code != 400 {
		t.Fatal("ownership injection", w.Code)
	}
	region := map[string]any{"name": "Dateline region", "notes": "", "kind": "region", "elevation": 0, "polygon": [][]float64{{179, 0}, {-179, 0}, {-179, 2}, {179, 2}}}
	if w := call("POST", "/api/locations", region, otherCookie, otherCSRF, ""); w.Code != 201 {
		t.Fatal("region", w.Code, w.Body.String())
	}
	var rows []map[string]any
	json.Unmarshal(call("GET", "/api/locations", nil, otherCookie, "", "").Body.Bytes(), &rows)
	if len(rows) != 2 {
		t.Fatal(rows)
	}
	json.Unmarshal(updated.Body.Bytes(), &saved)
	if w := call("DELETE", path, nil, otherCookie, otherCSRF, `"`+saved.Revision+`"`); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := call("PUT", path, place, otherCookie, otherCSRF, `"`+saved.Revision+`"`); w.Code != 404 {
		t.Fatal("deleted", w.Code)
	}
	// Account erasure removes private geometry in the same account transaction.
	if err = auth.Delete(ctx, db, admin.ID, other.ID, "other"); err != nil {
		t.Fatal(err)
	}
	var count int
	db.QueryRow(ctx, "SELECT count(*) FROM saved_locations WHERE owner_id=$1", other.ID).Scan(&count)
	if count != 0 {
		t.Fatal("locations survived account deletion")
	}
	// A temporary-password account cannot use the library, even with a session.
	temporary, err := auth.Manage(ctx, db, admin.ID, 0, "temporary", auth.Analyst, false, "temporary location password")
	if err != nil {
		t.Fatal(err)
	}
	tempCookie, tempCSRF := login("temporary", "temporary location password")
	if w := call("GET", "/api/locations", nil, tempCookie, "", ""); w.Code != 403 {
		t.Fatal("temporary password", w.Code)
	}
	if w := call("POST", "/api/locations", place, tempCookie, tempCSRF, ""); w.Code != 403 {
		t.Fatal("temporary write", w.Code)
	}
	_ = temporary
	// Quotas serialize with account writes; updates remain possible at the limit.
	_, err = db.Exec(ctx, `INSERT INTO saved_locations(owner_id,id,name,revision,document) SELECT $1,md5(n::text),'Seed','00000000000000000000000000000000',$2::jsonb FROM generate_series(1,100)n`, admin.ID, string(mustJSON(place)))
	if err != nil {
		t.Fatal(err)
	}
	if w := call("POST", "/api/locations", place, cookie, csrf, ""); w.Code != 413 {
		t.Fatal("quota", w.Code)
	}
}
func mustJSON(value any) []byte { raw, _ := json.Marshal(value); return raw }
