package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// All archive readers/writers hold a shared lock; pruning holds it exclusively.
// This coordinates manual commands, scheduled work and rollout replicas.
const archiveLock = 72819306

type RetentionWindow struct {
	AcceptedDays int `json:"accepted_days"`
	RejectedDays int `json:"rejected_days"`
}
type RetentionConfig struct {
	RetentionWindow
	Enabled             bool                       `json:"enabled"`
	Interval            string                     `json:"interval"`
	PendingWarningHours int                        `json:"pending_warning_hours"`
	WarnBytes           int64                      `json:"warn_bytes"`
	Providers           map[string]RetentionWindow `json:"providers"`
	// Pins are provider/manifest-name or provider/SHA256, relative to the archive.
	Pins  []string      `json:"pins"`
	Every time.Duration `json:"-"`
}

func LoadRetention(path string) (RetentionConfig, error) {
	var c RetentionConfig
	if path == "" {
		return c, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return c, err
	}
	defer f.Close()
	d := json.NewDecoder(io.LimitReader(f, 1<<20))
	d.DisallowUnknownFields()
	if err = d.Decode(&c); err != nil {
		return c, err
	}
	if err = d.Decode(new(any)); err != io.EOF {
		return c, fmt.Errorf("unexpected trailing retention data")
	}
	return c, c.validate()
}
func (c *RetentionConfig) validate() error {
	var err error
	c.Every, err = time.ParseDuration(c.Interval)
	if err != nil || c.Every < time.Minute || c.Every > 365*24*time.Hour || c.Every%time.Second != 0 {
		return fmt.Errorf("retention interval must be whole seconds between 1m and 8760h")
	}
	valid := func(w RetentionWindow) bool {
		return w.AcceptedDays >= 1 && w.AcceptedDays <= 36500 && w.RejectedDays >= 1 && w.RejectedDays <= 36500
	}
	if !valid(c.RetentionWindow) || c.PendingWarningHours < 1 || c.PendingWarningHours > 8760 || c.WarnBytes < 0 {
		return fmt.Errorf("retention requires accepted/rejected days (1–36500), pending_warning_hours (1–8760), and nonnegative warn_bytes")
	}
	for provider, w := range c.Providers {
		if !snapshotProvider.MatchString(provider) || !valid(w) {
			return fmt.Errorf("invalid retention override for %q", provider)
		}
	}
	seen := map[string]bool{}
	for _, pin := range c.Pins {
		parts := strings.Split(pin, "/")
		if len(parts) != 2 || !snapshotProvider.MatchString(parts[0]) || parts[1] == "" || filepath.Base(parts[1]) != parts[1] || strings.Contains(parts[1], "\\") || (!snapshotDigest.MatchString(parts[1]) && !strings.HasSuffix(parts[1], ".manifest.json")) || seen[pin] {
			return fmt.Errorf("invalid or duplicate snapshot pin %q", pin)
		}
		seen[pin] = true
	}
	return nil
}

type RetentionCapture struct {
	Manifest   string    `json:"manifest"`
	Provider   string    `json:"provider"`
	SHA256     string    `json:"sha256"`
	Bytes      int64     `json:"bytes"`
	Validation string    `json:"validation"`
	ArchivedAt time.Time `json:"archived_at"`
	Reason     string    `json:"reason"`
}
type RetentionReport struct {
	At                    time.Time          `json:"at"`
	Apply                 bool               `json:"apply"`
	ArchiveRoot           string             `json:"archive_root"`
	ArchiveBytes          int64              `json:"archive_bytes"`
	PayloadBytes          int64              `json:"payload_bytes"`
	ReclaimableBytes      int64              `json:"reclaimable_bytes"`
	ProtectedPayloadBytes int64              `json:"protected_payload_bytes"`
	RemovedBytes          int64              `json:"removed_bytes"`
	ExpiredCaptures       int                `json:"expired_captures"`
	RemovedPayloads       int                `json:"removed_payloads"`
	Eligible              []RetentionCapture `json:"eligible"`
	Protected             []RetentionCapture `json:"protected"`
	Warnings              []string           `json:"warnings"`
}
type retentionEntry struct {
	path   string
	s      Snapshot
	expire bool
	reason string
}
type retentionPayload struct {
	path   string
	size   int64
	retain bool
}
type retentionPlan struct {
	report   RetentionReport
	entries  []*retentionEntry
	payloads map[string]*retentionPayload
}

