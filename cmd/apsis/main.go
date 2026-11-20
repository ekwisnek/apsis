package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"apsis/internal/alerts"
	"apsis/internal/auth"
	"apsis/internal/catalog"
	"apsis/internal/server"
	"bufio"
	"github.com/jackc/pgx/v5/pgxpool"
	"strings"
)

func main() {
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	command := "serve"
	if len(os.Args) > 1 {
		command = os.Args[1]
	}
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	username := flags.String("username", "", "local account username")
	manifest := flags.String("manifest", "", "archived snapshot manifest for offline revalidation")
	retentionFile := flags.String("retention-file", os.Getenv("APSIS_RETENTION_FILE"), "raw snapshot retention policy JSON file")
	apply := flags.Bool("apply", false, "apply raw snapshot expiration and payload cleanup")
	dryRun := flags.Bool("dry-run", false, "preview raw snapshot cleanup without changing files")
	snapshotDir := flags.String("snapshot-dir", os.Getenv("APSIS_SNAPSHOT_DIR"), "raw snapshot archive directory")
	backfill := flags.Bool("backfill-snapshots", false, "explicitly capture only missing raw responses, once, without the usual request floor")
	file := flags.String("file", "", "local snapshot file")
	source := flags.String("source", "local", "source provenance label (no URL is fetched)")
	observationID := flags.Int64("observation", 0, "immutable enrichment observation ID")
	objectID := flags.Int64("object", 0, "NORAD catalog object for review")
	historyFrom := flags.String("from", "", "first UTC day for a Space-Track GP history pull")
	historyThrough := flags.String("through", "", "last UTC day for a Space-Track GP history pull")
	action := flags.String("action", "", "approve or reject")
	reviewer := flags.String("reviewer", "", "reviewer attribution")
	reason := flags.String("reason", "", "evidence supporting the decision")
	provider := flags.String("provider", "", "built-in provider name, or all")
	kind := flags.String("kind", "omm", "import kind: omm, omm-json, satcat, gcat, socrates, noaa-kp, noaa-f107, cdm, or a dictionary kind")
	observed := flags.String("observed-at", "", "enrichment snapshot timestamp (RFC3339; defaults to import time)")
	addr := flags.String("addr", ":8080", "HTTP listen address")
	if command != "alerts-run-once" && command != "snapshots-prune" && command != "snapshots-status" && command != "account-bootstrap" && command != "account-reset-password" && command != "snapshot-revalidate" && command != "serve" && command != "import" && command != "enrichment-review" && command != "pull" && command != "pull-status" && command != "review" && command != "review-history" && command != "schedule-status" && command != "schedule-resume" && command != "seed" {
		return fmt.Errorf("usage: apsis serve | alerts-run-once | import --kind omm|satcat|gcat --file PATH --source LABEL | enrichment-review | pull --provider NAME | pull-status | seed --snapshot-dir PATH | snapshots-prune --retention-file PATH [--dry-run|--apply] | snapshots-status")
	}
	if len(os.Args) > 1 {
		if err := flags.Parse(os.Args[2:]); err != nil {
			return err
		}
	}
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}
	db, err := pgxpool.New(ctx, url)
	if err != nil {
		return err
	}
	defer db.Close()
	if err = catalog.Migrate(ctx, db); err != nil {
		return err
	}
	if (*apply || *dryRun) && command != "snapshots-prune" {
		return fmt.Errorf("--apply and --dry-run apply only to snapshots-prune")
	}
	if command == "snapshots-status" {
		result, e := catalog.RetentionStatus(ctx, db)
		if e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(result)
	}
	if command == "snapshots-prune" {
		if *apply && *dryRun {
			return fmt.Errorf("choose --apply or --dry-run")
		}
		if *retentionFile == "" {
			return fmt.Errorf("--retention-file or APSIS_RETENTION_FILE is required")
		}
		policy, e := catalog.LoadRetention(*retentionFile)
		if e != nil {
			return e
		}
		result, e := catalog.PruneSnapshots(ctx, db, *snapshotDir, policy, *apply, time.Now().UTC())
		if encodeErr := json.NewEncoder(os.Stdout).Encode(result); encodeErr != nil {
			return encodeErr
		}
		return e
	}
	if command == "account-bootstrap" || command == "account-reset-password" {
		if *username == "" {
			return fmt.Errorf("--username is required; supply the password as one line on stdin")
		}
		// Never accept secrets in process arguments, environment, or command output.
		reader := bufio.NewReaderSize(os.Stdin, 2048)
		line, e := reader.ReadString('\n')
		if e != nil && len(line) == 0 {
			return fmt.Errorf("read password from stdin: %w", e)
		}
		if len(line) > 1026 {
			return fmt.Errorf("password exceeds maximum length")
		}
		password := strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if command == "account-bootstrap" {
			u, e := auth.Bootstrap(ctx, db, *username, password)
			if e != nil {
				return e
			}
			return json.NewEncoder(os.Stdout).Encode(u)
		}
		if e := auth.SetPassword(ctx, db, 0, *username, password, "", true); e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]bool{"ok": true})
	}
	if *backfill && command != "pull" {
		return fmt.Errorf("--backfill-snapshots applies only to pull")
	}
	if command == "seed" {
		root := *snapshotDir
		if root == "" {
			root = "data/raw"
		}
		result, e := catalog.SeedSnapshots(ctx, db, root, *provider)
		if e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(result)
	}
	if command == "snapshot-revalidate" {
		if *manifest == "" {
			return fmt.Errorf("--manifest is required")
		}
		result, e := catalog.RevalidateSnapshot(ctx, db, *manifest)
		if e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(result)
	}
	if command == "import" {
		if *file == "" || *source == "" {
			return fmt.Errorf("--file and nonempty --source are required")
		}
		var snapshotTime time.Time
		if *observed != "" {
			snapshotTime, err = time.Parse(time.RFC3339, *observed)
			if err != nil {
				return fmt.Errorf("invalid --observed-at: %w", err)
			}
		}
		if (*kind == "omm" || *kind == "omm-json") && *observed != "" {
			return fmt.Errorf("--observed-at applies only to enrichment imports")
		}
		r, err := catalog.ImportSnapshot(ctx, db, *file, *kind, *source, snapshotTime)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(r)
	}
	if command == "review" {
		d, e := catalog.Decide(ctx, db, catalog.Decision{ObservationID: *observationID, ObjectID: *objectID, Action: *action, Reviewer: *reviewer, Reason: *reason})
		if e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(d)
	}
	if command == "review-history" {
		history, e := catalog.DecisionHistory(ctx, db, *observationID)
		if e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(history)
	}
	if command == "schedule-status" {
		status, e := catalog.ScheduleStatus(ctx, db)
		if e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(status)
	}
	if command == "schedule-resume" {
		return catalog.ResumeSchedule(ctx, db, *provider)
	}
	if command == "pull" {
		tasks := []catalog.Provider{}
		if *provider == "space-track-gp-history" {
			task, err := catalog.SpaceTrackHistoryProvider(*objectID, *historyFrom, *historyThrough, time.Now())
			if err != nil {
				return err
			}
			if *backfill {
				return fmt.Errorf("Space-Track GP history uses an explicit object and date range")
			}
			tasks = append(tasks, task)
		}
		for _, p := range catalog.Providers() {
			if p.Name == *provider || *provider == "all" {
				tasks = append(tasks, p)
			}
		}
		if len(tasks) == 0 {
			return fmt.Errorf("--provider must name a built-in provider or all")
		}
		results := []catalog.PullResult{}
		failures := []error{}
		for _, task := range tasks {
			result, e := catalog.PullWithSnapshots(ctx, db, task, nil, *snapshotDir, *backfill)
			results = append(results, result)
			if e != nil {
				failures = append(failures, fmt.Errorf("%s: %w", task.Name, e))
			}
		}
		if e := json.NewEncoder(os.Stdout).Encode(results); e != nil {
			return e
		}
		return errors.Join(failures...)
	}
	if command == "pull-status" {
		name := *provider
		if name == "all" {
			name = ""
		}
		history, e := catalog.PullHistoryForProvider(ctx, db, name)
		if e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(history)
	}
	if command == "enrichment-review" {
		records, err := catalog.Enrichment(ctx, db, 0, true)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(records)
	}
	if command == "alerts-run-once" {
		c, e := alerts.LoadConfig(os.Getenv("APSIS_ALERT_FILE"))
		if e != nil {
			return e
		}
		if !c.Enabled {
			return fmt.Errorf("alerts-run-once requires an enabled APSIS_ALERT_FILE")
		}
		return alerts.RunDue(ctx, db, c, time.Now().UTC())
	}
	schedules, e := catalog.LoadSchedules(os.Getenv("APSIS_SCHEDULE_FILE"))
	if e != nil {
		return fmt.Errorf("schedule configuration: %w", e)
	}
	if e = catalog.ConfigureSchedules(ctx, db, schedules, time.Now().UTC()); e != nil {
		return e
	}
	settings, e := server.LoadSettings()
	if e != nil {
		return e
	}
	retention, e := catalog.LoadRetention(*retentionFile)
	if e != nil {
		return fmt.Errorf("retention configuration: %w", e)
	}
	if e = catalog.ConfigureRetention(ctx, db, *snapshotDir, retention, time.Now().UTC()); e != nil {
		return fmt.Errorf("retention configuration: %w", e)
	}
	alertConfig, e := alerts.LoadConfig(os.Getenv("APSIS_ALERT_FILE"))
	if e != nil {
		return fmt.Errorf("alert configuration: %w", e)
	}
	if e = alerts.Configure(ctx, db, alertConfig); e != nil {
		return e
	}
	alerts.Start(ctx, db, alertConfig)
	catalog.StartRetention(ctx, db, *snapshotDir, retention)
	catalog.StartScheduler(ctx, db, schedules)
	srv := &http.Server{Addr: *addr, Handler: server.New(db, settings), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	log.Printf("Apsis listening on %s", *addr)
	if err = srv.ListenAndServe(); err != http.ErrServerClosed {
		return err
	}
	return nil
}
