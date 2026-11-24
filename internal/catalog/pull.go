package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Provider struct{ Name, Kind, Source, URL string }

// Providers are invoked explicitly or by a deployment-configured scheduler.
func Providers() []Provider {
	return []Provider{
		{issOEMKind, issOEMKind, issOEMSource, issOEMURL},
		{spaceTrackTIPKind, spaceTrackTIPKind, spaceTrackTIPSource, spaceTrackTIPURL},
		{spaceTrackGP, "omm-json", spaceTrackGPSource, spaceTrackQuery + "gp/DECAY_DATE/null-val/EPOCH/%3Enow-10/format/json/emptyresult/show"},
		{spaceTrackSATCAT, "satcat", "usspacecom-space-track-satcat", spaceTrackQuery + "satcat/CURRENT/Y/NORAD_CAT_ID/%3E0/format/csv"},
		{"discos-objects", "discos", "esa-discos-objects-v2", discosURL},
		{"satnogs-satellites", "satnogs-satellites", "satnogs-db-satellites", satNOGSURL("satnogs-satellites")},
		{"satnogs-transmitters", "satnogs-transmitters", "satnogs-db-transmitters", satNOGSURL("satnogs-transmitters")},
		{"supgp-iss", "supgp", "celestrak-supgp-iss-e", "https://celestrak.org/NORAD/elements/supplemental/sup-gp.php?SOURCE=ISS-E&FORMAT=csv"},
		{"supgp-gps", "supgp", "celestrak-supgp-gps-a", "https://celestrak.org/NORAD/elements/supplemental/sup-gp.php?SOURCE=GPS-A&FORMAT=csv"},
		{"supgp-starlink", "supgp", "celestrak-supgp-spacex-e", "https://celestrak.org/NORAD/elements/supplemental/sup-gp.php?SOURCE=SpaceX-E&FORMAT=csv"},
		{"supgp-planet", "supgp", "celestrak-supgp-planet-e", "https://celestrak.org/NORAD/elements/supplemental/sup-gp.php?SOURCE=Planet-E&FORMAT=csv"},
		{"supgp-glonass", "supgp", "celestrak-supgp-glonass-re", "https://celestrak.org/NORAD/elements/supplemental/sup-gp.php?SOURCE=GLONASS-RE&FORMAT=csv"},
		{"supgp-css", "supgp", "celestrak-supgp-css-e", "https://celestrak.org/NORAD/elements/supplemental/sup-gp.php?SOURCE=CSS-E&FORMAT=csv"},
		{"supgp-intelsat", "supgp", "celestrak-supgp-intelsat-e", "https://celestrak.org/NORAD/elements/supplemental/sup-gp.php?SOURCE=Intelsat-E&FORMAT=csv"},
		{"supgp-telesat", "supgp", "celestrak-supgp-telesat-e", "https://celestrak.org/NORAD/elements/supplemental/sup-gp.php?SOURCE=Telesat-E&FORMAT=csv"},
		{"launches-upcoming", "ll2", "tsd-launches-upcoming", "https://ll.thespacedevs.com/2.3.0/launches/upcoming/?format=json&mode=normal&limit=100&ordering=net&include_suborbital=false&hide_recent_previous=true"},
		{"launches-recent", "ll2", "tsd-launches-recent", "https://ll.thespacedevs.com/2.3.0/launches/previous/?format=json&mode=normal&limit=100&ordering=-net&include_suborbital=false"},
		{"socrates", "socrates", "celestrak-socrates", "https://celestrak.org/SOCRATES/sort-minRange.csv"},
		{"gfz-kp", "gfz-kp", "gfz-kp", gfzHistoryURL(time.Now())},
		{"noaa-alerts", "noaa-alerts", "noaa-swpc-alerts", "https://services.swpc.noaa.gov/products/alerts.json"},
		{"noaa-kp", "noaa-kp", "noaa-swpc-kp", "https://services.swpc.noaa.gov/products/noaa-planetary-k-index.json"},
		{"noaa-f107", "noaa-f107", "noaa-swpc-f107", "https://services.swpc.noaa.gov/json/f107_cm_flux.json"},
		{"satcat", "satcat", "celestrak-satcat", "https://celestrak.org/pub/satcat.csv"},
		{"gcat", "gcat", "gcat-standard", "https://planet4589.org/space/gcat/tsv/cat/satcat.tsv"},
		{"gcat-extended", "gcat", "gcat-extended", "https://planet4589.org/space/gcat/tsv/cat/satcat100k.tsv"},
		{"omm-active", "omm-json", "celestrak-active", "https://celestrak.org/NORAD/elements/gp.php?GROUP=active&FORMAT=json"},
		{"omm-debris", "omm-json", "celestrak-debris", "https://celestrak.org/NORAD/elements/gp.php?NAME=DEB&FORMAT=json"},
		{"omm-rocket-bodies", "omm-json", "celestrak-rocket-bodies", "https://celestrak.org/NORAD/elements/gp.php?NAME=R%2FB&FORMAT=json"},
		{"omm-geo-zone", "omm-json", "celestrak-geo-zone", "https://celestrak.org/NORAD/elements/gp.php?SPECIAL=GPZ-PLUS&FORMAT=json"},
		{"omm-analyst", "omm-json", "celestrak-analyst", "https://celestrak.org/NORAD/elements/gp.php?GROUP=analyst&FORMAT=json"},
		{"satcat-owners", "satcat-owners", "celestrak-owners", "https://celestrak.org/satcat/sources.php"},
		{"satcat-sites", "satcat-sites", "celestrak-sites", "https://celestrak.org/satcat/launchsites.php"},
		{"gcat-orgs", "gcat-orgs", "gcat-organizations", "https://planet4589.org/space/gcat/tsv/tables/orgs.tsv"},
	}
}

