package alerts

import (
	"apsis/internal/catalog"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"log"
	"math"
	"time"
)

type sourceEvent struct {
	ID, ImportID         int64
	Family, Source, Hash string
	ImportedAt           time.Time
}
type elementState struct {
	ElementID   int64           `json:"element_id"`
	Epoch       time.Time       `json:"epoch"`
	Perigee     float64         `json:"perigee_km"`
	Inclination float64         `json:"inclination_degrees"`
	Active      bool            `json:"active"`
	ElementHash string          `json:"element_sha256"`
	Source      string          `json:"source"`
	SourceHash  string          `json:"source_sha256"`
	ImportedAt  time.Time       `json:"imported_at"`
	OMM         json.RawMessage `json:"omm"`
}

func hash(value any) string {
	raw, _ := json.Marshal(value)
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:])
}
func state(ctx context.Context, tx pgx.Tx, owner int64, rule, key string, out any) (bool, error) {
	var raw []byte
	err := tx.QueryRow(ctx, `SELECT state FROM alert_conditions WHERE owner_id=$1 AND rule_id=$2 AND key=$3`, owner, rule, key).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal(raw, out)
}
func putState(ctx context.Context, tx pgx.Tx, owner int64, rule, key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO alert_conditions(owner_id,rule_id,key,state) VALUES($1,$2,$3,$4::jsonb) ON CONFLICT(owner_id,rule_id,key) DO UPDATE SET state=excluded.state`, owner, rule, key, string(raw))
	return err
}
func emit(ctx context.Context, tx pgx.Tx, owner int64, r Rule, key, title string, objects []int64, at time.Time, evidence any) error {
	raw, err := json.Marshal(evidence)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO alert_events(owner_id,rule_id,event_key,kind,title,object_ids,event_at,evidence) VALUES($1,$2,$3,$4,$5,$6,$7,$8::jsonb) ON CONFLICT(owner_id,rule_id,event_key) DO NOTHING`, owner, r.ID, key, r.Kind, title, objects, at, string(raw))
	return err
}
func elementMetric(raw []byte) (elementState, int64, error) {
	m, id, epoch, err := catalog.Normalize(raw)
	if err != nil {
		return elementState{}, 0, err
	}
	n, e := m["MEAN_MOTION"].(float64), m["ECCENTRICITY"].(float64)
	a := math.Cbrt(398600.8 / math.Pow(n*2*math.Pi/86400, 2))
	return elementState{Epoch: epoch, Perigee: a*(1-e) - 6378.135, Inclination: m["INCLINATION"].(float64), OMM: append([]byte(nil), raw...)}, id, nil
}
func eligible(s elementState, r Rule, now time.Time) bool {
	age := now.Sub(s.Epoch).Hours()
	return age >= 0 && age <= r.Settings.MaxAge && s.Perigee > 0 && number(s.Perigee, 0, 1e9)
}
func evaluateElements(ctx context.Context, tx pgx.Tx, owner int64, r Rule, objects []int64, snapshot *sourceEvent, baseline bool, now time.Time) error {
	query := `SELECT DISTINCT ON(i.source,e.norad_id) i.source,i.sha256,i.imported_at,e.id,e.sha256,e.payload FROM imports i JOIN import_elements ie ON ie.import_id=i.id JOIN elements e ON e.id=ie.element_id WHERE NOT i.historical AND e.norad_id=ANY($1) AND ($2::bigint=0 OR i.id=$2) ORDER BY i.source,e.norad_id,e.epoch DESC,i.id DESC,e.id DESC`
	importID := int64(0)
	if snapshot != nil {
		importID = snapshot.ImportID
	}
	rows, err := tx.Query(ctx, query, objects, importID)
	if err != nil {
		return err
	}
	type candidate struct {
		Source, Hash, ElementHash string
		ImportedAt                time.Time
		ID                        int64
		Raw                       []byte
	}
	values := []candidate{}
	for rows.Next() {
		var c candidate
		if err = rows.Scan(&c.Source, &c.Hash, &c.ImportedAt, &c.ID, &c.ElementHash, &c.Raw); err != nil {
			rows.Close()
			return err
		}
		values = append(values, c)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, c := range values {
		next, id, e := elementMetric(c.Raw)
		if e != nil {
			return e
		}
		next.ElementID = c.ID
		next.ElementHash = c.ElementHash
		next.Source = c.Source
		next.SourceHash = c.Hash
		next.ImportedAt = c.ImportedAt
		key := "element:" + hash([]any{c.Source, id})
		var previous elementState
		found, e := state(ctx, tx, owner, r.ID, key, &previous)
		if e != nil {
			return e
		}
		if found && (next.Epoch.Before(previous.Epoch) || next.Epoch.Equal(previous.Epoch) && next.ElementHash == previous.ElementHash) {
			continue
		}
		// Missing, future, stale or below-surface elements cannot clear or rearm a condition.
		if !eligible(next, r, now) {
			continue
		}
		next.Active = next.Perigee <= r.Settings.Perigee
		evidence := map[string]any{"rule_settings": r.Settings, "rule_name": r.Name, "rule_revision": r.Revision, "watched_object_ids": objects, "object_id": id, "source": c.Source, "after": next, "evaluated_at": now, "method": "Descriptive WGS-72 mean elements; no maneuver verification, reentry forecast or safety assessment"}
		notify := false
		title := ""
		if r.Kind == "low-perigee" {
			notify = next.Active && (!found || !previous.Active)
			title = fmt.Sprintf("Low mean perigee detected · NORAD %d", id)
		} else if found && eligible(previous, r, now) {
			dp, di := math.Abs(next.Perigee-previous.Perigee), math.Abs(next.Inclination-previous.Inclination)
			notify = dp >= r.Settings.Perigee || di >= r.Settings.Inclination
			title = fmt.Sprintf("Mean-element change detected · NORAD %d", id)
			evidence["perigee_change_km"] = dp
			evidence["inclination_change_degrees"] = di
		}
		if found {
			evidence["before"] = previous
		}
		if notify && !baseline {
			if e = emit(ctx, tx, owner, r, hash([]any{r.Revision, c.Source, id, next.ElementHash}), title, []int64{id}, next.Epoch, evidence); e != nil {
				return e
			}
		}
		if e = putState(ctx, tx, owner, r.ID, key, next); e != nil {
			return e
		}
	}
	return nil
}

type reportState struct {
	Fingerprint string    `json:"fingerprint"`
	TCA         time.Time `json:"tca"`
}

func evaluateReports(ctx context.Context, tx pgx.Tx, owner int64, r Rule, objects []int64, snapshot *sourceEvent, baseline bool, now time.Time) error {
	id := int64(0)
	if snapshot != nil {
		id = snapshot.ImportID
	}
	rows, err := tx.Query(ctx, `WITH chosen AS(SELECT DISTINCT ON(source) id,source,sha256,observed_at,imported_at FROM enrichment_imports WHERE kind='socrates' AND ($1::bigint=0 OR id=$1) ORDER BY source,id DESC)
 SELECT i.source,i.sha256,i.observed_at,i.imported_at,a.data FROM chosen i JOIN analysis_rows a ON a.import_id=i.id WHERE ((a.data->>'primary_id')::bigint=ANY($2) OR (a.data->>'secondary_id')::bigint=ANY($2)) AND (a.data->>'miss_distance_km')::double precision<=$3 AND (a.data->>'tca')::timestamptz>=$4 AND (a.data->>'tca')::timestamptz<=$5 ORDER BY i.source,a.row_number LIMIT 2001`, id, objects, r.Settings.Distance, now, now.Add(time.Duration(r.Settings.Horizon*float64(time.Hour))))
	if err != nil {
		return err
	}
	type candidate struct {
		Source, Hash       string
		Observed, Imported time.Time
		Raw                []byte
	}
	values := []candidate{}
	for rows.Next() {
		var c candidate
		if err = rows.Scan(&c.Source, &c.Hash, &c.Observed, &c.Imported, &c.Raw); err != nil {
			rows.Close()
			return err
		}
		values = append(values, c)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if len(values) > 2000 {
		return fmt.Errorf("over 2000 matching reports in one snapshot; narrow the watchlist, horizon or distance threshold")
	}
	for _, c := range values {
		var report struct {
			Primary   int64     `json:"primary_id"`
			Secondary int64     `json:"secondary_id"`
			TCA       time.Time `json:"tca"`
			Distance  float64   `json:"miss_distance_km"`
			Speed     *float64  `json:"relative_speed_km_s"`
			Maximum   *float64  `json:"maximum_probability"`
		}
		if err = json.Unmarshal(c.Raw, &report); err != nil {
			return err
		}
		a, b := report.Primary, report.Secondary
		if a > b {
			a, b = b, a
		}
		key := "report:" + hash([]any{c.Source, a, b, report.TCA})
		fingerprint := hash([]any{report.Distance, report.Speed, report.Maximum})
		var previous reportState
		found, e := state(ctx, tx, owner, r.ID, key, &previous)
		if e != nil {
			return e
		}
		if found && previous.Fingerprint == fingerprint {
			continue
		}
		if !baseline {
			title := "New published close-approach report"
			if found {
				title = "Published close-approach report updated"
			}
			evidence := map[string]any{"rule_settings": r.Settings, "rule_name": r.Name, "rule_revision": r.Revision, "watched_object_ids": objects, "source": c.Source, "source_sha256": c.Hash, "source_observed_at": c.Observed, "source_imported_at": c.Imported, "report": json.RawMessage(c.Raw), "method": "CelesTrak SOCRATES Plus published GP screening. Maximum-model probability is not operator-covariance collision probability. Informational, not a safety assessment."}
			if e = emit(ctx, tx, owner, r, hash([]any{r.Revision, key, fingerprint}), title, []int64{a, b}, report.TCA, evidence); e != nil {
				return e
			}
		}
		if e = putState(ctx, tx, owner, r.ID, key, reportState{fingerprint, report.TCA}); e != nil {
			return e
		}
	}
	_, err = tx.Exec(ctx, `DELETE FROM alert_conditions WHERE owner_id=$1 AND rule_id=$2 AND key LIKE 'report:%' AND (state->>'tca')::timestamptz<$3`, owner, r.ID, now)
	return err
}

// RunDue claims account then job locks in the same order as account management.
// Evidence, condition state, event insertion and the source cursor commit together.
func RunDue(ctx context.Context, db *pgxpool.Pool, c Config, now time.Time) error {
	if !c.Enabled {
		return nil
	}
	timeout, _ := time.ParseDuration(c.Timeout)
	for i := 0; i < 20; i++ {
		jobctx, cancel := context.WithTimeout(ctx, timeout)
		ran, err := runOne(jobctx, db, c, now)
		cancel()
		if err != nil {
			var pgerr *pgconn.PgError
			if errors.As(err, &pgerr) && (pgerr.Code == "40001" || pgerr.Code == "40P01") {
				continue
			}
			_, _ = db.Exec(ctx, `UPDATE alert_processor_state SET last_poll=clock_timestamp(),last_error=$1 WHERE singleton`, "Alert processing failed; see application logs")
			return err
		}
		if !ran {
			break
		}
		if _, err = db.Exec(ctx, `UPDATE alert_processor_state SET last_poll=clock_timestamp() WHERE singleton`); err != nil {
			return err
		}
	}
	// Retention is separate from deduplication/condition state and source history.
	_, err := db.Exec(ctx, `DELETE FROM alert_events WHERE created_at<$1;`, now.Add(-time.Duration(c.RetentionDays)*24*time.Hour))
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `DELETE FROM alert_events e USING(SELECT id,row_number() OVER(PARTITION BY owner_id ORDER BY id DESC) n FROM alert_events) x WHERE e.id=x.id AND x.n>$1`, c.MaxEvents)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `UPDATE alert_processor_state SET last_poll=clock_timestamp(),last_error='' WHERE singleton`)
	return err
}
func runOne(ctx context.Context, db *pgxpool.Pool, c Config, now time.Time) (ran bool, resultErr error) {
	tx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return false, err
	}
	// Schema migrations take the exclusive version of this lock. Shared job
	// locks prevent migration/worker table-lock inversions during rollouts.
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock_shared(72819301)"); err != nil {
		return false, err
	}
	var owner int64
	var r Rule
	defer func() {
		_ = tx.Rollback(context.Background())
		var pgerr *pgconn.PgError
		serialization := errors.As(resultErr, &pgerr) && (pgerr.Code == "40001" || pgerr.Code == "40P01")
		if resultErr == nil || owner == 0 || r.ID == "" || serialization || errors.Is(resultErr, context.Canceled) {
			return
		}
		// A canceled connection cannot record its retry in the original transaction.
		// The last-finished guard prevents overwriting a succeeding replica's result.
		retryctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		every, _ := time.ParseDuration(c.Every)
		maximum, _ := time.ParseDuration(c.RetryMax)
		_, _ = db.Exec(retryctx, `UPDATE alert_jobs SET failures=failures+1,last_error='Evaluation interrupted; retry scheduled. Inspect application logs.',next_run=$3+least($4::double precision*power(2,least(failures,20)),$5::double precision)*interval '1 second' WHERE owner_id=$1 AND rule_id=$2 AND (last_finished IS NULL OR last_finished<$3)`, owner, r.ID, now, every.Seconds(), maximum.Seconds())
	}()
	due := `r.enabled AND NOT u.disabled AND u.deleted_at IS NULL AND NOT u.must_change_password AND (j.next_run<=$1 OR (j.failures=0 AND j.cursor<coalesce((SELECT max(id) FROM alert_source_events WHERE family=CASE WHEN r.kind='conjunction' THEN 'socrates' ELSE 'omm' END),0)))`
	err = tx.QueryRow(ctx, `SELECT u.id FROM app_users u JOIN alert_rules r ON r.owner_id=u.id JOIN alert_jobs j ON j.owner_id=u.id AND j.rule_id=r.id WHERE `+due+` ORDER BY j.next_run,r.id LIMIT 1 FOR UPDATE OF u SKIP LOCKED`, now).Scan(&owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var objects []int64
	var raw []byte
	var cursor int64
	err = tx.QueryRow(ctx, `SELECT r.id,r.name,r.kind,r.settings,r.revision,j.initialized,j.cursor,j.failures,w.object_ids FROM alert_rules r JOIN app_users u ON u.id=r.owner_id JOIN alert_jobs j ON j.owner_id=r.owner_id AND j.rule_id=r.id JOIN watchlists w ON w.owner_id=r.owner_id AND w.id=r.watchlist_id WHERE r.owner_id=$2 AND `+due+` ORDER BY j.next_run,r.id LIMIT 1 FOR UPDATE OF r,j`, now, owner).Scan(&r.ID, &r.Name, &r.Kind, &raw, &r.Revision, &r.Initialized, &cursor, &r.Failures, &objects)
	if err != nil {
		return false, err
	}
	if err = json.Unmarshal(raw, &r.Settings); err != nil {
		return false, err
	}
	if _, err = tx.Exec(ctx, `UPDATE alert_jobs SET last_started=$3 WHERE owner_id=$1 AND rule_id=$2`, owner, r.ID, now); err != nil {
		return false, err
	}
	savepoint, err := tx.Begin(ctx)
	if err != nil {
		return false, err
	}
	nextCursor, summary, evaluationError := evaluate(ctx, savepoint, owner, r, objects, cursor, c, now)
	every, _ := time.ParseDuration(c.Every)
	delay := every
	message := ""
	failures := 0
	if evaluationError != nil {
		if err = savepoint.Rollback(ctx); err != nil {
			return false, err
		}
		failures = r.Failures + 1
		max, _ := time.ParseDuration(c.RetryMax)
		for i := 1; i < failures && delay < max; i++ {
			delay *= 2
		}
		if delay > max {
			delay = max
		}
		message = "Evaluation failed; retry scheduled. Narrow very broad report rules or inspect application logs."
		if errors.Is(evaluationError, context.DeadlineExceeded) || ctx.Err() != nil {
			return false, evaluationError
		}
		log.Printf("alert evaluation %s failed: %v", r.ID, evaluationError)
	} else if err = savepoint.Commit(ctx); err != nil {
		return false, err
	}
	if evaluationError == nil {
		rawSummary, _ := json.Marshal(summary)
		_, err = tx.Exec(ctx, `UPDATE alert_jobs SET initialized=true,cursor=$3,next_run=$4,last_finished=$5,failures=0,last_error='',summary=$6::jsonb WHERE owner_id=$1 AND rule_id=$2`, owner, r.ID, nextCursor, now.Add(every), now, string(rawSummary))
	} else {
		_, err = tx.Exec(ctx, `UPDATE alert_jobs SET next_run=$3,failures=$4,last_error=$5 WHERE owner_id=$1 AND rule_id=$2`, owner, r.ID, now.Add(delay), failures, message)
	}
	if err != nil {
		return false, err
	}
	if evaluationError == nil {
		if _, err = tx.Exec(ctx, `DELETE FROM alert_events WHERE owner_id=$1 AND id IN(SELECT id FROM alert_events WHERE owner_id=$1 ORDER BY id DESC OFFSET $2)`, owner, c.MaxEvents); err != nil {
			return false, err
		}
	}
	return true, tx.Commit(ctx)
}
func evaluate(ctx context.Context, tx pgx.Tx, owner int64, r Rule, objects []int64, cursor int64, c Config, now time.Time) (int64, map[string]any, error) {
	family := "omm"
	if r.Kind == "conjunction" {
		family = "socrates"
	}
	var newest int64
	if err := tx.QueryRow(ctx, `SELECT coalesce(max(id),0) FROM alert_source_events WHERE family=$1`, family).Scan(&newest); err != nil {
		return cursor, nil, err
	}
	if !r.Initialized {
		cursor = newest
		if r.Kind == "conjunction" {
			if err := evaluateReports(ctx, tx, owner, r, objects, nil, true, now); err != nil {
				return cursor, nil, err
			}
		} else if err := evaluateElements(ctx, tx, owner, r, objects, nil, true, now); err != nil {
			return cursor, nil, err
		}
	} else {
		rows, err := tx.Query(ctx, `SELECT id,family,import_id,source,sha256,imported_at FROM alert_source_events WHERE family=$1 AND id>$2 ORDER BY id LIMIT $3`, family, cursor, c.Batch)
		if err != nil {
			return cursor, nil, err
		}
		events := []sourceEvent{}
		for rows.Next() {
			var s sourceEvent
			if err = rows.Scan(&s.ID, &s.Family, &s.ImportID, &s.Source, &s.Hash, &s.ImportedAt); err != nil {
				rows.Close()
				return cursor, nil, err
			}
			events = append(events, s)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return cursor, nil, err
		}
		for _, s := range events {
			if r.Kind == "conjunction" {
				err = evaluateReports(ctx, tx, owner, r, objects, &s, false, now)
			} else {
				err = evaluateElements(ctx, tx, owner, r, objects, &s, false, now)
			}
			if err != nil {
				return cursor, nil, err
			}
			cursor = s.ID
		}
		// Revisit the latest retained reports as their TCA enters the rule's horizon.
		if r.Kind == "conjunction" && cursor == newest {
			if err = evaluateReports(ctx, tx, owner, r, objects, nil, false, now); err != nil {
				return cursor, nil, err
			}
		}
	}
	summary := map[string]any{"watched_objects": len(objects), "baseline_only": !r.Initialized, "caught_up": cursor == newest}
	var imported *time.Time
	table := "imports"
	where := ""
	if family == "socrates" {
		table = "enrichment_imports"
		where = " WHERE kind='socrates'"
	}
	if err := tx.QueryRow(ctx, `SELECT max(imported_at) FROM `+table+where).Scan(&imported); err != nil {
		return cursor, nil, err
	}
	summary["latest_retained_import"] = imported
	if family == "omm" {
		rows, err := tx.Query(ctx, `SELECT state FROM alert_conditions WHERE owner_id=$1 AND rule_id=$2`, owner, r.ID)
		if err != nil {
			return cursor, nil, err
		}
		available := map[int64]bool{}
		for rows.Next() {
			var raw []byte
			if err = rows.Scan(&raw); err != nil {
				rows.Close()
				return cursor, nil, err
			}
			var s elementState
			if err = json.Unmarshal(raw, &s); err != nil {
				rows.Close()
				return cursor, nil, err
			}
			if eligible(s, r, now) {
				var id int64
				_, id, err = elementMetric(s.OMM)
				if err != nil {
					rows.Close()
					return cursor, nil, err
				}
				available[id] = true
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return cursor, nil, err
		}
		summary["objects_with_eligible_elements"] = len(available)
		summary["objects_without_eligible_elements"] = len(objects) - len(available)
	}
	return cursor, summary, nil
}
