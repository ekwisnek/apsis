package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"apsis/internal/auth"
)

func TestEmailLifecycle(t *testing.T) {
	db := accountDB(t)
	ctx := context.Background()
	const pass = "a very long password"
	const email = "person@example.invalid"
	admin, err := auth.Bootstrap(ctx, db, "admin", pass)
	if err != nil {
		t.Fatal(err)
	}
	messages := make(chan string, 10)
	handler := withAuth(db, emailHandler(db, func(to, subject, body string) error {
		if to != email {
			t.Errorf("wrong recipient %q", to)
		}
		messages <- body
		return nil
	}), false)
	post := func(action, code, name, password string, status int) {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"email": strings.ToUpper(email), "action": action, "code": code, "username": name, "password": password})
		req := httptest.NewRequest("POST", "/api/auth/email", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("%d: %s", res.Code, res.Body)
		}
	}
	receive := func() string {
		select {
		case body := <-messages:
			return body
		case <-time.After(time.Second):
			t.Fatal("missing message")
			return ""
		}
	}
	post("signup", "", "", "", 200)
	old := strings.Split(receive(), "\n")[2]
	post("signup", "", "", "", 200)
	code := strings.Split(receive(), "\n")[2]
	post("signup", old, "newuser", pass, 400)
	post("signup", code, "admin", pass, 409)
	post("signup", code, "newuser", pass, 200)
	receive()
	post("signup", code, "another", pass, 400)
	var id int64
	if err := db.QueryRow(ctx, "SELECT id FROM app_users WHERE username='newuser' AND role='public_analyst' AND NOT must_change_password AND recovery_email=$1", email).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, "INSERT INTO app_sessions(token_hash,user_id) VALUES('sample',$1)", id); err != nil {
		t.Fatal(err)
	}
	post("reset", "", "", "", 200)
	reset := strings.Split(receive(), "\n")[2]
	post("reset", reset, "", pass+" changed", 200)
	receive()
	post("reset", reset, "", pass, 400)
	var hash string
	if err := db.QueryRow(ctx, "SELECT password_hash FROM app_users WHERE id=$1 AND NOT EXISTS(SELECT FROM app_sessions WHERE user_id=$1)", id).Scan(&hash); err != nil || !auth.Verify(hash, pass+" changed") {
		t.Fatal("reset failed", err)
	}
	post("reset", "", "", "", 429)
	issue := func(want bool) {
		ok, err := auth.IssueCode(ctx, db, email, "test", true)
		if err != nil || ok != want {
			t.Fatal("unexpected eligibility", ok, err)
		}
	}
	issue(true)
	if _, err = db.Exec(ctx, "UPDATE app_users SET reset_until=now()"); err != nil {
		t.Fatal(err)
	}
	post("reset", "test", "", pass, 400)
	issue(true)
	for _, disabled := range []bool{true, false} {
		if _, err = auth.Manage(ctx, db, admin.ID, id, "newuser", auth.Analyst, disabled, ""); err != nil {
			t.Fatal(err)
		}
		if disabled {
			issue(false)
		}
		post("reset", "test", "", pass, 400)
	}
	if err = auth.Delete(ctx, db, admin.ID, id, "newuser"); err != nil {
		t.Fatal(err)
	}
	issue(false)
	if ok, err := auth.IssueCode(ctx, db, email, "new", false); err != nil || !ok {
		t.Fatal("address not released", err)
	}
}

type mailTransport func(*http.Request) (*http.Response, error)

func (f mailTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSMTP2GO(t *testing.T) {
	for _, accepted := range []bool{true, false} {
		client := &http.Client{Transport: mailTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != "https://api.smtp2go.com/v3/email/send" || r.Header.Get("X-Smtp2go-Api-Key") != "secret" {
				t.Fatal("unexpected SMTP2GO request")
			}
			var data struct {
				Sender string
				To     []string
			}
			if err := json.NewDecoder(r.Body).Decode(&data); err != nil || data.Sender != "from@example.invalid" || len(data.To) != 1 || data.To[0] != "to@example.invalid" {
				t.Fatal("invalid mail payload")
			}
			res := httptest.NewRecorder()
			if accepted {
				res.WriteString(`{"data":{"succeeded":1}}`)
			} else {
				res.WriteString(`{"data":{"failed":1}}`)
			}
			return res.Result(), nil
		})}
		m := smtp2go{"secret", "from@example.invalid", client}
		if (m.send("to@example.invalid", "test", "body") == nil) != accepted {
			t.Fatal("incorrect delivery result")
		}
	}
}

func TestRegistrationOptIn(t *testing.T) {
	for _, tc := range []struct {
		enabled, secure bool
		key, sender     string
		want            bool
	}{
		{false, true, "fixture", "accounts@example.invalid", false},
		{true, false, "fixture", "accounts@example.invalid", false},
		{true, true, "", "accounts@example.invalid", false},
		{true, true, "fixture", "invalid", false},
		{true, true, "fixture", "accounts@example.invalid", true},
	} {
		t.Setenv("APSIS_SELF_REGISTRATION", map[bool]string{true: "true", false: "false"}[tc.enabled])
		t.Setenv("APSIS_EMAIL_FROM", tc.sender)
		t.Setenv("APSIS_SMTP2GO_API_KEY", tc.key)
		if registerEmail(http.NewServeMux(), nil, tc.secure) != tc.want {
			t.Fatal("unexpected registration state", tc)
		}
	}
}
