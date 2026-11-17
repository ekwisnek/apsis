// Package investigations stores private, owner-scoped analysis documents.
// Stored evidence is inert JSON: saving never imports catalog records or fetches URLs.
package investigations

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const MaxDocumentBytes = 64 << 20

var ErrInvalid = errors.New("invalid investigation")
var ErrNotFound = errors.New("saved investigation not found")
var ErrConflict = errors.New("saved investigation changed; open the latest saved copy or save your draft as a new copy")
var ErrQuota = errors.New("saved investigation storage limit reached; delete saved work or export JSON")
var ErrAccount = errors.New("account is unavailable or requires a password change")
var identifier = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,120}$`)
var RevisionPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)
var tools = map[string]bool{"history": true, "passes": true, "changes": true, "sources": true, "supgp": true, "conjunctions": true, "lifecycle": true, "decay": true, "anomalies": true, "weather": true, "observation": true, "revisit": true, "fleets": true, "launch-events": true, "launches": true, "related": true}

type Document struct {
	Format    string `json:"format"`
	Version   int    `json:"version"`
	ID        string `json:"id"`
	Title     string `json:"title"`
	Notes     string `json:"notes"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	Runs      []Run  `json:"runs"`
}
type Run struct {
	ID          string `json:"id"`
	Mode        string `json:"mode"`
	DerivedFrom string `json:"derived_from,omitempty"`
	Snapshot    struct {
		Tool        string          `json:"tool"`
		Engine      string          `json:"engine"`
		StartedAt   string          `json:"started_at"`
		CompletedAt string          `json:"completed_at"`
		Inputs      json.RawMessage `json:"inputs"`
		Evidence    json.RawMessage `json:"evidence,omitempty"`
		Output      json.RawMessage `json:"output,omitempty"`
	} `json:"snapshot"`
}
type Summary struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	RunCount  int       `json:"run_count"`
	Bytes     int64     `json:"bytes"`
	Revision  string    `json:"revision"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
type Saved struct {
	Summary
	Document json.RawMessage `json:"document"`
}
type Limits struct {
	Count int
	Bytes int64
}

// Reject ambiguous JSON, prototype-related keys, excessive nesting, invalid
// Unicode and NUL before storage before storage.
func checkJSON(d *json.Decoder, depth int) error {
	if depth > 100 {
		return ErrInvalid
	}
	token, err := d.Token()
	if err != nil {
		return ErrInvalid
	}
	if s, ok := token.(string); ok && strings.ContainsRune(s, 0) {
		return ErrInvalid
	}
	if n, ok := token.(json.Number); ok {
		value, e := strconv.ParseFloat(string(n), 64)
		if e != nil || math.IsInf(value, 0) || math.IsNaN(value) {
			return ErrInvalid
		}
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := map[string]bool{}
		for d.More() {
			key, e := d.Token()
			if e != nil {
				return ErrInvalid
			}
			s, ok := key.(string)
			if !ok || seen[s] || s == "__proto__" || s == "constructor" || s == "prototype" || strings.ContainsRune(s, 0) {
				return ErrInvalid
			}
			seen[s] = true
			if err = checkJSON(d, depth+1); err != nil {
				return err
			}
		}
	case '[':
		for d.More() {
			if err = checkJSON(d, depth+1); err != nil {
				return err
			}
		}
	default:
		return ErrInvalid
	}
	_, err = d.Token()
	if err != nil {
		return ErrInvalid
	}
	return nil
}
func text(value string, max int) bool {
	return utf8.ValidString(value) && len(utf16.Encode([]rune(value))) <= max && !strings.ContainsRune(value, 0)
}
func object(raw json.RawMessage) bool {
	return len(bytes.TrimSpace(raw)) > 0 && bytes.TrimSpace(raw)[0] == '{'
}

// Validate enforces storage envelope/version, structural snapshot shape and run
// lineage. The browser additionally validates every tool's numerical contract
// before save/open/import; the server does not certify calculated results.
func Validate(raw []byte) (Document, error) {
	var doc Document
	if len(raw) > MaxDocumentBytes || !utf8.Valid(raw) {
		return doc, ErrInvalid
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := checkJSON(decoder, 0); err != nil {
		return doc, ErrInvalid
	}
	if _, err := decoder.Token(); err != io.EOF {
		return doc, ErrInvalid
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&doc); err != nil {
		return doc, ErrInvalid
	}
	created, e1 := time.Parse(time.RFC3339Nano, doc.CreatedAt)
	updated, e2 := time.Parse(time.RFC3339Nano, doc.UpdatedAt)
	if doc.Format != "apsis-investigation" || doc.Version != 1 || !identifier.MatchString(doc.ID) || !text(doc.Title, 200) || strings.TrimSpace(doc.Title) == "" || !text(doc.Notes, 20000) || e1 != nil || e2 != nil || created.After(updated) || len(doc.Runs) < 1 || len(doc.Runs) > 10 {
		return doc, ErrInvalid
	}
	seen := map[string]bool{}
	for _, run := range doc.Runs {
		s := run.Snapshot
		start, e1 := time.Parse(time.RFC3339Nano, s.StartedAt)
		end, e2 := time.Parse(time.RFC3339Nano, s.CompletedAt)
		if !identifier.MatchString(run.ID) || seen[run.ID] || !tools[s.Tool] || !text(s.Engine, 200) || s.Engine == "" || e1 != nil || e2 != nil || start.After(end) || !object(s.Inputs) {
			return doc, ErrInvalid
		}
		if run.Mode != "captured" && run.Mode != "reproduced" && run.Mode != "latest" {
			return doc, ErrInvalid
		}
		if run.DerivedFrom != "" && !seen[run.DerivedFrom] {
			return doc, ErrInvalid
		}
		if s.Tool == "changes" {
			if !object(s.Output) {
				return doc, ErrInvalid
			}
		} else if !object(s.Evidence) || (s.Tool != "history" && !object(s.Output)) {
			return doc, ErrInvalid
		}
		seen[run.ID] = true
	}
	return doc, nil
}
func List(ctx context.Context, db *pgxpool.Pool, owner int64) ([]Summary, error) {
	rows, err := db.Query(ctx, `SELECT id,title,run_count,payload_bytes,revision,created_at,updated_at FROM saved_investigations WHERE owner_id=$1 ORDER BY updated_at DESC,id LIMIT 1000`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Summary{}
	for rows.Next() {
		var s Summary
		if err = rows.Scan(&s.ID, &s.Title, &s.RunCount, &s.Bytes, &s.Revision, &s.CreatedAt, &s.UpdatedAt); err != nil {
			return nil, err
		}
		result = append(result, s)
	}
	return result, rows.Err()
}
func Get(ctx context.Context, db *pgxpool.Pool, owner int64, id string) (Saved, error) {
	var s Saved
	err := db.QueryRow(ctx, `SELECT id,title,run_count,payload_bytes,revision,created_at,updated_at,document FROM saved_investigations WHERE owner_id=$1 AND id=$2`, owner, id).Scan(&s.ID, &s.Title, &s.RunCount, &s.Bytes, &s.Revision, &s.CreatedAt, &s.UpdatedAt, &s.Document)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, ErrNotFound
	}
	return s, err
}
func accountLock(ctx context.Context, tx pgx.Tx, owner int64) error {
	var id int64
	err := tx.QueryRow(ctx, "SELECT id FROM app_users WHERE id=$1 AND NOT disabled AND deleted_at IS NULL AND NOT must_change_password FOR UPDATE", owner).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrAccount
	}
	return err
}
func Save(ctx context.Context, db *pgxpool.Pool, owner int64, raw []byte, expected string, limits Limits) (Summary, error) {
	var result Summary
	doc, err := Validate(raw)
	if err != nil {
		return result, err
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return result, err
	}
	defer tx.Rollback(context.Background())
	if err = accountLock(ctx, tx, owner); err != nil {
		return result, err
	}
	var previous string
	var oldBytes int64
	err = tx.QueryRow(ctx, "SELECT revision,payload_bytes FROM saved_investigations WHERE owner_id=$1 AND id=$2", owner, doc.ID).Scan(&previous, &oldBytes)
	exists := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return result, err
	}
	if expected == "" && exists {
		return result, ErrConflict
	}
	if expected != "" {
		if !exists {
			return result, ErrNotFound
		}
		if previous != expected {
			return result, ErrConflict
		}
	}
	var count int
	var used int64
	if err = tx.QueryRow(ctx, "SELECT count(*),coalesce(sum(payload_bytes),0) FROM saved_investigations WHERE owner_id=$1", owner).Scan(&count, &used); err != nil {
		return result, err
	}
	if (!exists && count >= limits.Count) || used-oldBytes+int64(len(raw)) > limits.Bytes {
		return result, ErrQuota
	}
	token := make([]byte, 16)
	if _, err = rand.Read(token); err != nil {
		return result, err
	}
	revision := hex.EncodeToString(token)
	err = tx.QueryRow(ctx, `INSERT INTO saved_investigations(owner_id,id,title,run_count,payload_bytes,revision,document) VALUES($1,$2,$3,$4,$5,$6,$7::json) ON CONFLICT(owner_id,id) DO UPDATE SET title=excluded.title,run_count=excluded.run_count,payload_bytes=excluded.payload_bytes,revision=excluded.revision,document=excluded.document,updated_at=clock_timestamp() RETURNING id,title,run_count,payload_bytes,revision,created_at,updated_at`, owner, doc.ID, doc.Title, len(doc.Runs), len(raw), revision, string(raw)).Scan(&result.ID, &result.Title, &result.RunCount, &result.Bytes, &result.Revision, &result.CreatedAt, &result.UpdatedAt)
	if err != nil {
		return result, err
	}
	return result, tx.Commit(ctx)
}
func Delete(ctx context.Context, db *pgxpool.Pool, owner int64, id, expected string) error {
	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if err = accountLock(ctx, tx, owner); err != nil {
		return err
	}
	var revision string
	if err = tx.QueryRow(ctx, "SELECT revision FROM saved_investigations WHERE owner_id=$1 AND id=$2", owner, id).Scan(&revision); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if revision != expected {
		return ErrConflict
	}
	if _, err = tx.Exec(ctx, "DELETE FROM saved_investigations WHERE owner_id=$1 AND id=$2", owner, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func ValidID(id string) bool { return identifier.MatchString(id) }
func Preconditions(value string) (string, error) {
	if value == "" {
		return "", fmt.Errorf("If-Match is required")
	}
	if len(value) != 34 || value[0] != '"' || value[33] != '"' || !RevisionPattern.MatchString(value[1:33]) {
		return "", ErrInvalid
	}
	return value[1:33], nil
}
