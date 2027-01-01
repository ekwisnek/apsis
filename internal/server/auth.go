package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"apsis/internal/auth"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type identityKey struct{}
type identity struct {
	User  auth.User
	Token string
}

func current(r *http.Request) *identity {
	v, _ := r.Context().Value(identityKey{}).(*identity)
	return v
}

var passwordWork = make(chan struct{}, 4)

// Every password operation is bounded, including expensive hashing by administrators.
func passwordSlot(w http.ResponseWriter) bool {
	select {
	case passwordWork <- struct{}{}:
		return true
	default:
		w.Header().Set("Retry-After", "5")
		http.Error(w, "authentication busy; try again shortly", 429)
		return false
	}
}
func authFailure(w http.ResponseWriter, err error) {
	log.Printf("account operation failed: %v", err)
	http.Error(w, "account operation failed", 500)
}
func decodeAuth(w http.ResponseWriter, r *http.Request, v any) bool {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		http.Error(w, "application/json required", 415)
		return false
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		http.Error(w, "invalid request", 400)
		return false
	}
	if err := d.Decode(new(any)); err != io.EOF {
		http.Error(w, "unexpected request data", 400)
		return false
	}
	return true
}
func sameOrigin(r *http.Request, secure bool) bool {
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		scheme := "http"
		if secure || r.TLS != nil {
			scheme = "https"
		}
		return err == nil && u.Host == r.Host && u.Scheme == scheme
	}
	return true
}
func cookieName(secure bool) string {
	if secure {
		return "__Host-apsis_session"
	}
	return "apsis_session"
}
func sessionCookie(w http.ResponseWriter, secure bool, token string, remove bool) {
	c := &http.Cookie{Name: cookieName(secure), Value: token, Path: "/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode}
	if remove {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}
func registerAuth(mux *http.ServeMux, db *pgxpool.Pool, secure bool) {
	emailEnabled := registerEmail(mux, db, secure)
	mux.HandleFunc("GET /api/auth/me", func(w http.ResponseWriter, r *http.Request) {
		if i := current(r); i != nil {
			write(w, map[string]any{"user": i.User, "csrf_token": auth.CSRF(i.Token)})
			return
		}
		if emailEnabled {
			write(w, map[string]any{"user": nil, "email_enabled": true})
			return
		}
		write(w, map[string]any{"user": nil})
	})
	mux.HandleFunc("POST /api/auth/login", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if !decodeAuth(w, r, &in) {
			return
		}
		in.Username = auth.Username(in.Username)
		if !allowAttempts(w, r, db, "", in.Username, 40, 10) {
			return
		}
		if !passwordSlot(w) {
			return
		}
		defer func() { <-passwordWork }()
		var u auth.User
		var hash string
		err := db.QueryRow(r.Context(), "SELECT id,username,role,disabled,must_change_password,password_hash FROM app_users WHERE username=$1 AND deleted_at IS NULL", in.Username).Scan(&u.ID, &u.Username, &u.Role, &u.Disabled, &u.MustChangePassword, &hash)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			authFailure(w, err)
			return
		}
		if err != nil {
			hash = "$argon2id$v=19$m=19456,t=2,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
		}
		valid := auth.Verify(hash, in.Password)
		if !valid || u.ID == 0 || u.Disabled {
			http.Error(w, "invalid username or password", 401)
			return
		}
		token, err := auth.Token()
		if err != nil {
			authFailure(w, err)
			return
		}
		tx, err := db.Begin(r.Context())
		if err != nil {
			authFailure(w, err)
			return
		}
		defer tx.Rollback(r.Context())
		// Recheck under row lock so a concurrent reset/disable cannot resurrect a session.
		var checked int64
		err = tx.QueryRow(r.Context(), "SELECT id FROM app_users WHERE id=$1 AND password_hash=$2 AND NOT disabled AND deleted_at IS NULL FOR UPDATE", u.ID, hash).Scan(&checked)
		if errors.Is(err, pgx.ErrNoRows) {
			http.Error(w, "invalid username or password", 401)
			return
		}
		if err != nil {
			authFailure(w, err)
			return
		}
		_, err = tx.Exec(r.Context(), "INSERT INTO app_sessions(token_hash,user_id) VALUES($1,$2)", auth.Digest(token), u.ID)
		if err != nil {
			authFailure(w, err)
			return
		}
		if old, e := r.Cookie(cookieName(secure)); e == nil {
			if _, err = tx.Exec(r.Context(), "DELETE FROM app_sessions WHERE token_hash=$1", auth.Digest(old.Value)); err != nil {
				authFailure(w, err)
				return
			}
		}
		if _, err = tx.Exec(r.Context(), "DELETE FROM app_sessions WHERE expires_at<=now() OR last_seen_at<now()-interval '30 minutes'"); err != nil {
			authFailure(w, err)
			return
		}
		if _, err = tx.Exec(r.Context(), "DELETE FROM app_login_limits WHERE expires_at<=now()"); err != nil {
			authFailure(w, err)
			return
		}
		if _, err = tx.Exec(r.Context(), "INSERT INTO app_auth_events(actor_id,subject_id,action) VALUES($1,$1,'login')", u.ID); err != nil {
			authFailure(w, err)
			return
		}
		if err = tx.Commit(r.Context()); err != nil {
			authFailure(w, err)
			return
		}
		sessionCookie(w, secure, token, false)
		write(w, map[string]any{"user": u, "csrf_token": auth.CSRF(token)})
	})
	mux.HandleFunc("POST /api/auth/logout", func(w http.ResponseWriter, r *http.Request) {
		i := current(r)
		if _, err := db.Exec(r.Context(), "DELETE FROM app_sessions WHERE token_hash=$1", auth.Digest(i.Token)); err != nil {
			authFailure(w, err)
			return
		}
		sessionCookie(w, secure, "", true)
		write(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/auth/password", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Current  string `json:"current_password"`
			Password string `json:"password"`
		}
		if !decodeAuth(w, r, &in) {
			return
		}
		if !passwordSlot(w) {
			return
		}
		defer func() { <-passwordWork }()
		i := current(r)
		var hash string
		if err := db.QueryRow(r.Context(), "SELECT password_hash FROM app_users WHERE id=$1", i.User.ID).Scan(&hash); err != nil {
			authFailure(w, err)
			return
		}
		if !auth.Verify(hash, in.Current) {
			http.Error(w, "current password is incorrect", 403)
			return
		}
		if in.Password == in.Current {
			http.Error(w, "choose a different password", 400)
			return
		}
		if err := auth.SetPassword(r.Context(), db, i.User.ID, "", in.Password, hash, false); err != nil {
			if errors.Is(err, auth.ErrInvalid) {
				http.Error(w, "account changed; sign in again", 409)
			} else {
				http.Error(w, "password change failed; use 15 or more characters (maximum 1024 bytes)", 400)
			}
			return
		}
		sessionCookie(w, secure, "", true)
		write(w, map[string]bool{"ok": true})
	})
	registerProfileRoutes(mux, db)
	mux.HandleFunc("GET /api/admin/users", func(w http.ResponseWriter, r *http.Request) {
		users, err := auth.List(r.Context(), db)
		if err != nil {
			authFailure(w, err)
			return
		}
		write(w, users)
	})
	manage := func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Username string        `json:"username"`
			Role     string        `json:"role"`
			Disabled bool          `json:"disabled"`
			Password string        `json:"password"`
			Profile  *auth.Profile `json:"profile"`
		}
		if !decodeAuth(w, r, &in) {
			return
		}
		var id int64
		if raw := r.PathValue("id"); raw != "" {
			var err error
			id, err = strconv.ParseInt(raw, 10, 64)
			if err != nil || id < 1 {
				http.Error(w, "invalid account", 400)
				return
			}
		}
		if !passwordSlot(w) {
			return
		}
		defer func() { <-passwordWork }()
		var profiles []auth.Profile
		if in.Profile != nil {
			profiles = append(profiles, *in.Profile)
		}
		u, err := auth.Manage(r.Context(), db, current(r).User.ID, id, in.Username, in.Role, in.Disabled, in.Password, profiles...)
		if err != nil {
			if errors.Is(err, auth.ErrConflict) {
				http.Error(w, err.Error(), 409)
			} else if errors.Is(err, auth.ErrInvalid) {
				http.Error(w, err.Error(), 400)
			} else {
				http.Error(w, "account update failed; check username and password requirements", 400)
			}
			return
		}
		write(w, u)
	}
	mux.HandleFunc("POST /api/admin/users", manage)
	mux.HandleFunc("PATCH /api/admin/users/{id}", manage)
}
func withAuth(db *pgxpool.Pool, next http.Handler, secure bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		var i *identity
		if c, err := r.Cookie(cookieName(secure)); err == nil && len(c.Value) == 43 {
			var u auth.User
			err = db.QueryRow(r.Context(), `UPDATE app_sessions s SET last_seen_at=now() FROM app_users u WHERE s.token_hash=$1 AND s.user_id=u.id AND NOT u.disabled AND u.deleted_at IS NULL AND s.expires_at>now() AND s.last_seen_at>now()-interval '30 minutes' RETURNING u.id,u.username,u.role,u.disabled,u.must_change_password`, auth.Digest(c.Value)).Scan(&u.ID, &u.Username, &u.Role, &u.Disabled, &u.MustChangePassword)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				authFailure(w, err)
				return
			}
			if err == nil {
				i = &identity{u, c.Value}
				r = r.WithContext(context.WithValue(r.Context(), identityKey{}, i))
			} else {
				sessionCookie(w, secure, "", true)
			}
		}
		mutates := r.Method != "GET" && r.Method != "HEAD" && r.Method != "OPTIONS"
		if mutates && !sameOrigin(r, secure) {
			http.Error(w, "same-origin request required", 403)
			return
		}
		publicAuth := r.URL.Path == "/api/auth/login" || r.URL.Path == "/api/auth/email"
		admin := strings.HasPrefix(r.URL.Path, "/api/admin/") || (mutates && r.URL.Path == "/api/reviews")
		private := r.URL.Path == "/api/watchlists" || strings.HasPrefix(r.URL.Path, "/api/watchlists/") || r.URL.Path == "/api/alert-rules" || strings.HasPrefix(r.URL.Path, "/api/alert-rules/") || r.URL.Path == "/api/alerts" || strings.HasPrefix(r.URL.Path, "/api/alerts/") || r.URL.Path == "/api/locations" || strings.HasPrefix(r.URL.Path, "/api/locations/") || admin || r.URL.Path == "/api/investigations" || strings.HasPrefix(r.URL.Path, "/api/investigations/") || r.URL.Path == "/api/profile" || r.URL.Path == "/api/auth/logout" || r.URL.Path == "/api/auth/password"
		if private && i == nil {
			http.Error(w, "sign in required", 401)
			return
		}
		if i != nil && i.User.MustChangePassword && private && r.URL.Path != "/api/auth/password" && r.URL.Path != "/api/auth/logout" && !(r.URL.Path == "/api/profile" && r.Method == "GET") {
			http.Error(w, "change your temporary password first", 403)
			return
		}
		if admin && i.User.Role != auth.Admin {
			http.Error(w, "administrator role required", 403)
			return
		}
		if mutates && !publicAuth {
			if i == nil {
				http.Error(w, "sign in required", 401)
				return
			}
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(auth.CSRF(i.Token))) != 1 {
				http.Error(w, "invalid CSRF token", 403)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func allowAttempts(w http.ResponseWriter, r *http.Request, db *pgxpool.Pool, prefix, key string, peerLimit, keyLimit int) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	// Direct peer address only: untrusted forwarded headers cannot evade throttling.
	tx, err := db.Begin(r.Context())
	if err != nil {
		authFailure(w, err)
		return false
	}
	defer tx.Rollback(r.Context())
	for _, bucket := range []struct {
		key   string
		limit int
	}{{prefix + "ip:" + auth.Digest(host), peerLimit}, {prefix + "user:" + auth.Digest(key), keyLimit}} {
		var attempts int
		err = tx.QueryRow(r.Context(), `INSERT INTO app_login_limits(bucket,attempts,expires_at) VALUES($1,1,now()+interval '15 minutes') ON CONFLICT(bucket) DO UPDATE SET attempts=CASE WHEN app_login_limits.expires_at<=now() THEN 1 ELSE app_login_limits.attempts+1 END,expires_at=CASE WHEN app_login_limits.expires_at<=now() THEN now()+interval '15 minutes' ELSE app_login_limits.expires_at END RETURNING attempts`, bucket.key).Scan(&attempts)
		if err != nil {
			authFailure(w, err)
			return false
		}
		if attempts > bucket.limit {
			if err = tx.Commit(r.Context()); err != nil {
				authFailure(w, err)
				return false
			}
			w.Header().Set("Retry-After", "900")
			http.Error(w, "too many attempts; try again later", 429)
			return false
		}
	}
	if err = tx.Commit(r.Context()); err != nil {
		authFailure(w, err)
		return false
	}
	return true
}
