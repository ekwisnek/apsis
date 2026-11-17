package alerts

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"math"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

var ErrInvalid = errors.New("invalid watchlist or alert rule")
var ErrNotFound = errors.New("watchlist, rule or alert not found")
var ErrConflict = errors.New("saved monitoring settings changed; reload before editing")
var ErrQuota = errors.New("monitoring limit reached: 20 watchlists, 20 rules and 200 objects per watchlist")
var ErrAccount = errors.New("account unavailable or password change required")

type Watchlist struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Notes    string  `json:"notes"`
	Objects  []int64 `json:"object_ids"`
	Revision string  `json:"revision"`
}
type Thresholds struct {
	Distance    float64 `json:"distance_km"`
	Horizon     float64 `json:"horizon_hours"`
	Perigee     float64 `json:"perigee_km"`
	Inclination float64 `json:"inclination_degrees"`
	MaxAge      float64 `json:"max_age_hours"`
}
type Rule struct {
	ID           string          `json:"id"`
	WatchlistID  string          `json:"watchlist_id"`
	Name         string          `json:"name"`
	Kind         string          `json:"kind"`
	Enabled      bool            `json:"enabled"`
	Settings     Thresholds      `json:"settings"`
	Revision     string          `json:"revision"`
	Initialized  bool            `json:"initialized"`
	LastFinished *time.Time      `json:"last_finished"`
	NextRun      time.Time       `json:"next_run"`
	Failures     int             `json:"failures"`
	LastError    string          `json:"last_error"`
	Pending      bool            `json:"pending"`
	Summary      json.RawMessage `json:"summary"`
}
type Event struct {
	ID             int64           `json:"id"`
	RuleID         string          `json:"rule_id"`
	RuleName       string          `json:"rule_name"`
	Kind           string          `json:"kind"`
	Title          string          `json:"title"`
	Objects        []int64         `json:"object_ids"`
	EventAt        time.Time       `json:"event_at"`
	CreatedAt      time.Time       `json:"created_at"`
	Evidence       json.RawMessage `json:"evidence"`
	ReadAt         *time.Time      `json:"read_at"`
	AcknowledgedAt *time.Time      `json:"acknowledged_at"`
}

