package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// A manifest describes exact response bytes, not a reconstruction from database
// rows. Each capture has a sidecar; identical payloads share a content-addressed file.
// DISCOS explicitly wraps exact page bytes in a private multi-response archive.
type Snapshot struct {
	Distribution string           `json:"distribution,omitempty"`
	Attribution  *DataAttribution `json:"attribution,omitempty"`
	Version      int              `json:"version"`
	ExpiredAt    *time.Time       `json:"expired_at,omitempty"`
	Provider     string           `json:"provider"`
	Kind         string           `json:"kind"`
	Source       string           `json:"source"`
	SourceURL    string           `json:"source_url,omitempty"`
	Origin       string           `json:"origin"`
	Payload      string           `json:"payload"`
	SHA256       string           `json:"sha256"`
	Bytes        int64            `json:"bytes"`
	ArchivedAt   time.Time        `json:"archived_at"`
	FetchedAt    *time.Time       `json:"fetched_at,omitempty"`
	ObservedAt   *time.Time       `json:"observed_at,omitempty"`
	HTTPStatus   int              `json:"http_status,omitempty"`
	ContentType  string           `json:"content_type,omitempty"`
	ETag         string           `json:"etag,omitempty"`
	LastModified string           `json:"last_modified,omitempty"`
	RunID        int64            `json:"run_id,omitempty"`
	Validation   string           `json:"validation"`
	Error        string           `json:"error,omitempty"`
}

var snapshotProvider = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
var snapshotDigest = regexp.MustCompile(`^[a-f0-9]{64}$`)

func snapshotExtension(kind string) string {
	switch kind {
	case issOEMKind:
		return ".xml"
	case "discos", spaceTrackTIPKind:
		return ".json"
	case "omm-json":
		return ".json"
	case "omm":
		return ".ndjson"
	case "socrates":
		return ".csv"
	case "satnogs-satellites", "satnogs-transmitters", "gfz-kp", "noaa-alerts", "noaa-kp", "noaa-f107", "cdm", "ll2", "supgp":
		return ".json"
	case "satcat":
		return ".csv"
	case "gcat", "gcat-orgs":
		return ".tsv"
	case "satcat-owners", "satcat-sites":
		return ".html"
	}
	return ""
}
func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, maxSnapshotBytes+1))
	if err != nil {
		return "", n, err
	}
	if n > maxSnapshotBytes {
		return "", n, fmt.Errorf("snapshot exceeds 128 MiB")
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}
func atomicJSON(path string, value any) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".manifest-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	encoder := json.NewEncoder(f)
	encoder.SetIndent("", "  ")
	if err = encoder.Encode(value); err != nil {
		f.Close()
		return err
	}
	if err = f.Chmod(0644); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
