package alerts

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/jackc/pgx/v5/pgxpool"
	"io"
	"log"
	"os"
	"time"
)

type Config struct {
	Enabled            bool   `json:"enabled"`
	Poll               string `json:"poll_interval"`
	Every              string `json:"evaluation_interval"`
	Timeout            string `json:"job_timeout"`
	RetryMax           string `json:"retry_max"`
	BrowserPollSeconds int    `json:"browser_poll_seconds"`
	RetentionDays      int    `json:"retention_days"`
	MaxEvents          int    `json:"max_events_per_account"`
	Batch              int    `json:"source_batch"`
}

func LoadConfig(path string) (Config, error) {
	var c Config
	if path == "" {
		return c, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return c, err
	}
	defer f.Close()
	d := json.NewDecoder(io.LimitReader(f, 16384))
	d.DisallowUnknownFields()
	if err = d.Decode(&c); err != nil {
		return c, err
	}
	if d.Decode(new(any)) != io.EOF {
		return c, fmt.Errorf("one alert configuration required")
	}
	if !c.Enabled {
		return c, nil
	}
	for _, v := range []struct {
		s        string
		min, max time.Duration
	}{{c.Poll, time.Second, time.Hour}, {c.Every, time.Minute, 24 * time.Hour}, {c.Timeout, time.Second, 2 * time.Minute}, {c.RetryMax, time.Minute, 24 * time.Hour}} {
		n, e := time.ParseDuration(v.s)
		if e != nil || n < v.min || n > v.max {
			return c, fmt.Errorf("invalid alert duration %q", v.s)
		}
	}
	every, _ := time.ParseDuration(c.Every)
	retry, _ := time.ParseDuration(c.RetryMax)
	if retry < every || c.BrowserPollSeconds < 10 || c.BrowserPollSeconds > 3600 || c.RetentionDays < 1 || c.RetentionDays > 3650 || c.MaxEvents < 100 || c.MaxEvents > 10000 || c.Batch < 1 || c.Batch > 100 {
		return c, fmt.Errorf("invalid alert limits")
	}
	return c, nil
}
func Configure(ctx context.Context, db *pgxpool.Pool, c Config) error {
	poll, _ := time.ParseDuration(c.Poll)
	_, err := db.Exec(ctx, `INSERT INTO alert_processor_state(singleton,enabled,browser_poll_seconds,worker_poll_seconds) VALUES(true,$1,$2,$3) ON CONFLICT(singleton) DO UPDATE SET enabled=excluded.enabled,browser_poll_seconds=excluded.browser_poll_seconds,worker_poll_seconds=excluded.worker_poll_seconds`, c.Enabled, c.BrowserPollSeconds, int(poll.Seconds()))
	return err
}
func Start(ctx context.Context, db *pgxpool.Pool, c Config) {
	if !c.Enabled {
		return
	}
	go func() {
		interval, _ := time.ParseDuration(c.Poll)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			err := RunDue(ctx, db, c, time.Now().UTC())
			if err != nil && ctx.Err() == nil {
				log.Printf("alert worker: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}
