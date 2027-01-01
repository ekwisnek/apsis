package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	_ "time/tzdata"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Profile struct {
	DisplayName  string `json:"display_name"`
	GivenName    string `json:"given_name"`
	FamilyName   string `json:"family_name"`
	Email        string `json:"email"`
	Phone        string `json:"phone"`
	Organization string `json:"organization"`
	JobTitle     string `json:"job_title"`
	TimeZone     string `json:"time_zone"`
}
type Record struct {
	User
	Profile     Profile    `json:"profile"`
	CreatedAt   time.Time  `json:"created_at"`
	LastLoginAt *time.Time `json:"last_login_at"`
	DeletedAt   *time.Time `json:"deleted_at"`
}

func ValidateProfile(p Profile) (Profile, error) {
	fields := []struct {
		name  string
		value *string
		max   int
	}{{"display name", &p.DisplayName, 120}, {"first name", &p.GivenName, 100}, {"last name", &p.FamilyName, 100}, {"email", &p.Email, 254}, {"phone", &p.Phone, 40}, {"organization", &p.Organization, 200}, {"job title", &p.JobTitle, 120}, {"time zone", &p.TimeZone, 100}}
	for _, f := range fields {
		*f.value = strings.TrimSpace(*f.value)
		if !utf8.ValidString(*f.value) || utf8.RuneCountInString(*f.value) > f.max || strings.IndexFunc(*f.value, unicode.IsControl) >= 0 {
			return p, fmt.Errorf("%w: invalid %s", ErrInvalid, f.name)
		}
	}
	if p.Email != "" {
		address, err := mail.ParseAddress(p.Email)
		if err != nil || address.Address != p.Email {
			return p, fmt.Errorf("%w: invalid email address", ErrInvalid)
		}
	}
	if p.TimeZone == "" {
		p.TimeZone = "UTC"
	}
	if p.TimeZone == "Local" {
		return p, fmt.Errorf("%w: select a named time zone", ErrInvalid)
	}
	if _, err := time.LoadLocation(p.TimeZone); err != nil {
		return p, fmt.Errorf("%w: invalid time zone", ErrInvalid)
	}
	return p, nil
}
func writeProfile(ctx context.Context, tx pgx.Tx, id int64, p Profile) error {
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO app_profiles(user_id,profile) VALUES($1,$2::jsonb) ON CONFLICT(user_id) DO UPDATE SET profile=excluded.profile`, id, string(raw))
	return err
}
func Records(ctx context.Context, db *pgxpool.Pool, id int64) ([]Record, error) {
	rows, err := db.Query(ctx, `SELECT u.id,u.username,u.role,u.disabled,u.must_change_password,u.created_at,u.deleted_at,coalesce(p.profile,'{}'::jsonb),(SELECT max(created_at) FROM app_auth_events WHERE subject_id=u.id AND action='login') FROM app_users u LEFT JOIN app_profiles p ON p.user_id=u.id WHERE ($1::bigint=0 OR u.id=$1) ORDER BY u.username`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Record{}
	for rows.Next() {
		var r Record
		var raw []byte
		if err = rows.Scan(&r.ID, &r.Username, &r.Role, &r.Disabled, &r.MustChangePassword, &r.CreatedAt, &r.DeletedAt, &raw, &r.LastLoginAt); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &r.Profile); err != nil {
			return nil, err
		}
		if r.Profile.TimeZone == "" {
			r.Profile.TimeZone = "UTC"
		}
		result = append(result, r)
	}
	return result, rows.Err()
}
func GetRecord(ctx context.Context, db *pgxpool.Pool, id int64) (Record, error) {
	rows, err := Records(ctx, db, id)
	if err != nil {
		return Record{}, err
	}
	if len(rows) != 1 {
		return Record{}, ErrInvalid
	}
	return rows[0], nil
}
func UpdateProfile(ctx context.Context, db *pgxpool.Pool, id int64, p Profile) error {
	p, err := ValidateProfile(p)
	if err != nil {
		return err
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(72819310)"); err != nil {
		return err
	}
	var target int64
	if err = tx.QueryRow(ctx, "SELECT id FROM app_users WHERE id=$1 AND NOT disabled AND deleted_at IS NULL AND NOT must_change_password FOR UPDATE", id).Scan(&target); errors.Is(err, pgx.ErrNoRows) {
		return ErrInvalid
	} else if err != nil {
		return err
	}
	if err = writeProfile(ctx, tx, id, p); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "INSERT INTO app_auth_events(actor_id,subject_id,action) VALUES($1,$1,'profile_updated')", id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

var ErrSelfDelete = errors.New("you cannot delete the account you are signed in with")

// Delete erases profile data and credentials, retaining only an audit identity.
func Delete(ctx context.Context, db *pgxpool.Pool, actor, id int64, confirm string) error {
	if actor == id {
		return ErrSelfDelete
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(72819310)"); err != nil {
		return err
	}
	var allowed bool
	if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM app_users WHERE id=$1 AND role=$2 AND NOT disabled AND deleted_at IS NULL AND NOT must_change_password)", actor, Admin).Scan(&allowed); err != nil {
		return err
	}
	if !allowed {
		return ErrInvalid
	}
	var name, role string
	var disabled bool
	if err = tx.QueryRow(ctx, "SELECT username,role,disabled FROM app_users WHERE id=$1 AND deleted_at IS NULL FOR UPDATE", id).Scan(&name, &role, &disabled); errors.Is(err, pgx.ErrNoRows) {
		return ErrInvalid
	} else if err != nil {
		return err
	}
	if confirm != name {
		return fmt.Errorf("%w: confirmation must match the username", ErrInvalid)
	}
	if role == Admin && !disabled {
		var count int
		if err = tx.QueryRow(ctx, "SELECT count(*) FROM app_users WHERE role=$1 AND NOT disabled AND deleted_at IS NULL", Admin).Scan(&count); err != nil {
			return err
		}
		if count <= 1 {
			return ErrConflict
		}
	}
	if _, err = tx.Exec(ctx, "DELETE FROM app_sessions WHERE user_id=$1", id); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "DELETE FROM watchlists WHERE owner_id=$1", id); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "DELETE FROM saved_locations WHERE owner_id=$1", id); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "DELETE FROM saved_investigations WHERE owner_id=$1", id); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "DELETE FROM app_profiles WHERE user_id=$1", id); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "UPDATE app_users SET recovery_email=NULL,reset_digest=NULL,reset_until=NULL,deleted_at=now(),disabled=true,password_hash='',role=$2,must_change_password=false WHERE id=$1", id, Analyst); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "INSERT INTO app_auth_events(actor_id,subject_id,action) VALUES($1,$2,'account_deleted')", actor, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