func isGPProvider(name string) bool {
	for _, p := range Providers() {
		if p.Name == name && p.Kind == "supgp" {
			return true
		}
	}
	switch name {
	case "omm-active", "omm-debris", "omm-rocket-bodies", "omm-geo-zone", "omm-analyst":
		return true
	}
	return false
}

func isCelestrakProvider(name string) bool {
	return isGPProvider(name) || name == "satcat" || name == "satcat-owners" || name == "satcat-sites" || name == "socrates"
}

func celestrakProviderNames() []string {
	names := []string{}
	for _, p := range Providers() {
		if isCelestrakProvider(p.Name) {
			names = append(names, p.Name)
		}
	}
	return names
}

type PullResult struct {
	Reason             string     `json:"reason,omitempty"`
	BlockedBy          string     `json:"blocked_by,omitempty"`
	Family             string     `json:"family"`
	DurationMS         int64      `json:"duration_ms"`
	Halted             bool       `json:"halted"`
	DiagnosticCaptured bool       `json:"diagnostics_available"`
	Message            string     `json:"message,omitempty"`
	RunID              int64      `json:"run_id"`
	Provider           string     `json:"provider"`
	Outcome            string     `json:"outcome"`
	HTTPStatus         int        `json:"http_status"`
	ImportID           *int64     `json:"import_id"`
	Records            int        `json:"records"`
	SnapshotManifest   string     `json:"snapshot_manifest,omitempty"`
	ImportKind         string     `json:"import_kind"`
	NextEligible       *time.Time `json:"next_eligible,omitempty"`
	RetryAfter         *time.Time `json:"retry_after,omitempty"`
}

const maxSnapshotBytes = 128 << 20

func Pull(ctx context.Context, db *pgxpool.Pool, provider Provider, client *http.Client) (result PullResult, err error) {
	return pullWithSnapshots(ctx, db, provider, client, os.Getenv("APSIS_SNAPSHOT_DIR"), false)
}

