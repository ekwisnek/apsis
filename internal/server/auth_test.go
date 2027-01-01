package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"apsis/internal/auth"
	"apsis/internal/catalog"
	"github.com/jackc/pgx/v5/pgxpool"
)

func accountDB(t *testing.T) *pgxpool.Pool {
	url := os.Getenv("APSIS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("APSIS_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	root, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(root.Close)
	schema := fmt.Sprintf("auth_test_%d", time.Now().UnixNano())
	if _, err = root.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE") })
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	db, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err = catalog.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestAccountLifecycle(t *testing.T) {
	ctx := context.Background()
	db := accountDB(t)
	const adminPass = "a strong administrator password"
	admin, err := auth.Bootstrap(ctx, db, "Owner", adminPass)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = auth.Bootstrap(ctx, db, "second", adminPass); err == nil {
		t.Fatal("bootstrap repeated")
	}
	handler := New(db, Settings{FreshHours: 72, StaleHours: 336})
	call := func(method, path string, body any, cookie *http.Cookie, csrf string) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://example.com")
		req.Header.Set("X-CSRF-Token", csrf)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		return res
	}
	check := func(res *httptest.ResponseRecorder, status int) {
		t.Helper()
		if res.Code != status {
			t.Fatalf("status %d expected %d: %s", res.Code, status, res.Body.String())
		}
	}
	login := func(name, password string) (*http.Cookie, string) {
		t.Helper()
		res := call("POST", "/api/auth/login", map[string]string{"username": name, "password": password}, nil, "")
		check(res, 200)
		var data struct {
			CSRF string `json:"csrf_token"`
		}
		if err = json.Unmarshal(res.Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		cookies := res.Result().Cookies()
		if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode || data.CSRF == "" {
			t.Fatal("unsafe session")
		}
		return cookies[0], data.CSRF
	}
	check(call("GET", "/api/catalog", nil, nil, ""), 200)
	check(call("GET", "/api/admin/users", nil, nil, ""), 401)
	check(call("POST", "/api/reviews", nil, nil, ""), 401)
	check(call("POST", "/api/auth/login", map[string]string{"username": "Owner", "password": "wrong"}, nil, ""), 401)
	cookie, csrf := login("OWNER", adminPass)
	var savedToken string
	if err = db.QueryRow(ctx, "SELECT token_hash FROM app_sessions WHERE user_id=$1", admin.ID).Scan(&savedToken); err != nil || savedToken == cookie.Value || savedToken != auth.Digest(cookie.Value) {
		t.Fatal("session was not stored as a hash", err)
	}
	forged := *cookie
	forged.Value = strings.Repeat("x", 43)
	check(call("GET", "/api/admin/users", nil, &forged, ""), 401)
	me := call("GET", "/api/auth/me", nil, cookie, "")
	check(me, 200)
	if me.Header().Get("Cache-Control") != "no-store" || strings.Contains(me.Body.String(), "password_hash") {
		t.Fatal("unsafe identity response")
	}
	check(call("GET", "/api/admin/users", nil, cookie, ""), 200)
	check(call("POST", "/api/admin/users", map[string]string{}, cookie, ""), 403)
	req := httptest.NewRequest("POST", "/api/auth/logout", strings.NewReader("{}"))
	req.AddCookie(cookie)
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("X-CSRF-Token", csrf)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	check(res, 403)
	create := map[string]any{"username": "analyst", "password": "temporary analyst password", "role": auth.Analyst}
	res = call("POST", "/api/admin/users", create, cookie, csrf)
	check(res, 200)
	if strings.Contains(res.Body.String(), "password_hash") {
		t.Fatal("leaked hash")
	}
	var analyst auth.User
	if err = json.Unmarshal(res.Body.Bytes(), &analyst); err != nil {
		t.Fatal(err)
	}
	check(call("POST", "/api/admin/users", create, cookie, csrf), 409)
	check(call("PATCH", fmt.Sprintf("/api/admin/users/%d", admin.ID), map[string]any{"role": auth.Analyst}, cookie, csrf), 409)
	ac, at := login("analyst", "temporary analyst password")
	check(call("GET", "/api/admin/users", nil, ac, ""), 403)
	check(call("POST", "/api/reviews", nil, ac, at), 403)
	check(call("POST", "/api/auth/password", map[string]string{"current_password": "wrong", "password": "a new analyst password"}, ac, at), 403)
	check(call("POST", "/api/auth/password", map[string]string{"current_password": "temporary analyst password", "password": "a new analyst password"}, ac, at), 200)
	check(call("POST", "/api/auth/logout", nil, ac, at), 401)
	ac, at = login("analyst", "a new analyst password")
	check(call("GET", "/api/admin/users", nil, ac, ""), 403)
	check(call("POST", "/api/reviews", nil, ac, at), 403)

	// Personal data is private, owner-scoped, validated, and cannot grant roles.
	check(call("GET", "/api/profile", nil, nil, ""), 401)
	check(call("PATCH", "/api/profile", map[string]string{"display_name": "Analyst"}, ac, ""), 403)
	check(call("PATCH", "/api/profile", map[string]string{"role": "administrator"}, ac, at), 400)
	check(call("PATCH", "/api/profile", map[string]string{"email": "bad address"}, ac, at), 400)
	check(call("PATCH", "/api/profile", map[string]string{"time_zone": "Not/AZone"}, ac, at), 400)
	profile := auth.Profile{DisplayName: "Analyst <example>", GivenName: "Renée", Email: "analyst@example.org", Phone: "+1 555 0100", Organization: "Test Observatory", TimeZone: "America/New_York"}
	check(call("PATCH", "/api/profile", profile, ac, at), 200)
	personal := call("GET", "/api/profile?user_id=1", nil, ac, "")
	check(personal, 200)
	var saved auth.Record
	if err = json.Unmarshal(personal.Body.Bytes(), &saved); err != nil || saved.ID != analyst.ID || saved.Profile.Email != profile.Email || saved.Role != auth.Analyst {
		t.Fatal("profile ownership or persistence failed", err)
	}
	// Contact-only admin edits preserve the user's session.
	check(call("PATCH", fmt.Sprintf("/api/admin/users/%d", analyst.ID), map[string]any{"role": auth.Analyst, "profile": profile}, cookie, csrf), 200)
	check(call("GET", "/api/profile", nil, ac, ""), 200)
	// Role change revokes all old sessions; promoted user must sign in again.
	path := fmt.Sprintf("/api/admin/users/%d", analyst.ID)
	check(call("PATCH", path, map[string]any{"role": auth.Admin}, cookie, csrf), 200)
	check(call("GET", "/api/admin/users", nil, ac, ""), 401)
	ac, at = login("analyst", "a new analyst password")
	check(call("GET", "/api/admin/users", nil, ac, ""), 200)
	check(call("PATCH", path, map[string]any{"role": auth.Analyst, "disabled": true}, cookie, csrf), 200)
	check(call("GET", "/api/admin/users", nil, ac, ""), 401)
	check(call("POST", "/api/auth/login", map[string]string{"username": "analyst", "password": "a new analyst password"}, nil, ""), 401)

	// Delete requires CSRF and typed confirmation; erases PII/credentials while preserving attribution.
	check(call("DELETE", path, map[string]string{"confirm_username": "analyst"}, cookie, ""), 403)
	check(call("DELETE", path, map[string]string{"confirm_username": "wrong"}, cookie, csrf), 400)
	check(call("DELETE", fmt.Sprintf("/api/admin/users/%d", admin.ID), map[string]string{"confirm_username": "owner"}, cookie, csrf), 409)
	check(call("DELETE", path, map[string]string{"confirm_username": "analyst"}, cookie, csrf), 200)
	tombstone, err := auth.GetRecord(ctx, db, analyst.ID)
	if err != nil || tombstone.DeletedAt == nil || !tombstone.Disabled || tombstone.Profile.Email != "" || tombstone.Profile.GivenName != "" {
		t.Fatal("incomplete deletion", err, tombstone)
	}
	var remaining, eventsForUser int
	var deletedHash string
	if err = db.QueryRow(ctx, "SELECT password_hash FROM app_users WHERE id=$1", analyst.ID).Scan(&deletedHash); err != nil || deletedHash != "" {
		t.Fatal("credentials retained", err)
	}
	if err = db.QueryRow(ctx, "SELECT count(*) FROM app_sessions WHERE user_id=$1", analyst.ID).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatal("sessions retained", err)
	}
	if err = db.QueryRow(ctx, "SELECT count(*) FROM app_auth_events WHERE subject_id=$1", analyst.ID).Scan(&eventsForUser); err != nil || eventsForUser < 1 {
		t.Fatal("lost attribution", err)
	}
	check(call("GET", path, nil, cookie, ""), 200)
	check(call("PATCH", path, map[string]any{"role": auth.Analyst}, cookie, csrf), 400)
	check(call("POST", "/api/admin/users", create, cookie, csrf), 409)
	check(call("POST", "/api/auth/login", map[string]string{"username": "analyst", "password": "a new analyst password"}, nil, ""), 401)
	if err = auth.SetPassword(ctx, db, analyst.ID, "", "a recovery password that cannot work", "", true); err == nil {
		t.Fatal("deleted account recovered")
	}
	// Absolute and idle expiry are independently enforced.
	if _, err = db.Exec(ctx, "UPDATE app_sessions SET last_seen_at=now()-interval '31 minutes' WHERE user_id=$1", admin.ID); err != nil {
		t.Fatal(err)
	}
	check(call("GET", "/api/admin/users", nil, cookie, ""), 401)
	cookie, csrf = login("owner", adminPass)
	if _, err = db.Exec(ctx, "UPDATE app_sessions SET expires_at=now()-interval '1 second' WHERE user_id=$1", admin.ID); err != nil {
		t.Fatal(err)
	}
	check(call("GET", "/api/admin/users", nil, cookie, ""), 401)
	cookie, csrf = login("owner", adminPass)
	check(call("POST", "/api/auth/logout", nil, cookie, csrf), 200)
	check(call("GET", "/api/admin/users", nil, cookie, ""), 401)
	// The budget persists across handler instances and includes unknown accounts.
	for j := 0; j < 10; j++ {
		check(call("POST", "/api/auth/login", map[string]string{"username": "missing", "password": "wrong"}, nil, ""), 401)
	}
	handler = New(db, Settings{FreshHours: 72, StaleHours: 336})
	check(call("POST", "/api/auth/login", map[string]string{"username": "missing", "password": "wrong"}, nil, ""), 429)
	var events int
	if err = db.QueryRow(ctx, "SELECT count(*) FROM app_auth_events").Scan(&events); err != nil || events < 8 {
		t.Fatal("missing audit events", err, events)
	}
}
func TestSecureCookie(t *testing.T) {
	w := httptest.NewRecorder()
	sessionCookie(w, true, "secret", false)
	c := w.Result().Cookies()[0]
	if c.Name != "__Host-apsis_session" || !c.Secure || !c.HttpOnly || c.Domain != "" || c.Path != "/" {
		t.Fatal("unsafe secure cookie")
	}
}

func TestOriginScheme(t *testing.T) {
	r := httptest.NewRequest("POST", "http://example.com/api/auth/login", nil)
	r.Header.Set("Origin", "https://example.com")
	if sameOrigin(r, false) {
		t.Fatal("accepted cross-scheme request")
	}
	if !sameOrigin(r, true) {
		t.Fatal("rejected configured HTTPS origin behind ingress")
	}
	r.Header.Set("Origin", "https://elsewhere.example")
	if sameOrigin(r, true) {
		t.Fatal("accepted another host")
	}
}
