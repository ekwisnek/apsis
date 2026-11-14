package catalog

import (
	"context"
	"fmt"
	"github.com/jackc/pgx/v5/pgxpool"
	"strings"
	"time"
)

type Decision struct {
	ID            int64     `json:"id"`
	ObservationID int64     `json:"observation_id"`
	ObjectID      int64     `json:"object_id"`
	Action        string    `json:"action"`
	Reviewer      string    `json:"reviewer"`
	Reason        string    `json:"reason"`
	DecidedAt     time.Time `json:"decided_at"`
}

// Decisions are append-only and apply to immutable source observations. A new
// snapshot needs its own decision; source evidence is never rewritten.
func Decide(ctx context.Context, db *pgxpool.Pool, d Decision) (Decision, error) {
	d.Reviewer = strings.TrimSpace(d.Reviewer)
	d.Reason = strings.TrimSpace(d.Reason)
	if d.ObservationID <= 0 || d.ObjectID <= 0 || (d.Action != "approve" && d.Action != "reject") || len(d.Reviewer) < 2 || len(d.Reviewer) > 120 || len(d.Reason) < 3 || len(d.Reason) > 2000 {
		return d, fmt.Errorf("observation, object, approve/reject, reviewer (2–120 characters), and reason (3–2000 characters) are required")
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return d, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(72819302)"); err != nil {
		return d, err
	}
	var current, objectExists bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM enrichment_rows r JOIN enrichment_imports i ON i.id=r.import_id
 WHERE r.id=$1 AND NOT EXISTS(SELECT 1 FROM enrichment_rows newer JOIN enrichment_imports ni ON ni.id=newer.import_id WHERE ni.kind=i.kind AND ni.source=i.source AND newer.record_key=r.record_key AND (ni.observed_at,ni.id)>(i.observed_at,i.id))),
 EXISTS(SELECT 1 FROM objects WHERE norad_id=$2)`, d.ObservationID, d.ObjectID).Scan(&current, &objectExists)
	if err != nil {
		return d, err
	}
	if !current || !objectExists {
		return d, fmt.Errorf("observation is missing or superseded, or object does not exist")
	}
	err = tx.QueryRow(ctx, `INSERT INTO identity_decisions(observation_id,object_id,action,reviewer,reason) VALUES($1,$2,$3,$4,$5) RETURNING id,decided_at`, d.ObservationID, d.ObjectID, d.Action, d.Reviewer, d.Reason).Scan(&d.ID, &d.DecidedAt)
	if err != nil {
		return d, err
	}
	return d, tx.Commit(ctx)
}
func DecisionHistory(ctx context.Context, db *pgxpool.Pool, observation int64) ([]Decision, error) {
	rows, err := db.Query(ctx, "SELECT id,observation_id,object_id,action,reviewer,reason,decided_at FROM identity_decisions WHERE observation_id=$1 ORDER BY id DESC", observation)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Decision{}
	for rows.Next() {
		var d Decision
		if err = rows.Scan(&d.ID, &d.ObservationID, &d.ObjectID, &d.Action, &d.Reviewer, &d.Reason, &d.DecidedAt); err != nil {
			return nil, err
		}
		result = append(result, d)
	}
	return result, rows.Err()
}
