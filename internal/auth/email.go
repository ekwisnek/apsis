package auth

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// IssueCode returns false for ineligible addresses. Never expose that distinction over HTTP.
func IssueCode(ctx context.Context, db *pgxpool.Pool, email, code string, reset bool) (bool, error) {
	if reset {
		tag, err := db.Exec(ctx, `UPDATE app_users SET reset_digest=$2,reset_until=now()+interval '20 minutes'
 WHERE recovery_email=$1 AND role='public_analyst' AND NOT disabled AND deleted_at IS NULL AND NOT must_change_password`, email, Digest(code))
		return tag.RowsAffected() == 1, err
	}
	if _, err := db.Exec(ctx, "DELETE FROM app_signup_codes WHERE expires_at<=now()"); err != nil {
		return false, err
	}
	tag, err := db.Exec(ctx, `INSERT INTO app_signup_codes(email_digest,code_digest,expires_at)
 SELECT $1,$2,now()+interval '20 minutes'
 WHERE NOT EXISTS(SELECT FROM app_users WHERE recovery_email=$3)
 AND EXISTS(SELECT FROM app_users WHERE role='administrator' AND NOT disabled)
 ON CONFLICT(email_digest) DO UPDATE SET code_digest=excluded.code_digest,expires_at=excluded.expires_at`, Digest(email), Digest(code), email)
	return tag.RowsAffected() == 1, err
}

func CompleteCode(ctx context.Context, db *pgxpool.Pool, email, code, name, password string, reset bool) (string, error) {
	name = Username(name)
	if !reset && !usernamePattern.MatchString(name) {
		return "", ErrInvalid
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	var id int64
	digest := Digest(strings.TrimSpace(code))
	if reset {
		err = tx.QueryRow(ctx, `SELECT id,username FROM app_users WHERE recovery_email=$1 AND reset_digest=$2 AND reset_until>now()
 AND role='public_analyst' AND NOT disabled AND deleted_at IS NULL AND NOT must_change_password FOR UPDATE`, email, digest).Scan(&id, &name)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrInvalid
		}
		if err != nil {
			return "", err
		}
	} else {
		tag, err := tx.Exec(ctx, "DELETE FROM app_signup_codes WHERE email_digest=$1 AND code_digest=$2 AND expires_at>now()", Digest(email), digest)
		if err != nil {
			return "", err
		}
		if tag.RowsAffected() != 1 {
			return "", ErrInvalid
		}
	}
	hash, err := HashPassword(password)
	if err != nil {
		return "", ErrInvalid
	}
	action := "self_registered"
	if reset {
		action = "email_password_reset"
		if _, err = tx.Exec(ctx, "UPDATE app_users SET password_hash=$2,reset_digest=NULL,reset_until=NULL WHERE id=$1", id, hash); err != nil {
			return "", err
		}
		if _, err = tx.Exec(ctx, "DELETE FROM app_sessions WHERE user_id=$1", id); err != nil {
			return "", err
		}
	} else {
		err = tx.QueryRow(ctx, `INSERT INTO app_users(username,password_hash,recovery_email,role,must_change_password)
 VALUES($1,$2,$3,'public_analyst',false) ON CONFLICT DO NOTHING RETURNING id`, name, hash, email).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrConflict
		}
		if err != nil {
			return "", err
		}
	}
	if _, err = tx.Exec(ctx, "INSERT INTO app_auth_events(subject_id,action) VALUES($1,$2)", id, action); err != nil {
		return "", err
	}
	return name, tx.Commit(ctx)
}