func token() (string, error) {
	b := make([]byte, 16)
	_, err := rand.Read(b)
	return hex.EncodeToString(b), err
}
func text(s string, n int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= n && !strings.ContainsRune(s, 0)
}
func number(n, min, max float64) bool {
	return !math.IsNaN(n) && !math.IsInf(n, 0) && n >= min && n <= max
}
func ValidateWatchlist(w *Watchlist) error {
	w.Name = strings.TrimSpace(w.Name)
	if w.Name == "" || !text(w.Name, 200) || !text(w.Notes, 10000) || len(w.Objects) < 1 || len(w.Objects) > 200 {
		return ErrInvalid
	}
	sort.Slice(w.Objects, func(i, j int) bool { return w.Objects[i] < w.Objects[j] })
	for i, id := range w.Objects {
		if id < 1 || id > 999999999 || i > 0 && id == w.Objects[i-1] {
			return ErrInvalid
		}
	}
	return nil
}
func ValidateRule(r *Rule) error {
	r.Name = strings.TrimSpace(r.Name)
	s := r.Settings
	if r.Name == "" || !text(r.Name, 200) || len(r.WatchlistID) != 32 || !number(s.Distance, 0, 1000) || !number(s.Horizon, 0, 168) || !number(s.Perigee, 0, 100000) || !number(s.Inclination, 0, 180) || !number(s.MaxAge, 0, 8760) {
		return ErrInvalid
	}
	switch r.Kind {
	case "conjunction":
		if s.Distance <= 0 || s.Horizon < 1 {
			return ErrInvalid
		}
	case "low-perigee":
		if s.Perigee <= 0 || s.MaxAge < 1 {
			return ErrInvalid
		}
	case "orbital-change":
		if s.Perigee <= 0 || s.Inclination <= 0 || s.MaxAge < 1 {
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}
	return nil
}
func lockAccount(ctx context.Context, tx pgx.Tx, owner int64) error {
	var id int64
	err := tx.QueryRow(ctx, `SELECT id FROM app_users WHERE id=$1 AND NOT disabled AND deleted_at IS NULL AND NOT must_change_password FOR UPDATE`, owner).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrAccount
	}
	return err
}
func Lists(ctx context.Context, db *pgxpool.Pool, owner int64) ([]Watchlist, error) {
	rows, err := db.Query(ctx, `SELECT id,name,notes,object_ids,revision FROM watchlists WHERE owner_id=$1 ORDER BY lower(name),id`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Watchlist{}
	for rows.Next() {
		var w Watchlist
		if err = rows.Scan(&w.ID, &w.Name, &w.Notes, &w.Objects, &w.Revision); err != nil {
			return nil, err
		}
		items = append(items, w)
	}
	return items, rows.Err()
}
func Rules(ctx context.Context, db *pgxpool.Pool, owner int64) ([]Rule, error) {
	rows, err := db.Query(ctx, `SELECT r.id,r.watchlist_id,r.name,r.kind,r.enabled,r.settings,r.revision,j.initialized,j.last_finished,j.next_run,j.failures,j.last_error,(j.cursor<coalesce((SELECT max(id) FROM alert_source_events WHERE family=CASE WHEN r.kind='conjunction' THEN 'socrates' ELSE 'omm' END),0)),j.summary FROM alert_rules r JOIN alert_jobs j ON j.owner_id=r.owner_id AND j.rule_id=r.id WHERE r.owner_id=$1 ORDER BY r.created_at,r.id`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Rule{}
	for rows.Next() {
		var r Rule
		var raw []byte
		if err = rows.Scan(&r.ID, &r.WatchlistID, &r.Name, &r.Kind, &r.Enabled, &raw, &r.Revision, &r.Initialized, &r.LastFinished, &r.NextRun, &r.Failures, &r.LastError, &r.Pending, &r.Summary); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &r.Settings); err != nil {
			return nil, err
		}
		items = append(items, r)
	}
	return items, rows.Err()
}
func Save(ctx context.Context, db *pgxpool.Pool, owner int64, id, expected string, w *Watchlist, r *Rule, remove bool) (any, error) {
	if !remove {
		if w != nil {
			if err := ValidateWatchlist(w); err != nil {
				return nil, err
			}
		} else if r == nil {
			return nil, ErrInvalid
		} else if err := ValidateRule(r); err != nil {
			return nil, err
		}
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(context.Background())
	if err = lockAccount(ctx, tx, owner); err != nil {
		return nil, err
	}
	table := "watchlists"
	if w == nil {
		table = "alert_rules"
	}
	create := id == ""
	if create {
		if remove {
			return nil, ErrInvalid
		}
		var count int
		if err = tx.QueryRow(ctx, `SELECT count(*) FROM `+table+` WHERE owner_id=$1`, owner).Scan(&count); err != nil {
			return nil, err
		}
		if count >= 20 {
			return nil, ErrQuota
		}
		id, err = token()
		if err != nil {
			return nil, err
		}
	} else {
		var revision string
		if err = tx.QueryRow(ctx, `SELECT revision FROM `+table+` WHERE owner_id=$1 AND id=$2`, owner, id).Scan(&revision); errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		} else if err != nil {
			return nil, err
		}
		if revision != expected || expected == "" {
			return nil, ErrConflict
		}
	}
	if remove {
		_, err = tx.Exec(ctx, `DELETE FROM `+table+` WHERE owner_id=$1 AND id=$2`, owner, id)
		if err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, tx.Commit(ctx)
	}
	revision, err := token()
	if err != nil {
		return nil, err
	}
	if w != nil {
		w.ID = id
		w.Revision = revision
		_, err = tx.Exec(ctx, `INSERT INTO watchlists(owner_id,id,name,notes,object_ids,revision) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(owner_id,id) DO UPDATE SET name=excluded.name,notes=excluded.notes,object_ids=excluded.object_ids,revision=excluded.revision,updated_at=clock_timestamp()`, owner, id, w.Name, w.Notes, w.Objects, revision)
		if err != nil {
			return nil, err
		}
		// Membership edits restart dependent rule baselines; old notifications remain.
		if !create {
			if _, err = tx.Exec(ctx, `DELETE FROM alert_conditions WHERE owner_id=$1 AND rule_id IN(SELECT id FROM alert_rules WHERE owner_id=$1 AND watchlist_id=$2)`, owner, id); err != nil {
				return nil, err
			}
			_, err = tx.Exec(ctx, `UPDATE alert_jobs SET initialized=false,cursor=0,next_run=now(),failures=0,last_error='',summary='{}'::jsonb WHERE owner_id=$1 AND rule_id IN(SELECT id FROM alert_rules WHERE owner_id=$1 AND watchlist_id=$2)`, owner, id)
			if err != nil {
				return nil, err
			}
		}
		return w, tx.Commit(ctx)
	}
	var exists bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM watchlists WHERE owner_id=$1 AND id=$2)`, owner, r.WatchlistID).Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrNotFound
	}
	r.ID = id
	r.Revision = revision
	raw, _ := json.Marshal(r.Settings)
	_, err = tx.Exec(ctx, `INSERT INTO alert_rules(owner_id,id,watchlist_id,name,kind,enabled,settings,revision) VALUES($1,$2,$3,$4,$5,$6,$7::jsonb,$8) ON CONFLICT(owner_id,id) DO UPDATE SET watchlist_id=excluded.watchlist_id,name=excluded.name,kind=excluded.kind,enabled=excluded.enabled,settings=excluded.settings,revision=excluded.revision,updated_at=clock_timestamp()`, owner, id, r.WatchlistID, r.Name, r.Kind, r.Enabled, string(raw), revision)
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM alert_conditions WHERE owner_id=$1 AND rule_id=$2`, owner, id); err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO alert_jobs(owner_id,rule_id) VALUES($1,$2) ON CONFLICT(owner_id,rule_id) DO UPDATE SET initialized=false,cursor=0,next_run=now(),failures=0,last_error='',summary='{}'::jsonb`, owner, id)
	if err != nil {
		return nil, err
	}
	return r, tx.Commit(ctx)
}
func Inbox(ctx context.Context, db *pgxpool.Pool, owner, before int64, unread bool) ([]Event, error) {
	rows, err := db.Query(ctx, `SELECT e.id,e.rule_id,r.name,e.kind,e.title,e.object_ids,e.event_at,e.created_at,e.evidence,e.read_at,e.acknowledged_at FROM alert_events e JOIN alert_rules r ON r.owner_id=e.owner_id AND r.id=e.rule_id WHERE e.owner_id=$1 AND ($2::bigint=0 OR e.id<$2) AND (NOT $3 OR e.read_at IS NULL) ORDER BY e.id DESC LIMIT 50`, owner, before, unread)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Event{}
	for rows.Next() {
		var e Event
		if err = rows.Scan(&e.ID, &e.RuleID, &e.RuleName, &e.Kind, &e.Title, &e.Objects, &e.EventAt, &e.CreatedAt, &e.Evidence, &e.ReadAt, &e.AcknowledgedAt); err != nil {
			return nil, err
		}
		items = append(items, e)
	}
	return items, rows.Err()
}
func Mark(ctx context.Context, db *pgxpool.Pool, owner, id int64, ack bool) error {
	tag, err := db.Exec(ctx, `UPDATE alert_events SET read_at=coalesce(read_at,now()),acknowledged_at=CASE WHEN $3 THEN coalesce(acknowledged_at,now()) ELSE acknowledged_at END WHERE owner_id=$1 AND id=$2`, owner, id, ack)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}