func SaveSnapshot(root, rawPath string, metadata Snapshot) (string, error) {
	if root == "" || !snapshotProvider.MatchString(metadata.Provider) || snapshotExtension(metadata.Kind) == "" || strings.TrimSpace(metadata.Source) == "" {
		return "", fmt.Errorf("snapshot directory, valid provider, kind, and source are required")
	}
	digest, size, err := hashFile(rawPath)
	if err != nil {
		return "", err
	}
	if metadata.SHA256 != "" && metadata.SHA256 != digest {
		return "", fmt.Errorf("raw snapshot checksum differs from capture metadata")
	}
	dir := filepath.Join(root, metadata.Provider)
	if err = os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	if metadata.Kind == "discos" {
		if err = os.Chmod(dir, 0700); err != nil {
			return "", err
		}
		metadata.Distribution = "private-source-material-no-redistribution"
		a := DISCOSAttribution()
		a.Changes = "Private archive wrapper preserves each paginated HTTP response as base64-encoded exact bytes. Not for redistribution."
		metadata.Attribution = &a
	}
	if metadata.Kind == issOEMKind {
		metadata.Attribution = &DataAttribution{
			Title:     "International Space Station Trajectory Data",
			Creator:   "NASA Johnson Space Center",
			SourceURL: issOEMPage,
			Changes:   "Source XML archived unchanged.",
			Notice:    "NASA makes the ISS trajectory available for public use.",
		}
	}
	if isSpaceTrackProvider(metadata.Provider) {
		metadata.Attribution = &DataAttribution{
			Title: "Space-Track.org basic SSA data", Creator: spaceTrackAttribution,
			SourceURL: spaceTrackOrigin, LicenseURL: spaceTrackOrigin + "/documentation#odr",
			Notice:  "USSPACECOM permits redistribution of basic SSA data with appropriate citation.",
			Changes: "Source response archived unchanged.",
		}
	}
	if isSatNOGS(metadata.Kind) {
		a := SatNOGSAttribution()
		metadata.Attribution = &a
		metadata.Attribution.Changes = "Source bytes archived unchanged; see the source license and original record citations."
	}
	metadata.Version = 1
	metadata.SHA256 = digest
	metadata.Bytes = size
	metadata.Payload = digest + snapshotExtension(metadata.Kind)
	if metadata.ArchivedAt.IsZero() {
		metadata.ArchivedAt = time.Now().UTC()
	}
	if metadata.Validation == "" {
		metadata.Validation = "pending"
	}
	target := filepath.Join(dir, metadata.Payload)
	if existing, _, e := hashFile(target); e == nil {
		if existing != digest {
			return "", fmt.Errorf("existing snapshot payload has been modified: %s", target)
		}
	} else if !os.IsNotExist(e) {
		return "", e
	} else {
		in, e := os.Open(rawPath)
		if e != nil {
			return "", e
		}
		defer in.Close()
		out, e := os.CreateTemp(dir, ".payload-*")
		if e != nil {
			return "", e
		}
		defer os.Remove(out.Name())
		_, e = io.Copy(out, in)
		if e != nil {
			out.Close()
			return "", e
		}
		mode := os.FileMode(0644)
		if metadata.Kind == "discos" {
			mode = 0600
		}
		if e = out.Chmod(mode); e != nil {
			out.Close()
			return "", e
		}
		if e = out.Sync(); e != nil {
			out.Close()
			return "", e
		}
		if e = out.Close(); e != nil {
			return "", e
		}
		copied, _, e := hashFile(out.Name())
		if e != nil || copied != digest {
			return "", fmt.Errorf("payload changed while archiving")
		}
		if e = os.Rename(out.Name(), target); e != nil {
			return "", e
		}
	}
	path := filepath.Join(dir, metadata.ArchivedAt.UTC().Format("20060102T150405.000000000Z")+"-"+digest+".manifest.json")
	if err = atomicJSON(path, metadata); err != nil {
		return "", err
	}
	return path, nil
}
func readSnapshot(path string) (Snapshot, error) {
	var s Snapshot
	f, err := os.Open(path)
	if err != nil {
		return s, err
	}
	defer f.Close()
	d := json.NewDecoder(io.LimitReader(f, 64<<10))
	d.DisallowUnknownFields()
	if err = d.Decode(&s); err != nil {
		return s, err
	}
	if err = d.Decode(new(any)); err != io.EOF {
		return s, fmt.Errorf("unexpected manifest data")
	}
	if s.Version != 1 || !snapshotProvider.MatchString(s.Provider) || snapshotExtension(s.Kind) == "" || !snapshotDigest.MatchString(s.SHA256) || s.Payload != s.SHA256+snapshotExtension(s.Kind) || s.Source == "" || s.ArchivedAt.IsZero() || s.Bytes < 0 || s.Bytes > maxSnapshotBytes {
		return s, fmt.Errorf("invalid snapshot manifest %s", path)
	}
	if s.Validation != "accepted" && s.Validation != "rejected" && s.Validation != "pending" {
		return s, fmt.Errorf("invalid validation state")
	}
	if filepath.Base(filepath.Dir(path)) != s.Provider {
		return s, fmt.Errorf("provider directory does not match manifest")
	}
	return s, nil
}
func validatePayload(path string, s Snapshot) error {
	if s.ExpiredAt != nil {
		return fmt.Errorf("raw snapshot intentionally expired at %s; original hash %s is retained in the manifest", s.ExpiredAt.UTC().Format(time.RFC3339), s.SHA256)
	}
	target := filepath.Join(filepath.Dir(path), s.Payload)
	info, err := os.Lstat(target)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("snapshot payload must be a regular file")
	}
	digest, size, err := hashFile(target)
	if err != nil {
		return err
	}
	if digest != s.SHA256 || size != s.Bytes {
		return fmt.Errorf("snapshot checksum or size mismatch: %s", target)
	}
	return nil
}
func finishSnapshot(path, state string, validationErr error) error {
	s, err := readSnapshot(path)
	if err != nil {
		return err
	}
	s.Validation = state
	if validationErr != nil {
		s.Error = validationErr.Error()
	}
	return atomicJSON(path, s)
}
func findSnapshot(root, provider, digest string) (string, error) {
	if root == "" {
		return "", nil
	}
	if !snapshotProvider.MatchString(provider) {
		return "", fmt.Errorf("invalid snapshot provider")
	}
	paths, err := filepath.Glob(filepath.Join(root, provider, "*.manifest.json"))
	if err != nil {
		return "", err
	}
	sort.Sort(sort.Reverse(sort.StringSlice(paths)))
	for _, path := range paths {
		s, e := readSnapshot(path)
		if e != nil {
			return "", e
		}
		if s.ExpiredAt != nil {
			continue
		}
		if digest != "" && s.SHA256 != digest {
			continue
		}
		if e = validatePayload(path, s); e != nil {
			return "", e
		}
		return path, nil
	}
	return "", nil
}