// Refuse symlinked roots, provider directories, manifests and payloads. Only
// validated manifest-owned files can be deleted; unrelated local input is ignored.
func archiveRoot(root string) (string, error) {
	if root == "" {
		return "", fmt.Errorf("snapshot directory required")
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", err
	}
	if resolved != absolute {
		return "", fmt.Errorf("snapshot archive path must not contain symlinks")
	}
	info, err := os.Lstat(absolute)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("snapshot archive must be a directory")
	}
	return absolute, nil
}
func regularFile(path string) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected regular archive file: %s", path)
	}
	return info, nil
}

func planRetention(root string, c RetentionConfig, now time.Time, validators map[string]map[string]bool) (retentionPlan, error) {
	p := retentionPlan{report: RetentionReport{At: now, ArchiveRoot: root, Eligible: []RetentionCapture{}, Protected: []RetentionCapture{}, Warnings: []string{}}, payloads: map[string]*retentionPayload{}}
	paths, err := filepath.Glob(filepath.Join(root, "*", "*.manifest.json"))
	if err != nil {
		return p, err
	}
	latest := map[string]*retentionEntry{}
	matched := map[string]bool{}
	// Count all archive files, including files outside the managed manifest set.
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink in archive: %s", path)
		}
		if d.Type().IsRegular() {
			info, e := d.Info()
			if e != nil {
				return e
			}
			p.report.ArchiveBytes += info.Size()
		}
		return nil
	})
	if err != nil {
		return p, err
	}
	for _, path := range paths {
		if _, err = regularFile(path); err != nil {
			return p, err
		}
		s, e := readSnapshot(path)
		if e != nil {
			return p, e
		}
		entry := &retentionEntry{path: path, s: s}
		p.entries = append(p.entries, entry)
		if s.ExpiredAt == nil && s.Validation == "accepted" {
			old := latest[s.Provider]
			if old == nil || s.ArchivedAt.After(old.s.ArchivedAt) || (s.ArchivedAt.Equal(old.s.ArchivedAt) && path > old.path) {
				latest[s.Provider] = entry
			}
		}
	}
	for _, entry := range p.entries {
		s := entry.s
		relative, _ := filepath.Rel(root, entry.path)
		relative = filepath.ToSlash(relative)
		target := filepath.Join(filepath.Dir(entry.path), s.Payload)
		payload := p.payloads[target]
		if payload == nil {
			info, e := regularFile(target)
			if e != nil {
				if !os.IsNotExist(e) || s.ExpiredAt == nil {
					return p, fmt.Errorf("archive payload %s: %w", target, e)
				}
			} else {
				digest, size, hashErr := hashFile(target)
				if hashErr != nil {
					return p, hashErr
				}
				if digest != s.SHA256 || size != s.Bytes {
					return p, fmt.Errorf("snapshot checksum or size mismatch: %s", target)
				}
				payload = &retentionPayload{path: target, size: info.Size()}
				p.payloads[target] = payload
				p.report.PayloadBytes += info.Size()
			}
		}
		if s.ExpiredAt != nil {
			continue
		}
		// Check all live bytes before planning any destructive work.
		if payload.size != s.Bytes {
			return p, fmt.Errorf("capture size differs from shared payload: %s", entry.path)
		}
		for _, pin := range c.Pins {
			if pin == relative || pin == s.Provider+"/"+s.SHA256 {
				entry.reason = "pinned"
				matched[pin] = true
			}
		}
		if entry.reason == "" && latest[s.Provider] == entry {
			entry.reason = "latest accepted snapshot"
		}
		if entry.reason == "" && validators[s.Provider][s.SHA256] {
			entry.reason = "conditional-pull baseline"
		}
		if s.Validation == "pending" {
			if entry.reason == "" {
				entry.reason = "pending validation"
			}
			if now.Sub(s.ArchivedAt) > time.Duration(c.PendingWarningHours)*time.Hour {
				p.report.Warnings = append(p.report.Warnings, "pending capture needs investigation: "+relative)
			}
		}
		if entry.reason == "" {
			window := c.RetentionWindow
			if override, ok := c.Providers[s.Provider]; ok {
				window = override
			}
			days := window.AcceptedDays
			if s.Validation == "rejected" {
				days = window.RejectedDays
			}
			if s.ArchivedAt.Before(now.Add(-time.Duration(days) * 24 * time.Hour)) {
				entry.expire = true
				entry.reason = "retention period elapsed"
			} else {
				entry.reason = "within retention period"
			}
		}
		item := RetentionCapture{Manifest: relative, Provider: s.Provider, SHA256: s.SHA256, Bytes: s.Bytes, Validation: s.Validation, ArchivedAt: s.ArchivedAt, Reason: entry.reason}
		if entry.expire {
			p.report.Eligible = append(p.report.Eligible, item)
		} else {
			p.report.Protected = append(p.report.Protected, item)
			payload.retain = true
		}
	}
	// Misspelled or expired pins must fail closed rather than silently disappear.
	for _, pin := range c.Pins {
		if !matched[pin] {
			return p, fmt.Errorf("pin has no live capture: %s", pin)
		}
	}
	for _, payload := range p.payloads {
		if payload.retain {
			p.report.ProtectedPayloadBytes += payload.size
		} else {
			p.report.ReclaimableBytes += payload.size
		}
	}
	if c.WarnBytes > 0 && p.report.ArchiveBytes > c.WarnBytes {
		p.report.Warnings = append(p.report.Warnings, fmt.Sprintf("archive size %d exceeds warning threshold %d bytes; protected data will not be evicted", p.report.ArchiveBytes, c.WarnBytes))
	}
	return p, nil
}

