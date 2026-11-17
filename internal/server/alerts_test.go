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

func TestMonitoringAPI(t *testing.T) {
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
	schema := fmt.Sprintf("monitor_api_%d", time.Now().UnixNano())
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

	list := map[string]any{"name": "My watchlist", "notes": "Private objects", "object_ids": []int64{25544, 900}}
	for _, path := range []string{"/api/watchlists", "/api/alert-rules", "/api/alerts", "/api/alerts/status"} {
		if w := call("GET", path, nil, nil, "", ""); w.Code != 401 {
			t.Fatal("anonymous", path, w.Code)
		}
	}
	if w := call("POST", "/api/watchlists", list, otherCookie, "", ""); w.Code != 403 {
		t.Fatal("CSRF", w.Code)
	}
	created := call("POST", "/api/watchlists", list, otherCookie, otherCSRF, "")
	if created.Code != 201 || created.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(created.Code, created.Body.String())
	}
	var saved struct {
		ID       string `json:"id"`
		Revision string `json:"revision"`
	}
	json.Unmarshal(created.Body.Bytes(), &saved)
	listID, listRevision := saved.ID, saved.Revision
	for _, method := range []string{"PUT", "DELETE"} {
		if w := call(method, "/api/watchlists/"+listID, list, cookie, csrf, `"`+listRevision+`"`); w.Code != 404 {
			t.Fatal("owner", w.Code)
		}
	}
	if w := call("GET", "/api/watchlists", nil, cookie, "", ""); w.Body.String() != "[]\n" {
		t.Fatal("admin sees another library", w.Body.String())
	}
	if w := call("PUT", "/api/watchlists/"+listID, list, otherCookie, otherCSRF, ""); w.Code != 428 {
		t.Fatal("missing precondition", w.Code)
	}
	updated := call("PUT", "/api/watchlists/"+listID, list, otherCookie, otherCSRF, `"`+listRevision+`"`)
	if updated.Code != 200 {
		t.Fatal(updated.Code, updated.Body.String())
	}
	json.Unmarshal(updated.Body.Bytes(), &saved)
	if w := call("DELETE", "/api/watchlists/"+listID, nil, otherCookie, otherCSRF, `"`+listRevision+`"`); w.Code != 409 {
		t.Fatal("stale revision", w.Code)
	}
	rule := map[string]any{"name": "My rule", "watchlist_id": listID, "kind": "low-perigee", "enabled": true, "settings": map[string]any{"perigee_km": 200, "max_age_hours": 72}}
	if w := call("POST", "/api/alert-rules", rule, cookie, csrf, ""); w.Code != 404 {
		t.Fatal("foreign watchlist", w.Code)
	}
	ruleCreated := call("POST", "/api/alert-rules", rule, otherCookie, otherCSRF, "")
	if ruleCreated.Code != 201 {
		t.Fatal(ruleCreated.Code, ruleCreated.Body.String())
	}
	var storedRule struct {
		ID       string `json:"id"`
		Revision string `json:"revision"`
	}
	json.Unmarshal(ruleCreated.Body.Bytes(), &storedRule)
	if w := call("GET", "/api/alert-rules", nil, cookie, "", ""); w.Body.String() != "[]\n" {
		t.Fatal("foreign rules", w.Body.String())
	}
	rule["kind"] = "unknown"
	if w := call("POST", "/api/alert-rules", rule, otherCookie, otherCSRF, ""); w.Code != 400 {
		t.Fatal("bad rule", w.Code)
	}
	rule["kind"] = "low-perigee"
	if w := call("POST", "/api/watchlists", map[string]any{"name": "Injection", "object_ids": []int64{1}, "owner_id": admin.ID}, otherCookie, otherCSRF, ""); w.Code != 400 {
		t.Fatal("ownership injection", w.Code)
	}
	var eventID int64
	err = db.QueryRow(ctx, `INSERT INTO alert_events(owner_id,rule_id,event_key,kind,title,object_ids,event_at,evidence) VALUES($1,$2,'test','low-perigee','Synthetic alert',ARRAY[25544],now(),'{"source":"fixture"}') RETURNING id`, other.ID, storedRule.ID).Scan(&eventID)
	if err != nil {
		t.Fatal(err)
	}
	eventPath := fmt.Sprintf("/api/alerts/%d", eventID)
	if w := call("PATCH", eventPath, map[string]string{"action": "read"}, cookie, csrf, ""); w.Code != 404 {
		t.Fatal("foreign alert", w.Code)
	}
	if w := call("PATCH", eventPath, map[string]string{"action": "read"}, otherCookie, otherCSRF, ""); w.Code != 200 {
		t.Fatal(w.Code)
	}
	var ack *time.Time
	if err = db.QueryRow(ctx, "SELECT acknowledged_at FROM alert_events WHERE id=$1", eventID).Scan(&ack); err != nil || ack != nil {
		t.Fatal("read implies acknowledge", ack, err)
	}
	if w := call("PATCH", eventPath, map[string]string{"action": "acknowledge"}, otherCookie, otherCSRF, ""); w.Code != 200 {
		t.Fatal(w.Code)
	}
	var alerts []any
	json.Unmarshal(call("GET", "/api/alerts?unread=true", nil, otherCookie, "", "").Body.Bytes(), &alerts)
	if len(alerts) != 0 {
		t.Fatal(alerts)
	}
	if w := call("GET", "/api/alerts?before=invalid", nil, otherCookie, "", ""); w.Code != 400 {
		t.Fatal("bad cursor", w.Code)
	}
	if err = auth.Delete(ctx, db, admin.ID, other.ID, "other"); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"watchlists", "alert_rules", "alert_jobs", "alert_conditions", "alert_events"} {
		var n int
		if err = db.QueryRow(ctx, "SELECT count(*) FROM "+table+" WHERE owner_id=$1", other.ID).Scan(&n); err != nil || n != 0 {
			t.Fatal("account erasure", table, n, err)
		}
	}
}
