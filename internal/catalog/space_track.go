package catalog

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const spaceTrackOrigin = "https://www.space-track.org"
const spaceTrackTIPKind = "space-track-tip"
const spaceTrackTIPURL = spaceTrackOrigin + "/basicspacedata/query/class/tip/INSERT_EPOCH/%3Enow-1/format/json/emptyresult/show"
const spaceTrackTIPSource = "usspacecom-space-track-tip"
const spaceTrackAttribution = "U.S. Space Command (USSPACECOM), via Space-Track.org"

const (
	spaceTrackGP            = "space-track-gp"
	spaceTrackSATCAT        = "space-track-satcat"
	spaceTrackGPHistory     = "space-track-gp-history"
	spaceTrackGPSource      = "usspacecom-space-track-gp"
	spaceTrackHistorySource = "usspacecom-space-track-gp-history"
	spaceTrackQuery         = spaceTrackOrigin + "/basicspacedata/query/class/"
)

func isSpaceTrackProvider(name string) bool {
	switch name {
	case spaceTrackTIPKind, spaceTrackGP, spaceTrackSATCAT, spaceTrackGPHistory:
		return true
	}
	return false
}

// SpaceTrackHistoryProvider builds a stable query so successful requests can be
// served from retained imports without contacting the provider a second time.
func SpaceTrackHistoryProvider(object int64, from, through string, now time.Time) (Provider, error) {
	start, startErr := time.Parse(time.DateOnly, from)
	end, endErr := time.Parse(time.DateOnly, through)
	if object < 1 || object > 999999999 || startErr != nil || endErr != nil ||
		start.Year() < 1957 || end.Before(start) || end.Sub(start) >= 31*24*time.Hour ||
		!end.Before(now.UTC().Truncate(24*time.Hour)) {
		return Provider{}, fmt.Errorf("Space-Track GP history requires one NORAD ID and up to 31 completed UTC days")
	}
	query := fmt.Sprintf("%sgp_history/NORAD_CAT_ID/%d/EPOCH/%sT00:00:00--%sT23:59:59.999999/orderby/EPOCH%%20asc/format/json/emptyresult/show",
		spaceTrackQuery, object, from, through)
	return Provider{spaceTrackGPHistory, "omm-json", spaceTrackHistorySource, query}, nil
}

var spaceTrackHistoryPath = regexp.MustCompile(`/gp_history/NORAD_CAT_ID/([0-9]+)/EPOCH/(\d{4}-\d{2}-\d{2})T00:00:00--(\d{4}-\d{2}-\d{2})T23:59:59\.999999/`)

func retainedSpaceTrackHistory(ctx context.Context, db *pgxpool.Pool, rawURL string) (int64, int, error) {
	requested := spaceTrackHistoryPath.FindStringSubmatch(rawURL)
	if requested == nil {
		return 0, 0, fmt.Errorf("invalid Space-Track GP history query")
	}
	var id int64
	var count int
	// Single retained range covers the entire request. Reuse the associated
	// immutable import even after raw snapshot retention has expired.
	err := db.QueryRow(ctx, `
		WITH retained AS (
			SELECT i.id,i.record_count,regexp_match(p.source_url,$2) AS scope
			FROM pull_runs p JOIN imports i ON i.id=p.omm_import_id
			WHERE p.provider=$1 AND p.outcome IN ('imported','unchanged','revalidated')
		)
		SELECT id,record_count FROM retained
		WHERE scope[1]=$3 AND scope[2]<=$4 AND scope[3]>=$5
		ORDER BY id DESC LIMIT 1`, spaceTrackGPHistory, spaceTrackHistoryPath.String(), requested[1], requested[2], requested[3]).Scan(&id, &count)
	if err != pgx.ErrNoRows {
		return id, count, err
	}
	var first, last string
	err = db.QueryRow(ctx, `
		WITH retained AS (
			SELECT regexp_match(p.source_url,$2) AS scope
			FROM pull_runs p
			WHERE p.provider=$1 AND p.omm_import_id IS NOT NULL
			  AND p.outcome IN ('imported','unchanged','revalidated')
		)
		SELECT scope[2],scope[3] FROM retained
		WHERE scope[1]=$3 AND scope[2]<=$5 AND scope[3]>=$4
		ORDER BY scope[2],scope[3] LIMIT 1`, spaceTrackGPHistory, spaceTrackHistoryPath.String(), requested[1], requested[2], requested[3]).Scan(&first, &last)
	if err == nil {
		return 0, 0, fmt.Errorf("Space-Track GP history overlaps a retained range (%s through %s UTC); request only uncovered days", first, last)
	}
	if err == pgx.ErrNoRows {
		err = nil
	}
	return 0, 0, err
}

