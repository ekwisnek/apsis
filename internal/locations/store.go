// Package locations stores private observing places and Earth regions.
package locations

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrInvalid = errors.New("invalid location: use a name, valid Earth coordinates and a single simple polygon")
var ErrNotFound = errors.New("saved location not found")
var ErrConflict = errors.New("saved location changed; reload it before updating or deleting")
var ErrQuota = errors.New("saved location limit reached (100 per account)")
var ErrAccount = errors.New("account unavailable or password change required")

type Document struct {
	Name      string      `json:"name"`
	Notes     string      `json:"notes"`
	Kind      string      `json:"kind"`
	Latitude  *float64    `json:"latitude,omitempty"`
	Longitude *float64    `json:"longitude,omitempty"`
	Elevation float64     `json:"elevation"`
	Polygon   [][]float64 `json:"polygon,omitempty"`
}
type Saved struct {
	ID       string `json:"id"`
	Revision string `json:"revision"`
	Document
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func finite(n, low, high float64) bool {
	return !math.IsNaN(n) && !math.IsInf(n, 0) && n >= low && n <= high
}
func validText(s string, max int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= max && !strings.ContainsRune(s, 0)
}
func Validate(d *Document) error {
	d.Name = strings.TrimSpace(d.Name)
	if d.Name == "" || !validText(d.Name, 200) || !validText(d.Notes, 10000) || !finite(d.Elevation, 0, 9000) {
		return ErrInvalid
	}
	if d.Kind == "place" {
		if d.Latitude == nil || d.Longitude == nil || !finite(*d.Latitude, -90, 90) || !finite(*d.Longitude, -180, 180) || len(d.Polygon) != 0 {
			return ErrInvalid
		}
		return nil
	}
	if d.Kind != "region" || d.Latitude != nil || d.Longitude != nil || len(d.Polygon) < 3 || len(d.Polygon) > 101 {
		return ErrInvalid
	}
	p := make([][]float64, len(d.Polygon))
	for i, v := range d.Polygon {
		if len(v) != 2 || !finite(v[0], -180, 180) || !finite(v[1], -90, 90) {
			return ErrInvalid
		}
		p[i] = append([]float64(nil), v...)
	}
	same := func(a, b []float64) bool { return a[0] == b[0] && a[1] == b[1] }
	if !same(p[0], p[len(p)-1]) {
		if len(p) > 100 {
			return ErrInvalid
		}
		p = append(p, append([]float64(nil), p[0]...))
	}
	if len(p) < 4 {
		return ErrInvalid
	}
	// Validate in a continuous longitude domain so dateline-crossing rings work.
	u := make([][]float64, len(p))
	for i, v := range p {
		u[i] = append([]float64(nil), v...)
		if i > 0 {
			for u[i][0]-u[i-1][0] > 180 {
				u[i][0] -= 360
			}
			for u[i][0]-u[i-1][0] < -180 {
				u[i][0] += 360
			}
		}
	}
	min, max, area := u[0][0], u[0][0], 0.0
	for i := 0; i < len(u)-1; i++ {
		if same(p[i], p[i+1]) {
			return ErrInvalid
		}
		min = math.Min(min, u[i][0])
		max = math.Max(max, u[i][0])
		area += u[i][0]*u[i+1][1] - u[i+1][0]*u[i][1]
	}
	if max-min > 180 || math.Abs(u[0][0]-u[len(u)-1][0]) > 1e-9 || math.Abs(area) < 1e-10 {
		return ErrInvalid
	}
	cross := func(a, b, c []float64) float64 { return (b[0]-a[0])*(c[1]-a[1]) - (b[1]-a[1])*(c[0]-a[0]) }
	on := func(a, b, c []float64) bool {
		return math.Abs(cross(a, b, c)) < 1e-10 && c[0] >= math.Min(a[0], b[0])-1e-10 && c[0] <= math.Max(a[0], b[0])+1e-10 && c[1] >= math.Min(a[1], b[1])-1e-10 && c[1] <= math.Max(a[1], b[1])+1e-10
	}
	for i := 0; i < len(u)-1; i++ {
		for j := i + 2; j < len(u)-1; j++ {
			if i == 0 && j == len(u)-2 {
				continue
			}
			a, b, c, d := u[i], u[i+1], u[j], u[j+1]
			if cross(a, b, c)*cross(a, b, d) < 0 && cross(c, d, a)*cross(c, d, b) < 0 || on(a, b, c) || on(a, b, d) || on(c, d, a) || on(c, d, b) {
				return ErrInvalid
			}
		}
	}
	d.Polygon = p
	return nil
}
func token() (string, error) {
	b := make([]byte, 16)
	_, err := rand.Read(b)
	return hex.EncodeToString(b), err
}
func List(ctx context.Context, db *pgxpool.Pool, owner int64) ([]Saved, error) {
	rows, err := db.Query(ctx, `SELECT id,revision,document,created_at,updated_at FROM saved_locations WHERE owner_id=$1 ORDER BY lower(name),id`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Saved{}
	for rows.Next() {
		var s Saved
		var raw []byte
		if err = rows.Scan(&s.ID, &s.Revision, &raw, &s.CreatedAt, &s.UpdatedAt); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &s.Document); err != nil {
			return nil, err
		}
		result = append(result, s)
	}
	return result, rows.Err()
}
func Get(ctx context.Context, db *pgxpool.Pool, owner int64, id string) (Saved, error) {
	var s Saved
	var raw []byte
	err := db.QueryRow(ctx, `SELECT id,revision,document,created_at,updated_at FROM saved_locations WHERE owner_id=$1 AND id=$2`, owner, id).Scan(&s.ID, &s.Revision, &raw, &s.CreatedAt, &s.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, ErrNotFound
	}
	if err != nil {
		return s, err
	}
	err = json.Unmarshal(raw, &s.Document)
	return s, err
}
func Write(ctx context.Context, db *pgxpool.Pool, owner int64, id, expected string, doc *Document, remove bool) (Saved, error) {
	var result Saved
	if !remove {
		if err := Validate(doc); err != nil {
			return result, err
		}
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return result, err
	}
	defer tx.Rollback(context.Background())
	var account int64
	if err = tx.QueryRow(ctx, `SELECT id FROM app_users WHERE id=$1 AND NOT disabled AND deleted_at IS NULL AND NOT must_change_password FOR UPDATE`, owner).Scan(&account); errors.Is(err, pgx.ErrNoRows) {
		return result, ErrAccount
	} else if err != nil {
		return result, err
	}
	create := id == ""
	if create {
		if remove || expected != "" {
			return result, ErrInvalid
		}
		var count int
		if err = tx.QueryRow(ctx, `SELECT count(*) FROM saved_locations WHERE owner_id=$1`, owner).Scan(&count); err != nil {
			return result, err
		}
		if count >= 100 {
			return result, ErrQuota
		}
		id, err = token()
		if err != nil {
			return result, err
		}
	} else {
		var previous string
		if err = tx.QueryRow(ctx, `SELECT revision FROM saved_locations WHERE owner_id=$1 AND id=$2`, owner, id).Scan(&previous); errors.Is(err, pgx.ErrNoRows) {
			return result, ErrNotFound
		} else if err != nil {
			return result, err
		}
		if expected == "" || previous != expected {
			return result, ErrConflict
		}
	}
	if remove {
		_, err = tx.Exec(ctx, `DELETE FROM saved_locations WHERE owner_id=$1 AND id=$2`, owner, id)
		if err != nil {
			return result, err
		}
		return result, tx.Commit(ctx)
	}
	revision, err := token()
	if err != nil {
		return result, err
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return result, ErrInvalid
	}
	result.ID = id
	result.Revision = revision
	result.Document = *doc
	err = tx.QueryRow(ctx, `INSERT INTO saved_locations(owner_id,id,name,revision,document) VALUES($1,$2,$3,$4,$5::jsonb) ON CONFLICT(owner_id,id) DO UPDATE SET name=excluded.name,revision=excluded.revision,document=excluded.document,updated_at=clock_timestamp() RETURNING created_at,updated_at`, owner, id, doc.Name, revision, string(raw)).Scan(&result.CreatedAt, &result.UpdatedAt)
	if err != nil {
		return result, err
	}
	return result, tx.Commit(ctx)
}
