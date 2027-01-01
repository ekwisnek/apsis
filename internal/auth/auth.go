// Package auth manages local identities. Roles authorize application operations;
// they do not confer access to another user's restricted source data.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/argon2"
)

var ErrInvalid = errors.New("invalid account request")
var ErrConflict = errors.New("account already exists or change would remove the last active administrator")
var usernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{2,63}$`)

const Admin = "administrator"
const Analyst = "public_analyst"

type User struct {
	ID                 int64  `json:"id"`
	Username           string `json:"username"`
	Role               string `json:"role"`
	Disabled           bool   `json:"disabled"`
	MustChangePassword bool   `json:"must_change_password"`
}

func Username(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
func ValidRole(s string) bool  { return s == Admin || s == Analyst }
func HashPassword(password string) (string, error) {
	if !utf8.ValidString(password) || utf8.RuneCountInString(password) < 15 || len(password) > 1024 {
		return "", fmt.Errorf("password must contain at least 15 characters and at most 1024 bytes")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, 2, 19456, 1, 32)
	return "$argon2id$v=19$m=19456,t=2,p=1$" + base64.RawStdEncoding.EncodeToString(salt) + "$" + base64.RawStdEncoding.EncodeToString(key), nil
}
func Verify(hash, password string) bool {
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || strings.Join(parts[:4], "$") != "$argon2id$v=19$m=19456,t=2,p=1" || len(password) > 1024 {
		return false
	}
	salt, e := base64.RawStdEncoding.DecodeString(parts[4])
	if e != nil || len(salt) != 16 {
		return false
	}
	expected, e := base64.RawStdEncoding.DecodeString(parts[5])
	if e != nil || len(expected) != 32 {
		return false
	}
	return subtle.ConstantTimeCompare(expected, argon2.IDKey([]byte(password), salt, 2, 19456, 1, 32)) == 1
}
func Token() (string, error) {
	b := make([]byte, 32)
	_, err := rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b), err
}
func Digest(s string) string   { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func CSRF(token string) string { return Digest("apsis-csrf:" + token) }

// Bootstrap is deliberately CLI-only and serializes with account administration.
func Bootstrap(ctx context.Context, db *pgxpool.Pool, name, password string) (User, error) {
	name = Username(name)
	if !usernamePattern.MatchString(name) {
		return User{}, ErrInvalid
	}
	hash, err := HashPassword(password)
	if err != nil {
		return User{}, err
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(72819310)"); err != nil {
		return User{}, err
	}
	var count int
	if err = tx.QueryRow(ctx, "SELECT count(*) FROM app_users").Scan(&count); err != nil {
		return User{}, err
	}
	if count != 0 {
		return User{}, fmt.Errorf("accounts already exist; use account-reset-password for recovery")
	}
	var u User
	err = tx.QueryRow(ctx, `INSERT INTO app_users(username,password_hash,role,must_change_password) VALUES($1,$2,$3,false) RETURNING id,username,role,disabled,must_change_password`, name, hash, Admin).Scan(&u.ID, &u.Username, &u.Role, &u.Disabled, &u.MustChangePassword)
	if err != nil {
		return User{}, err
	}
	if _, err = tx.Exec(ctx, "INSERT INTO app_auth_events(subject_id,action) VALUES($1,'bootstrap')", u.ID); err != nil {
		return User{}, err
	}
	return u, tx.Commit(ctx)
}
func List(ctx context.Context, db *pgxpool.Pool) ([]Record, error) { return Records(ctx, db, 0) }

// Manage rechecks the actor inside the same serialized transaction as the update.
func Manage(ctx context.Context, db *pgxpool.Pool, actor int64, id int64, name, role string, disabled bool, password string, profiles ...Profile) (User, error) {
	if !ValidRole(role) {
		return User{}, ErrInvalid
	}
	var profile *Profile
	if len(profiles) > 0 {
		p, err := ValidateProfile(profiles[0])
		if err != nil {
			return User{}, err
		}
		profile = &p
	}
	name = Username(name)
	if id == 0 && !usernamePattern.MatchString(name) {
		return User{}, ErrInvalid
	}
	hash := ""
	var err error
	if password != "" {
		hash, err = HashPassword(password)
		if err != nil {
			return User{}, err
		}
	}
	if id == 0 && hash == "" {
		return User{}, ErrInvalid
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(72819310)"); err != nil {
		return User{}, err
	}
	var allowed bool
	if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM app_users WHERE id=$1 AND role=$2 AND NOT disabled AND NOT must_change_password AND deleted_at IS NULL)", actor, Admin).Scan(&allowed); err != nil {
		return User{}, err
	}
	if !allowed {
		return User{}, ErrInvalid
	}
	var u User
	if id == 0 {
		err = tx.QueryRow(ctx, `INSERT INTO app_users(username,password_hash,role,disabled) VALUES($1,$2,$3,$4) ON CONFLICT(username) DO NOTHING RETURNING id,username,role,disabled,must_change_password`, name, hash, role, disabled).Scan(&u.ID, &u.Username, &u.Role, &u.Disabled, &u.MustChangePassword)
	} else {
		var admins int
		if err = tx.QueryRow(ctx, "SELECT count(*) FROM app_users WHERE role=$1 AND NOT disabled AND deleted_at IS NULL", Admin).Scan(&admins); err != nil {
			return User{}, err
		}
		var oldRole string
		var oldDisabled bool
		if err = tx.QueryRow(ctx, "SELECT role,disabled FROM app_users WHERE id=$1 AND deleted_at IS NULL FOR UPDATE", id).Scan(&oldRole, &oldDisabled); err != nil {
			return User{}, ErrInvalid
		}
		if oldRole == Admin && !oldDisabled && (disabled || role != Admin) && admins <= 1 {
			return User{}, ErrConflict
		}
		err = tx.QueryRow(ctx, `UPDATE app_users SET reset_digest=NULL,reset_until=NULL,role=$2,disabled=$3,password_hash=CASE WHEN $4='' THEN password_hash ELSE $4 END,must_change_password=must_change_password OR $4<>'' WHERE id=$1 RETURNING id,username,role,disabled,must_change_password`, id, role, disabled, hash).Scan(&u.ID, &u.Username, &u.Role, &u.Disabled, &u.MustChangePassword)
		if err == nil && (oldRole != role || oldDisabled != disabled || hash != "") {
			_, err = tx.Exec(ctx, "DELETE FROM app_sessions WHERE user_id=$1", id)
		}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrConflict
	}
	if err != nil {
		return User{}, err
	}
	if profile != nil {
		if err = writeProfile(ctx, tx, u.ID, *profile); err != nil {
			return User{}, err
		}
	}
	if _, err = tx.Exec(ctx, "INSERT INTO app_auth_events(actor_id,subject_id,action) VALUES($1,$2,$3)", actor, u.ID, map[bool]string{true: "account_created", false: "account_updated"}[id == 0]); err != nil {
		return User{}, err
	}
	return u, tx.Commit(ctx)
}

// SetPassword revokes every session. CLI recovery never enables an account or changes roles.
func SetPassword(ctx context.Context, db *pgxpool.Pool, id int64, name, password, oldHash string, temporary bool) error {
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var target int64
	err = tx.QueryRow(ctx, `UPDATE app_users SET reset_digest=NULL,reset_until=NULL,password_hash=$3,must_change_password=$4 WHERE (id=$1 OR ($1=0 AND username=$2)) AND ($5='' OR password_hash=$5) AND deleted_at IS NULL RETURNING id`, id, Username(name), hash, temporary, oldHash).Scan(&target)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrInvalid
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "DELETE FROM app_sessions WHERE user_id=$1", target); err != nil {
		return err
	}
	action := "password_changed"
	if temporary {
		action = "password_reset_cli"
	}
	if _, err = tx.Exec(ctx, "INSERT INTO app_auth_events(subject_id,action) VALUES($1,$2)", target, action); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