// Backfill is an explicit one-time recovery for missing raw responses. It never
// re-downloads a provider with an existing verified archive. Ordinary pulls and
// all scheduler calls still enforce the normal provider request floors.
func PullWithSnapshots(ctx context.Context, db *pgxpool.Pool, provider Provider, client *http.Client, root string, backfill bool) (PullResult, error) {
	if backfill && root == "" {
		return PullResult{}, fmt.Errorf("snapshot backfill requires --snapshot-dir or APSIS_SNAPSHOT_DIR")
	}
	return pullWithSnapshots(ctx, db, provider, client, root, backfill)
}
func pullWithSnapshots(ctx context.Context, db *pgxpool.Pool, provider Provider, client *http.Client, root string, backfill bool) (result PullResult, err error) {
	started := time.Now()
	result.Family = providerFamily(provider)
	defer func() {
		err = safeIngestionError(err)
		result.DurationMS = time.Since(started).Milliseconds()
		result.Reason = inferPullReason(result, err)
		if err != nil && result.Outcome == "" {
			result.Outcome = "failed"
		}
		logPullResult(ctx, provider, result, err)
	}()
	result.Provider = provider.Name
	result.ImportKind = provider.Kind
	var spaceTrackUsername, spaceTrackPassword string
	spaceTrack := isSpaceTrackProvider(provider.Name)
	if spaceTrack {
		spaceTrackUsername = strings.TrimSpace(os.Getenv("SPACE_TRACK_USERNAME"))
		spaceTrackPassword = os.Getenv("SPACE_TRACK_PASSWORD")
		if spaceTrackUsername == "" || spaceTrackPassword == "" {
			result.Outcome, result.Reason, result.Message = "deferred", "not_configured", "Space-Track login is not configured; no request attempted"
			return result, nil
		}
	}
	var discos discosConfig
	if provider.Kind == "discos" {
		if strings.TrimSpace(os.Getenv("ESA_DISCOS_TOKEN")) == "" {
			result.Outcome, result.Reason, result.Message = "deferred", "not_configured", "DISCOS token is not configured; no request attempted"
			return result, nil
		}
		discos, err = loadDiscosConfig()
		if err != nil {
			return result, err
		}
	}
	// Keep a transaction-level provider lock across download/import, without
	// holding the import transaction open over the network. Run records persist
	// independently, including failed attempts.
	lock, e := db.Begin(ctx)
	if e != nil {
		return result, e
	}
	defer lock.Rollback(context.Background())
	if _, e = lock.Exec(ctx, "SELECT pg_advisory_xact_lock_shared($1,0)", archiveLock); e != nil {
		return result, e
	}
	var acquired bool
	if isCelestrakProvider(provider.Name) {
		if e = lock.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(72819304,0)").Scan(&acquired); e != nil {
			return result, e
		}
		if !acquired {
			next := time.Now().Add(time.Minute)
			result.Reason = "family_busy"
			result.Outcome, result.Message, result.NextEligible = "deferred", "Another CelesTrak pull is running", &next
			return result, nil
		}
		var paused string
		e = db.QueryRow(ctx, "SELECT provider FROM schedule_state WHERE halted AND provider = ANY($1) ORDER BY provider LIMIT 1", celestrakProviderNames()).Scan(&paused)
		if e != nil && e != pgx.ErrNoRows {
			return result, e
		}
		if e == nil {
			result.Reason, result.BlockedBy, result.Halted = "family_paused", paused, true
			result.Outcome, result.Message = "deferred", "Orbital pulls paused; investigate and resume "+paused
			return result, nil
		}
	}
	if satNOGSProvider(provider.Name) {
		if e = lock.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(72819307,0)").Scan(&acquired); e != nil {
			return result, e
		}
		if !acquired {
			next := time.Now().Add(time.Minute)
			result.Reason = "family_busy"
			result.Outcome, result.Message, result.NextEligible = "deferred", "Another SatNOGS pull is running", &next
			return result, nil
		}
		var paused string
		e = db.QueryRow(ctx, "SELECT provider FROM schedule_state WHERE halted AND provider IN ('satnogs-satellites','satnogs-transmitters') ORDER BY provider LIMIT 1").Scan(&paused)
		if e != nil && e != pgx.ErrNoRows {
			return result, e
		}
		if e == nil {
			result.Reason, result.BlockedBy, result.Halted = "family_paused", paused, true
			result.Outcome, result.Message = "deferred", "SatNOGS pulls paused; investigate and resume "+paused
			return result, nil
		}
	}
	if provider.Kind == "ll2" {
		if e = lock.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(72819305,0)").Scan(&acquired); e != nil {
			return result, e
		}
		if !acquired {
			next := time.Now().Add(time.Minute)
			result.Reason = "family_busy"
			result.Outcome, result.Message, result.NextEligible = "deferred", "Another launch pull is running", &next
			return result, nil
		}
		var paused string
		e = db.QueryRow(ctx, "SELECT provider FROM schedule_state WHERE halted AND provider IN ('launches-upcoming','launches-recent') ORDER BY provider LIMIT 1").Scan(&paused)
		if e != nil && e != pgx.ErrNoRows {
			return result, e
		}
		if e == nil {
			result.Reason, result.BlockedBy, result.Halted = "family_paused", paused, true
			result.Outcome, result.Message = "deferred", "Launch pulls paused; investigate and resume "+paused
			return result, nil
		}
	}
	if e = lock.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(72819303,hashtext($1))", provider.Name).Scan(&acquired); e != nil {
		return result, e
	}
	if !acquired {
		result.Reason = "provider_busy"
		return result, fmt.Errorf("a %s pull is already running", provider.Name)
	}
	existing, e := findSnapshot(root, provider.Name, "")
	if e != nil {
		return result, e
	}
	if backfill && existing != "" {
		result.Reason = "snapshot_available"
		result.Outcome = "available"
		result.SnapshotManifest = existing
		return result, nil
	}
	if provider.Name == spaceTrackGPHistory {
		importedID, recordCount, err := retainedSpaceTrackHistory(ctx, db, diagnosticURL(provider.URL))
		if err != nil {
			return result, err
		}
		if importedID != 0 {
			result.Reason, result.Outcome, result.ImportID, result.Records = "history_already_retained", "available", &importedID, recordCount
			return result, nil
		}
	}
	if now := time.Now(); spaceTrack {
		if next := spaceTrackWindow(provider.Name, now); next.After(now) {
			result.Outcome, result.Reason, result.NextEligible = "deferred", "provider_window", &next
			return result, nil
		}
	}
	if floor := PolicyMinimum(provider.Name); floor > 0 {
		var halted bool
		_ = db.QueryRow(ctx, "SELECT halted FROM schedule_state WHERE provider=$1", provider.Name).Scan(&halted)
		if halted {
			result.Reason, result.BlockedBy, result.Halted = "provider_paused", provider.Name, true
			result.Outcome = "blocked"
			return result, fmt.Errorf("provider paused after a failure; inspect pull-status and use schedule-resume")
		}
		var previous time.Time
		var retry *time.Time
		e = db.QueryRow(ctx, "SELECT started_at,retry_after FROM pull_runs WHERE provider=$1 ORDER BY id DESC LIMIT 1", provider.Name).Scan(&previous, &retry)
		if e != nil && e != pgx.ErrNoRows {
			return result, e
		}
		if e == nil {
			next := previous.Add(floor)
			if retry != nil && retry.After(next) {
				next = *retry
			}
			if (!backfill || isCelestrakProvider(provider.Name) || satNOGSProvider(provider.Name) || provider.Kind == "ll2" || provider.Kind == "discos" || spaceTrack || provider.Kind == issOEMKind) && time.Now().Before(next) {
				result.Reason = "request_floor"
				if retry != nil && retry.After(previous.Add(floor)) {
					result.Reason = "retry_after"
				}
				result.Message = "Provider request is not eligible before " + next.UTC().Format(time.RFC3339)
				result.Outcome = "deferred"
				result.NextEligible = &next
				return result, nil
			}
		}
	}
	if provider.Kind == "discos" {
		next, budgetErr := discosNext(ctx, db)
		if budgetErr != nil {
			return result, budgetErr
		}
		if time.Until(next) > discos.Wait {
			result.Outcome, result.Reason, result.NextEligible = "deferred", "rate_limit", &next
			return result, nil
		}
	}
	if e = db.QueryRow(ctx, "INSERT INTO pull_runs(provider,source_url,family) VALUES($1,$2,$3) RETURNING id", provider.Name, diagnosticURL(provider.URL), result.Family).Scan(&result.RunID); e != nil {
		return result, e
	}
	var etag, lastModified, digest string
	var diagnostics *HTTPDiagnostics
	defer func() {
		err = safeIngestionError(err)
		result.DurationMS = time.Since(started).Milliseconds()
		result.Reason = inferPullReason(result, err)
		message := ""
		if err != nil {
			if PolicyMinimum(provider.Name) > 0 && result.HTTPStatus != 0 {
				next := time.Now().Add(PolicyMinimum(provider.Name))
				if result.RetryAfter != nil && result.RetryAfter.After(next) {
					next = *result.RetryAfter
				}
				halt, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				_, pauseErr := db.Exec(halt, `INSERT INTO schedule_state(provider,interval_seconds,next_run,halted,last_error,last_outcome,last_reason,blocked_by) VALUES($1,$2,$3,true,$4,'failed',$5,$1) ON CONFLICT(provider) DO UPDATE SET halted=true,last_error=$4,next_run=greatest(schedule_state.next_run,$3),last_outcome='failed',last_reason=$5,blocked_by=$1`, provider.Name, int64(PolicyMinimum(provider.Name).Seconds()), next, err.Error(), result.Reason)
				if pauseErr == nil {
					result.Halted = true
					result.BlockedBy = provider.Name
				} else {
					ingestionLogger(ctx).ErrorContext(ctx, "Could not persist provider pause", "event", "ingestion.pause_record_failed", "provider", provider.Name, "run_id", result.RunID, "error", diagnosticText(pauseErr.Error(), 2048))
				}
				cancel()
			}
			result.Outcome = "failed"
			message = err.Error()
		}
		finish, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var enrichmentID, ommID *int64
		if provider.Kind == "omm-json" {
			ommID = result.ImportID
		} else {
			enrichmentID = result.ImportID
		}
		diagnosticData := []byte("{}")
		if err != nil && diagnostics != nil {
			diagnosticData, _ = json.Marshal(diagnostics)
			result.DiagnosticCaptured = true
		}
		_, e := db.Exec(finish, `UPDATE pull_runs SET finished_at=now(),http_status=$2,etag=$3,last_modified=$4,sha256=$5,import_id=$6,outcome=$7,error=$8,omm_import_id=$9,retry_after=$10,snapshot_manifest=$11,reason=$12,blocked_by=$13,duration_ms=$14,halted=$15,diagnostics=$16 WHERE id=$1`, result.RunID, result.HTTPStatus, etag, lastModified, digest, enrichmentID, result.Outcome, message, ommID, result.RetryAfter, result.SnapshotManifest, result.Reason, result.BlockedBy, result.DurationMS, result.Halted, diagnosticData)
		if e != nil {
			result.DiagnosticCaptured = false
			ingestionLogger(ctx).ErrorContext(ctx, "Could not persist pull outcome", "event", "ingestion.pull_record_failed", "provider", provider.Name, "run_id", result.RunID, "error", diagnosticText(e.Error(), 2048))
			if err == nil {
				result.Reason, result.Outcome = "persistence_error", "failed"
				err = fmt.Errorf("record pull outcome: %w", e)
			}
		}
	}()
	var previousID int64
	e = db.QueryRow(ctx, `SELECT etag,last_modified,coalesce(import_id,omm_import_id),sha256 FROM pull_runs WHERE provider=$1 AND source_url=$2 AND outcome IN ('imported','unchanged','revalidated') AND (import_id IS NOT NULL OR omm_import_id IS NOT NULL) ORDER BY id DESC LIMIT 1`, provider.Name, diagnosticURL(provider.URL)).Scan(&etag, &lastModified, &previousID, &digest)
	if e != nil && e != pgx.ErrNoRows {
		return result, e
	}
	result.Reason = "request_error"
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, provider.URL, nil)
	if e != nil {
		return result, e
	}
	req.Header.Set("User-Agent", "Apsis/0.1 (explicit catalog pull)")
	needRaw := root != "" && existing == ""
	if etag != "" && !needRaw && provider.Kind != "discos" {
		req.Header.Set("If-None-Match", etag)
	}
	if lastModified != "" && !needRaw && provider.Kind != "discos" {
		req.Header.Set("If-Modified-Since", lastModified)
	}
	if client == nil {
		client = &http.Client{Timeout: 3 * time.Minute, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	}
	result.Reason = "transport_error"
	var response *http.Response
	if provider.Kind == "discos" {
		response, e = doDiscosRequest(ctx, db, client, req, discos)
	} else if spaceTrack {
		response, e = doSpaceTrackRequest(client, req, spaceTrackUsername, spaceTrackPassword)
	} else {
		response, e = client.Do(req)
	}
	if e != nil {
		return result, fmt.Errorf("download %s: %w", provider.Name, e)
	}
	defer response.Body.Close()
	headerDiagnostics := responseDiagnostics(response, provider.URL, client, false)
	diagnostics = &headerDiagnostics
	result.Reason = "response_error"
	result.HTTPStatus = response.StatusCode
	result.RetryAfter = parseRetryAfter(response.Header.Get("Retry-After"), time.Now())
	if response.StatusCode == http.StatusNotModified {
		if provider.Kind == "discos" {
			return result, fmt.Errorf("DISCOS returned 304 for an unconditional collection request")
		}
		if previousID == 0 || needRaw {
			return result, fmt.Errorf("provider returned 304 without a previous successful import")
		}
		if root != "" {
			result.SnapshotManifest, e = findSnapshot(root, provider.Name, digest)
			if e != nil {
				return result, e
			}
			if result.SnapshotManifest == "" {
				return result, fmt.Errorf("304 response has no matching archived payload")
			}
		}
		result.ImportID = &previousID
		result.Reason = "not_modified"
		result.Outcome = "unchanged"
		return result, nil
	}
	etag = response.Header.Get("ETag")
	lastModified = response.Header.Get("Last-Modified")
	digest = ""
	if response.StatusCode != http.StatusOK {
		result.Reason = "http_error"
		captured := responseDiagnostics(response, provider.URL, client, true)
		diagnostics = &captured
		return result, fmt.Errorf("provider returned HTTP %d; catalog unchanged", response.StatusCode)
	}
	if provider.Kind == "discos" {
		result.Reason = "validation_error"
		raw, failedDiagnostics, collectionErr := collectDiscos(ctx, db, client, response, provider.URL, discos, &result)
		if failedDiagnostics != nil {
			diagnostics = failedDiagnostics
		}
		if collectionErr != nil {
			return result, collectionErr
		}
		response.Body = discosArchiveBody(raw)
		defer response.Body.Close()
		response.ContentLength = int64(len(raw))
		// A validator for page one cannot validate a collection of pages.
		etag, lastModified = "", ""
	}
	if response.ContentLength > maxSnapshotBytes {
		result.Reason = "response_too_large"
		return result, fmt.Errorf("snapshot exceeds 128 MiB limit")
	}
	dir, e := os.MkdirTemp("", "apsis-pull-")
	if e != nil {
		return result, e
	}
	keepSnapshot := false
	defer func() {
		if !keepSnapshot {
			_ = os.RemoveAll(dir)
		}
	}()
	path := filepath.Join(dir, filepath.Base(req.URL.Path))
	f, e := os.Create(path)
	if e != nil {
		return result, e
	}
	hash := sha256.New()
	size, copyErr := io.Copy(io.MultiWriter(f, hash), io.LimitReader(response.Body, maxSnapshotBytes+1))
	closeErr := f.Close()
	if copyErr != nil {
		return result, copyErr
	}
	if closeErr != nil {
		return result, closeErr
	}
	if size > maxSnapshotBytes {
		result.Reason = "response_too_large"
		return result, fmt.Errorf("snapshot exceeds 128 MiB limit")
	}
	// Validate authenticated responses before retaining them. A login or error
	// page can arrive with HTTP 200 and must not become a source snapshot.
	if spaceTrack {
		result.Reason = "validation_error"
		if err := validateSpaceTrackPayload(path, provider); err != nil {
			return result, err
		}
	}
	digest = hex.EncodeToString(hash.Sum(nil))
	observedAt := time.Now().UTC()
	if modified, e := http.ParseTime(lastModified); e == nil {
		observedAt = modified
	}
	if root != "" {
		captured := time.Now().UTC()
		result.Reason = "archive_error"
		result.SnapshotManifest, e = SaveSnapshot(root, path, Snapshot{Provider: provider.Name, Kind: provider.Kind, Source: provider.Source, SourceURL: diagnosticURL(provider.URL), Origin: "http", SHA256: digest, FetchedAt: &captured, ObservedAt: &observedAt, HTTPStatus: response.StatusCode, ContentType: response.Header.Get("Content-Type"), ETag: etag, LastModified: lastModified, RunID: result.RunID})
		if e != nil {
			keepSnapshot = true
			return result, fmt.Errorf("archive raw response: %w (download retained at %s)", e, path)
		}
	}
	result.Reason = "validation_error"
	imported, e := ImportSnapshot(ctx, db, path, provider.Kind, provider.Source, observedAt)
	if e != nil {
		if result.SnapshotManifest != "" {
			if archiveErr := finishSnapshot(result.SnapshotManifest, "rejected", e); archiveErr != nil {
				return result, fmt.Errorf("validation failed: %v; recording rejection: %w", e, archiveErr)
			}
		}
		keepSnapshot = true
		return result, fmt.Errorf("validate/import %s: %w (snapshot retained at %s)", provider.Name, e, path)
	}
	if result.SnapshotManifest != "" {
		if e = finishSnapshot(result.SnapshotManifest, "accepted", nil); e != nil {
			return result, fmt.Errorf("record snapshot validation: %w", e)
		}
	}
	result.ImportID = &imported.ID
	result.Records = imported.Records
	result.Reason = "imported"
	result.Outcome = "imported"
	if imported.Duplicate {
		result.Reason = "identical_snapshot"
		result.Outcome = "unchanged"
	}
	return result, nil
}