// ImportSnapshot never contacts a provider. JSON arrays are converted in a
// temporary directory; the archived bytes and their network hash stay unchanged.
func ImportSnapshot(ctx context.Context, db *pgxpool.Pool, path, kind, source string, observed time.Time) (ImportResult, error) {
	if kind == "discos" {
		return ImportDISCOS(ctx, db, path, source, observed)
	}
	if analysisKind(kind) {
		return ImportAnalysis(ctx, db, path, kind, source, observed)
	}
	if kind == "omm-json" {
		dir, err := os.MkdirTemp("", "apsis-seed-")
		if err != nil {
			return ImportResult{}, err
		}
		defer os.RemoveAll(dir)
		converted := filepath.Join(dir, "omm.ndjson")
		if err = convertOMMArray(path, converted, source); err != nil {
			return ImportResult{}, err
		}
		return Import(ctx, db, converted, source)
	}
	if kind == "omm" {
		return Import(ctx, db, path, source)
	}
	if dictionaryNamespace(kind) != "" {
		return ImportDictionary(ctx, db, path, kind, source, observed)
	}
	return ImportEnrichment(ctx, db, path, kind, source, observed)
}

type SeedResult struct {
	Provider   string        `json:"provider"`
	Manifest   string        `json:"manifest"`
	Validation string        `json:"validation"`
	Import     *ImportResult `json:"import,omitempty"`
}

func SeedSnapshots(ctx context.Context, db *pgxpool.Pool, root, provider string) ([]SeedResult, error) {
	lock, err := archiveShared(ctx, db)
	if err != nil {
		return nil, err
	}
	defer lock.Rollback(context.Background())
	if root == "" {
		return nil, fmt.Errorf("snapshot directory required")
	}
	if provider != "" && provider != "all" && !snapshotProvider.MatchString(provider) {
		return nil, fmt.Errorf("invalid provider")
	}
	paths, err := filepath.Glob(filepath.Join(root, "*", "*.manifest.json"))
	if err != nil {
		return nil, err
	}
	type entry struct {
		path string
		s    Snapshot
	}
	entries := []entry{}
	for _, path := range paths {
		s, e := readSnapshot(path)
		if e != nil {
			return nil, e
		}
		if s.ExpiredAt != nil {
			continue
		}
		if provider != "" && provider != "all" && s.Provider != provider {
			continue
		}
		if e = validatePayload(path, s); e != nil {
			return nil, e
		}
		entries = append(entries, entry{path, s})
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("no retained snapshot manifests found for %q in %s (expired captures cannot be seeded)", provider, root)
	}
	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i].s.ArchivedAt, entries[j].s.ArchivedAt
		if entries[i].s.ObservedAt != nil {
			a = *entries[i].s.ObservedAt
		}
		if entries[j].s.ObservedAt != nil {
			b = *entries[j].s.ObservedAt
		}
		if a.Equal(b) {
			return entries[i].path < entries[j].path
		}
		return a.Before(b)
	})
	result := []SeedResult{}
	accepted := 0
	for _, entry := range entries {
		item := SeedResult{Provider: entry.s.Provider, Manifest: entry.path, Validation: entry.s.Validation}
		if entry.s.Validation == "accepted" {
			var observed time.Time
			if entry.s.ObservedAt != nil {
				observed = *entry.s.ObservedAt
			}
			r, e := ImportSnapshot(ctx, db, filepath.Join(filepath.Dir(entry.path), entry.s.Payload), entry.s.Kind, entry.s.Source, observed)
			if e != nil {
				return result, fmt.Errorf("seed %s: %w", entry.path, e)
			}
			item.Import = &r
			accepted++
		}
		result = append(result, item)
	}
	if accepted == 0 {
		return result, fmt.Errorf("no accepted snapshots to seed")
	}
	return result, nil
}

// RevalidateSnapshot recovers an already archived response after a validator
// change. It verifies exact bytes first and never contacts a provider. The
// original pull error remains in pull_runs for audit.
func RevalidateSnapshot(ctx context.Context, db *pgxpool.Pool, path string) (ImportResult, error) {
	lock, err := archiveShared(ctx, db)
	if err != nil {
		return ImportResult{}, err
	}
	defer lock.Rollback(context.Background())
	s, err := readSnapshot(path)
	if err != nil {
		return ImportResult{}, err
	}
	if err = validatePayload(path, s); err != nil {
		return ImportResult{}, err
	}
	var observed time.Time
	if s.ObservedAt != nil {
		observed = *s.ObservedAt
	}
	result, err := ImportSnapshot(ctx, db, filepath.Join(filepath.Dir(path), s.Payload), s.Kind, s.Source, observed)
	if err != nil {
		return result, err
	}
	if err = finishSnapshot(path, "accepted", nil); err != nil {
		return result, err
	}
	if s.RunID > 0 && s.Kind != "omm" && s.Kind != "omm-json" {
		_, err = db.Exec(ctx, "UPDATE pull_runs SET import_id=$2,outcome='revalidated' WHERE id=$1 AND sha256=$3 AND outcome='failed'", s.RunID, result.ID, s.SHA256)
	}
	return result, err
}