var spaceTrackOMMFields = []string{
	"OBJECT_NAME", "OBJECT_ID", "EPOCH", "MEAN_MOTION", "ECCENTRICITY",
	"INCLINATION", "RA_OF_ASC_NODE", "ARG_OF_PERICENTER", "MEAN_ANOMALY",
	"EPHEMERIS_TYPE", "CLASSIFICATION_TYPE", "NORAD_CAT_ID", "ELEMENT_SET_NO",
	"REV_AT_EPOCH", "BSTAR", "MEAN_MOTION_DOT", "MEAN_MOTION_DDOT",
}

func spaceTrackOMM(normalized map[string]any) map[string]any {
	record := make(map[string]any, len(spaceTrackOMMFields))
	for _, field := range spaceTrackOMMFields {
		if value, ok := normalized[field]; ok {
			record[field] = value
		}
	}
	return record
}

func spaceTrackWindow(provider string, now time.Time) time.Time {
	now = now.UTC()
	switch provider {
	case spaceTrackSATCAT:
		if earliest := now.Truncate(24 * time.Hour).Add(17 * time.Hour); now.Before(earliest) {
			return earliest
		}
	case spaceTrackGP:
		if now.Minute() == 0 {
			return now.Truncate(time.Hour).Add(7 * time.Minute)
		}
	}
	return now
}

func doSpaceTrackRequest(client *http.Client, req *http.Request, username, password string) (*http.Response, error) {
	if req.URL.Scheme != "https" || req.URL.Host != "www.space-track.org" || req.URL.User != nil {
		return nil, fmt.Errorf("invalid Space-Track query origin")
	}
	session := *client
	session.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	session.Jar, _ = cookiejar.New(nil)
	form := url.Values{"identity": {username}, "password": {password}}
	login, err := http.NewRequestWithContext(req.Context(), http.MethodPost, spaceTrackOrigin+"/ajaxauth/login", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	login.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	login.Header.Set("User-Agent", req.Header.Get("User-Agent"))
	response, err := session.Do(login)
	if err != nil {
		return nil, fmt.Errorf("Space-Track login request failed: %w", err)
	}
	if response.StatusCode != http.StatusOK {
		return response, nil
	}
	response.Body.Close()
	if len(session.Jar.Cookies(req.URL)) == 0 {
		return nil, fmt.Errorf("Space-Track login returned no session cookie")
	}
	return session.Do(req)
}

func validateSpaceTrackPayload(path string, provider Provider) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	switch provider.Kind {
	case spaceTrackTIPKind:
		return readAnalysis(file, provider.Kind, func(map[string]any) error { return nil })
	case "omm-json":
		decoder := json.NewDecoder(file)
		token, err := decoder.Token()
		if err != nil || token != json.Delim('[') {
			return fmt.Errorf("expected Space-Track GP JSON array")
		}
		if provider.Name == spaceTrackGPHistory {
			return validateSpaceTrackHistory(decoder, provider.URL)
		}
	case "satcat":
		header, err := csv.NewReader(file).Read()
		if err != nil || !containsSpaceTrackSATCATHeader(header) {
			return fmt.Errorf("expected Space-Track SATCAT CSV header")
		}
	}
	return nil
}

func validateSpaceTrackHistory(decoder *json.Decoder, rawURL string) error {
	scope := spaceTrackHistoryPath.FindStringSubmatch(rawURL)
	if scope == nil {
		return fmt.Errorf("invalid Space-Track GP history query")
	}
	for decoder.More() {
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			return fmt.Errorf("invalid Space-Track GP history record")
		}
		_, id, epoch, err := Normalize(raw)
		if err != nil {
			return err
		}
		day := epoch.UTC().Format(time.DateOnly)
		if strconv.FormatInt(id, 10) != scope[1] || day < scope[2] || day > scope[3] {
			return fmt.Errorf("Space-Track GP history record outside requested NORAD ID or UTC dates")
		}
	}
	if _, err := decoder.Token(); err != nil {
		return fmt.Errorf("incomplete Space-Track GP history response")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return fmt.Errorf("unexpected data after Space-Track GP history response")
	}
	return nil
}

func containsSpaceTrackSATCATHeader(header []string) bool {
	found := make(map[string]bool, len(header))
	for _, column := range header {
		found[strings.TrimPrefix(column, "\ufeff")] = true
	}
	return found["NORAD_CAT_ID"] && found["OBJECT_NAME"] && found["OBJECT_ID"]
}

