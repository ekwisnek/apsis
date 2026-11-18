package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// These are documented safety floors, not schedules. All actual task intervals
// come from the deployment file. GCAT publishes no numerical polling limit;
// daily is a deliberately conservative application policy, not a provider claim.
func PolicyMinimum(provider string) time.Duration {
	if isGPProvider(provider) {
		return 2 * time.Hour
	}
	switch provider {
	case "satnogs-satellites", "satnogs-transmitters":
		return 24 * time.Hour // Conservative metadata polling policy, not a published SatNOGS quota.
	case "launches-upcoming", "launches-recent":
		return time.Hour
	case "socrates":
		return 12 * time.Hour
	case "gfz-kp":
		return 24 * time.Hour // Conservative application policy, not a published API quota.
	case "noaa-alerts":
		return 15 * time.Minute // Conservative polling floor; bulletins are event driven.
	case "noaa-kp":
		return 3 * time.Hour
	case "noaa-f107":
		return 24 * time.Hour
	case "satcat":
		return 12 * time.Hour
	case "gcat", "gcat-extended", "satcat-owners", "satcat-sites", "gcat-orgs":
		return 24 * time.Hour
	}
	return 0
}
func parseRetryAfter(value string, now time.Time) *time.Time {
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil && seconds >= 0 && seconds < 315360000 {
		t := now.Add(time.Duration(seconds) * time.Second)
		return &t
	}
	if t, err := http.ParseTime(value); err == nil && t.After(now) {
		return &t
	}
	return nil
}

type ScheduleTask struct {
	Provider string        `json:"provider"`
	Interval string        `json:"interval"`
	Every    time.Duration `json:"-"`
}
type ScheduleConfig struct {
	MaxBackoff string         `json:"max_backoff"`
	Tasks      []ScheduleTask `json:"tasks"`
	Backoff    time.Duration  `json:"-"`
}

func LoadSchedules(path string) (ScheduleConfig, error) {
	var c ScheduleConfig
	if path == "" {
		return c, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return c, err
	}
	defer f.Close()
	decoder := json.NewDecoder(io.LimitReader(f, 64<<10))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&c); err != nil {
		return c, err
	}
	if err = decoder.Decode(new(any)); err != io.EOF {
		return c, fmt.Errorf("unexpected trailing schedule data")
	}
	c.Backoff, err = time.ParseDuration(c.MaxBackoff)
	if err != nil || c.Backoff <= 0 || c.Backoff > 365*24*time.Hour {
		return c, fmt.Errorf("max_backoff must be a positive duration up to 8760h")
	}
	known := map[string]bool{}
	for _, p := range Providers() {
		known[p.Name] = true
	}
	seen := map[string]bool{}
	for i := range c.Tasks {
		t := &c.Tasks[i]
		t.Every, err = time.ParseDuration(t.Interval)
		if !known[t.Provider] || seen[t.Provider] || err != nil || t.Every < PolicyMinimum(t.Provider) || t.Every > c.Backoff {
			return c, fmt.Errorf("invalid schedule for %q: unique known provider and interval between %s and max_backoff required", t.Provider, PolicyMinimum(t.Provider))
		}
		seen[t.Provider] = true
	}
	return c, nil
}
func ConfigureSchedules(ctx context.Context, db *pgxpool.Pool, c ScheduleConfig, now time.Time) error {
	for _, t := range c.Tasks {
		_, err := db.Exec(ctx, `INSERT INTO schedule_state(provider,interval_seconds,next_run)
   VALUES($1,$2,coalesce((SELECT max(started_at) FROM pull_runs WHERE provider=$1),$3::timestamptz)+$2::bigint*interval '1 second')
   ON CONFLICT(provider) DO UPDATE SET interval_seconds=$2,next_run=CASE WHEN schedule_state.interval_seconds<>$2 THEN greatest($3::timestamptz,coalesce(schedule_state.last_started,$3::timestamptz)+$2::bigint*interval '1 second') ELSE schedule_state.next_run END`, t.Provider, int64(t.Every.Seconds()), now)
		if err != nil {
			return err
		}
	}
	return nil
}