func archiveShared(ctx context.Context, db *pgxpool.Pool) (pgx.Tx, error) {
	tx, err := db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock_shared($1,0)", archiveLock); err != nil {
		_ = tx.Rollback(context.Background())
		return nil, err
	}
	return tx, nil
}

// PruneSnapshots never fetches data, modifies imported rows, or changes polling
// floors. Expiration is committed to the manifest before removing shared bytes;
// a crash between these operations leaves a recoverable deletion for the next run.
func PruneSnapshots(ctx context.Context, db *pgxpool.Pool, root string, c RetentionConfig, apply bool, now time.Time) (RetentionReport, error) {
	if err := c.validate(); err != nil {
		return RetentionReport{}, err
	}
	root, err := archiveRoot(root)
	if err != nil {
		return RetentionReport{}, err
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return RetentionReport{}, err
	}
	defer tx.Rollback(context.Background())
	var acquired bool
	if err = tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock($1,0)", archiveLock).Scan(&acquired); err != nil {
		return RetentionReport{}, err
	}
	if !acquired {
		return RetentionReport{}, fmt.Errorf("snapshot archive is busy; retry after ingestion, seeding, revalidation or another cleanup finishes")
	}
	validators := map[string]map[string]bool{}
	rows, err := tx.Query(ctx, `SELECT DISTINCT ON(provider,source_url) provider,sha256 FROM pull_runs WHERE outcome IN ('imported','unchanged','revalidated') AND (import_id IS NOT NULL OR omm_import_id IS NOT NULL) ORDER BY provider,source_url,id DESC`)
	if err != nil {
		return RetentionReport{}, err
	}
	for rows.Next() {
		var provider, digest string
		if err = rows.Scan(&provider, &digest); err != nil {
			rows.Close()
			return RetentionReport{}, err
		}
		if validators[provider] == nil {
			validators[provider] = map[string]bool{}
		}
		validators[provider][digest] = true
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return RetentionReport{}, err
	}
	p, err := planRetention(root, c, now, validators)
	if err != nil {
		return p.report, err
	}
	p.report.Apply = apply
	if !apply {
		return p.report, nil
	}
	for _, entry := range p.entries {
		if err = ctx.Err(); err != nil {
			return p.report, err
		}
		if !entry.expire {
			continue
		}
		entry.s.ExpiredAt = &now
		if err = atomicJSON(entry.path, entry.s); err != nil {
			return p.report, err
		}
		p.report.ExpiredCaptures++
	}
	targets := []string{}
	for target, payload := range p.payloads {
		if !payload.retain {
			targets = append(targets, target)
		}
	}
	sort.Strings(targets)
	for _, target := range targets {
		if err = ctx.Err(); err != nil {
			return p.report, err
		}
		// Recheck file type immediately before unlinking, even under the archive lock.
		if _, err = regularFile(target); err != nil {
			return p.report, err
		}
		if err = os.Remove(target); err != nil {
			return p.report, err
		}
		p.report.RemovedPayloads++
		p.report.RemovedBytes += p.payloads[target].size
	}
	return p.report, nil
}