func PullHistory(ctx context.Context, db *pgxpool.Pool) ([]map[string]any, error) {
	return PullHistoryForProvider(ctx, db, "")
}

func PullHistoryForProvider(ctx context.Context, db *pgxpool.Pool, provider string) ([]map[string]any, error) {
	rows, err := db.Query(ctx, "SELECT id,provider,source_url,started_at,finished_at,http_status,etag,last_modified,sha256,import_id,omm_import_id,retry_after,snapshot_manifest,outcome,error,family,reason,blocked_by,duration_ms,halted,diagnostics FROM pull_runs WHERE ($1='' OR provider=$1) ORDER BY id DESC LIMIT 30", provider)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]map[string]any, 0)
	for rows.Next() {
		values, err := rows.Values()
		if err != nil {
			return nil, err
		}
		entry := map[string]any{}
		for i, field := range rows.FieldDescriptions() {
			if field.Name == "source_url" {
				values[i] = diagnosticURL(fmt.Sprint(values[i]))
			}
			if field.Name == "error" {
				values[i] = diagnosticText(fmt.Sprint(values[i]), 2048)
			}
			entry[field.Name] = values[i]
		}
		result = append(result, entry)
	}
	return result, rows.Err()
}

func convertOMMArray(source, dest, sourceLabel string) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer out.Close()
	decoder := json.NewDecoder(input)
	token, err := decoder.Token()
	if err != nil || token != json.Delim('[') {
		return fmt.Errorf("upstream OMM must be a JSON array")
	}
	encoder := json.NewEncoder(out)
	count := 0
	for decoder.More() {
		var raw json.RawMessage
		if err = decoder.Decode(&raw); err != nil {
			return err
		}
		normalized, _, _, err := Normalize(raw)
		if err != nil {
			return err
		}
		var row any = raw
		if sourceLabel == spaceTrackGPSource || sourceLabel == spaceTrackHistorySource {
			row = spaceTrackOMM(normalized)
		}
		if err = encoder.Encode(row); err != nil {
			return err
		}
		count++
	}
	if _, err = decoder.Token(); err != nil {
		return err
	}
	if err = decoder.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("unexpected data after OMM array")
	}
	if count == 0 && sourceLabel != spaceTrackHistorySource {
		return fmt.Errorf("empty OMM array")
	}
	return out.Close()
}