type PullRunner func(context.Context, *pgxpool.Pool, Provider, *http.Client) (PullResult, error)

// Claim before work so restarts never cause a rapid catch-up loop. Provider locks
// in Pull serialize manual and scheduled requests across application instances.
func RunDue(ctx context.Context, db *pgxpool.Pool, c ScheduleConfig, now time.Time, run PullRunner) error {
	providers := map[string]Provider{}
	for _, p := range Providers() {
		providers[p.Name] = p
	}
	for _, task := range c.Tasks {
		var failures int
		err := db.QueryRow(ctx, `UPDATE schedule_state SET next_run=$2,last_started=$3 WHERE provider=$1 AND NOT halted AND next_run<=$3 RETURNING failures`, task.Provider, now.Add(task.Every), now).Scan(&failures)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			return err
		}
		result, pullErr := run(ctx, db, providers[task.Provider], nil)
		next := now.Add(task.Every)
		halted := false
		message := ""
		if result.NextEligible != nil && result.NextEligible.After(next) {
			next = *result.NextEligible
		}
		if pullErr != nil {
			failures++
			message = pullErr.Error()
			halted = result.HTTPStatus != 0 || result.Outcome == "blocked"
			delay := task.Every
			for i := 1; i < failures && delay < c.Backoff; i++ {
				delay *= 2
			}
			if delay > c.Backoff {
				delay = c.Backoff
			}
			if now.Add(delay).After(next) {
				next = now.Add(delay)
			}
			log.Printf("scheduled pull %s failed (halted=%t): %v", task.Provider, halted, pullErr)
		} else {
			failures = 0
			log.Printf("scheduled pull %s: %s", task.Provider, result.Outcome)
		}
		if result.RetryAfter != nil && result.RetryAfter.After(next) {
			next = *result.RetryAfter
		}
		_, err = db.Exec(ctx, "UPDATE schedule_state SET next_run=greatest(next_run,$2),last_finished=now(),halted=$3,failures=$4,last_error=$5 WHERE provider=$1", task.Provider, next, halted, failures, message)
		if err != nil {
			return err
		}
	}
	return nil
}
func StartScheduler(ctx context.Context, db *pgxpool.Pool, c ScheduleConfig) {
	if len(c.Tasks) == 0 {
		return
	}
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			if err := RunDue(ctx, db, c, time.Now().UTC(), Pull); err != nil && ctx.Err() == nil {
				log.Printf("scheduler: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}
func ResumeSchedule(ctx context.Context, db *pgxpool.Pool, provider string) error {
	floor := PolicyMinimum(provider)
	if floor == 0 {
		return fmt.Errorf("unknown provider")
	}
	_, err := db.Exec(ctx, `UPDATE schedule_state SET halted=false,failures=0,last_error='',next_run=greatest(next_run,coalesce((SELECT max(started_at)+$2::bigint*interval '1 second' FROM pull_runs WHERE provider=$1),now()),coalesce((SELECT max(retry_after) FROM pull_runs WHERE provider=$1),now())) WHERE provider=$1`, provider, int64(floor.Seconds()))
	return err
}
func ScheduleStatus(ctx context.Context, db *pgxpool.Pool) ([]map[string]any, error) {
	rows, err := db.Query(ctx, "SELECT provider,interval_seconds,next_run,last_started,last_finished,halted,failures,last_error FROM schedule_state ORDER BY provider")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []map[string]any{}
	for rows.Next() {
		values, e := rows.Values()
		if e != nil {
			return nil, e
		}
		entry := map[string]any{}
		for i, f := range rows.FieldDescriptions() {
			entry[f.Name] = values[i]
		}
		result = append(result, entry)
	}
	return result, rows.Err()
}