func ConfigureRetention(ctx context.Context, db *pgxpool.Pool, root string, c RetentionConfig, now time.Time) error {
	if !c.Enabled {
		return nil
	}
	if err := c.validate(); err != nil {
		return err
	}
	root, err := archiveRoot(root)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `INSERT INTO snapshot_retention_state(archive_root,interval_seconds,next_run) VALUES($1,$2,$3::timestamptz+$2::bigint*interval '1 second') ON CONFLICT(archive_root) DO UPDATE SET interval_seconds=$2,next_run=CASE WHEN snapshot_retention_state.interval_seconds<>$2 THEN greatest($3::timestamptz,coalesce(snapshot_retention_state.last_started,$3::timestamptz)+$2::bigint*interval '1 second') ELSE snapshot_retention_state.next_run END`, root, int64(c.Every.Seconds()), now)
	return err
}
func RunRetentionDue(ctx context.Context, db *pgxpool.Pool, root string, c RetentionConfig, now time.Time) error {
	if !c.Enabled {
		return nil
	}
	if err := c.validate(); err != nil {
		return err
	}
	root, err := archiveRoot(root)
	if err != nil {
		return err
	}
	// Claim before execution. A crash preserves next_run; restarts never catch up.
	var claimed string
	err = db.QueryRow(ctx, `UPDATE snapshot_retention_state SET next_run=$2,last_started=$3 WHERE archive_root=$1 AND next_run<=$3 RETURNING archive_root`, root, now.Add(c.Every), now).Scan(&claimed)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	report, pruneErr := PruneSnapshots(ctx, db, root, c, true, now)
	message := ""
	if pruneErr != nil {
		message = pruneErr.Error()
	}
	data, err := json.Marshal(report)
	if err != nil {
		return err
	}
	finish, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err = db.Exec(finish, "UPDATE snapshot_retention_state SET last_finished=now(),last_report=$2,last_error=$3 WHERE archive_root=$1", root, string(data), message)
	log.Printf("snapshot retention: expired=%d removed_bytes=%d warnings=%v error=%s", report.ExpiredCaptures, report.RemovedBytes, report.Warnings, message)
	return errors.Join(pruneErr, err)
}
func StartRetention(ctx context.Context, db *pgxpool.Pool, root string, c RetentionConfig) {
	if !c.Enabled {
		return
	}
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			if err := RunRetentionDue(ctx, db, root, c, time.Now().UTC()); err != nil && ctx.Err() == nil {
				log.Printf("snapshot retention: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}
func RetentionStatus(ctx context.Context, db *pgxpool.Pool) ([]map[string]any, error) {
	rows, err := db.Query(ctx, "SELECT archive_root,interval_seconds,next_run,last_started,last_finished,last_report,last_error FROM snapshot_retention_state ORDER BY archive_root")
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