func readSpaceTrackTIP(r io.Reader, emit func(map[string]any) error) error {
	d := json.NewDecoder(r)
	start, err := d.Token()
	if err != nil || start != json.Delim('[') {
		return fmt.Errorf("expected Space-Track TIP JSON array")
	}
	for d.More() {
		var row struct {
			ID       json.Number `json:"ID"`
			NORAD    json.Number `json:"NORAD_CAT_ID"`
			Issued   string      `json:"MSG_EPOCH"`
			Estimate string      `json:"DECAY_EPOCH"`
			Window   json.Number `json:"WINDOW"`
		}
		if err := d.Decode(&row); err != nil {
			return fmt.Errorf("invalid Space-Track TIP row")
		}
		id, idErr := row.ID.Int64()
		issued, issuedErr := parseAnalysisTime(row.Issued)
		estimate, estimateErr := parseAnalysisTime(row.Estimate)
		if idErr != nil || id < 1 || issuedErr != nil || issued.Year() < 1957 || estimateErr != nil || estimate.Year() < 1957 {
			return fmt.Errorf("invalid Space-Track TIP identifier or epoch")
		}
		data := map[string]any{"report_id": id, "issued_at": issued.UTC(), "estimated_at": estimate.UTC()}
		if row.NORAD != "" {
			norad, err := row.NORAD.Int64()
			if err != nil || norad < 1 || norad > 999999999 {
				return fmt.Errorf("invalid Space-Track TIP catalog number")
			}
			data["norad_id"] = norad
		}
		if row.Window != "" {
			window, err := row.Window.Int64()
			if err != nil || window < 0 || window > 16777215 {
				return fmt.Errorf("invalid Space-Track TIP window")
			}
			data["window_minutes"] = window
		}
		if err := emit(data); err != nil {
			return err
		}
	}
	if _, err := d.Token(); err != nil {
		return fmt.Errorf("incomplete Space-Track TIP JSON array")
	}
	if _, err := d.Token(); err != io.EOF {
		return fmt.Errorf("unexpected data after Space-Track TIP JSON array")
	}
	return nil
}

func spaceTrackPredictions(ctx context.Context, db *pgxpool.Pool, from, to string, limit int) ([]LifecycleReport, int, error) {
	rows, err := db.Query(ctx, `
		WITH latest AS (
			SELECT DISTINCT ON (coalesce('object:' || (r.data->>'norad_id'), 'report:' || (r.data->>'report_id')))
				r.id, r.data, i.sha256, i.observed_at
			FROM analysis_rows r JOIN enrichment_imports i ON i.id=r.import_id
			WHERE i.kind=$1 AND i.source=$5
			ORDER BY coalesce('object:' || (r.data->>'norad_id'), 'report:' || (r.data->>'report_id')),
				(r.data->>'issued_at')::timestamptz DESC, (r.data->>'report_id')::bigint DESC, r.id DESC
		), filtered AS (
			SELECT *, left(data->>'estimated_at',10) AS day FROM latest
			WHERE ($2='' OR left(data->>'estimated_at',10)>=$2)
			  AND ($3='' OR left(data->>'estimated_at',10)<=$3)
		)
		SELECT (SELECT count(*) FROM filtered), f.id, f.data, f.sha256, f.observed_at
		FROM (SELECT 1) AS count_row
		LEFT JOIN LATERAL (
			SELECT * FROM filtered ORDER BY day DESC, id DESC LIMIT $4
		) f ON true ORDER BY f.day DESC, f.id DESC`, spaceTrackTIPKind, from, to, limit, spaceTrackTIPSource)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var reports []LifecycleReport
	var total int
	for rows.Next() {
		var id *int64
		var raw []byte
		var digest *string
		var observed *time.Time
		if err := rows.Scan(&total, &id, &raw, &digest, &observed); err != nil {
			return nil, 0, err
		}
		if id == nil {
			continue
		}
		var report struct {
			ID       int64  `json:"report_id"`
			NORAD    *int64 `json:"norad_id"`
			Issued   string `json:"issued_at"`
			Estimate string `json:"estimated_at"`
			Window   *int64 `json:"window_minutes"`
		}
		if err := json.Unmarshal(raw, &report); err != nil {
			return nil, 0, err
		}
		reports = append(reports, LifecycleReport{
			ObservationID: *id, NORAD: report.NORAD, Kind: spaceTrackTIPKind,
			Source: spaceTrackAttribution, SourceURL: spaceTrackOrigin + "/documentation",
			RecordKey: fmt.Sprintf("TIP %d", report.ID), SHA256: *digest, ObservedAt: *observed,
			Event: "Predicted reentry", DateTime: report.Estimate, DateText: report.Estimate,
			DateDay: report.Estimate[:10], Center: "Earth", Association: "unmatched",
			PredictionIssuedAt: report.Issued, PredictionWindow: report.Window,
		})
	}
	return reports, total, rows.Err()
}
