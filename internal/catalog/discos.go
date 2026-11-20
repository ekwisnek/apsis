package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const discosObjectFields = "cosparId,satno,mass,width,height,depth,diameter,span"
const discosURL = "https://discosweb.esoc.esa.int/api/objects?page%5Bsize%5D=100&page%5Bnumber%5D=1&sort=id&fields%5Bobject%5D=" + discosObjectFields
const discosArchiveFormat = "apsis-private-discos-pages-v1"

func DISCOSAttribution() DataAttribution {
	return DataAttribution{Title: "ESA DISCOS", Creator: "European Space Agency", SourceURL: "https://discosweb.esoc.esa.int/", LicenseID: "ESA-DISCOS-terms", LicenseURL: "https://discosweb.esoc.esa.int/", Changes: "Apsis derives coarse mass and size bands from privately retained source properties; original records are not redistributed.", Notice: "For providing our services we are using information from ESA DISCOS (Database and Information System Characterising Objects in Space), a single-source reference for launch information, object registration details, launch vehicle descriptions, as well as spacecraft information for all trackable, unclassified objects. We acknowledge ESA's efforts to maintain and operate this database with its APIs. Data is provided as is, without warranties or implied endorsement."}
}

type discosConfig struct {
	RequestInterval string        `json:"request_interval"`
	MaxWait         string        `json:"max_wait"`
	MaxPages        int           `json:"max_pages"`
	Every           time.Duration `json:"-"`
	Wait            time.Duration `json:"-"`
}

func loadDiscosConfig() (discosConfig, error) {
	c := discosConfig{RequestInterval: "2s", MaxWait: "60s", MaxPages: 2000}
	if path := os.Getenv("APSIS_DISCOS_CONFIG_FILE"); path != "" {
		f, e := os.Open(path)
		if e != nil {
			return c, e
		}
		defer f.Close()
		d := json.NewDecoder(io.LimitReader(f, 64<<10))
		d.DisallowUnknownFields()
		if e = d.Decode(&c); e != nil {
			return c, fmt.Errorf("invalid DISCOS configuration")
		}
		if e = d.Decode(new(any)); e != io.EOF {
			return c, fmt.Errorf("unexpected trailing DISCOS configuration")
		}
	}
	var e error
	c.Every, e = time.ParseDuration(c.RequestInterval)
	if e != nil || c.Every < time.Second || c.Every > time.Hour {
		return c, fmt.Errorf("DISCOS request_interval must be between 1s and 1h")
	}
	c.Wait, e = time.ParseDuration(c.MaxWait)
	if e != nil || c.Wait < time.Second || c.Wait > 10*time.Minute || c.MaxPages < 1 || c.MaxPages > 2000 {
		return c, fmt.Errorf("DISCOS max_wait must be between 1s and 10m; max_pages between 1 and 2000")
	}
	return c, nil
}

// The provider lock in pullWithSnapshots serializes this persisted budget across
// manual pulls, restarts and replicas. Reserve before issuing a request.
func discosNext(ctx context.Context, db *pgxpool.Pool) (time.Time, error) {
	var next time.Time
	e := db.QueryRow(ctx, "SELECT next_eligible FROM discos_request_state WHERE singleton=true").Scan(&next)
	if e == pgx.ErrNoRows {
		return time.Time{}, nil
	}
	return next, e
}
func doDiscosRequest(ctx context.Context, db *pgxpool.Pool, client *http.Client, req *http.Request, c discosConfig) (*http.Response, error) {
	next, e := discosNext(ctx, db)
	if e != nil {
		return nil, e
	}
	if delay := time.Until(next); delay > 0 {
		if delay > c.Wait {
			return nil, fmt.Errorf("DISCOS budget unavailable until %s; collection not imported", next.UTC().Format(time.RFC3339))
		}
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
	if _, e = db.Exec(ctx, `INSERT INTO discos_request_state(singleton,next_eligible) VALUES(true,now()+$1::bigint*interval '1 millisecond') ON CONFLICT(singleton) DO UPDATE SET next_eligible=greatest(discos_request_state.next_eligible,excluded.next_eligible)`, c.Every.Milliseconds()); e != nil {
		return nil, e
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(os.Getenv("ESA_DISCOS_TOKEN")))
	req.Header.Set("DiscosWeb-Api-Version", "2")
	req.Header.Set("Accept", "application/vnd.api+json")
	// Never forward the account credential through redirects, even with a caller's client.
	safeClient := *client
	safeClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	response, e := safeClient.Do(req)
	if e != nil {
		return nil, e
	}
	// Preserve the authenticated-request marker for diagnostic suppression,
	// including with custom transports that omit Response.Request.
	response.Request = req
	var until time.Time
	if retry := parseRetryAfter(response.Header.Get("Retry-After"), time.Now()); retry != nil {
		until = *retry
	}
	if response.Header.Get("X-RateLimit-Remaining") == "0" || response.StatusCode == 429 {
		if seconds, e := strconv.ParseInt(response.Header.Get("X-RateLimit-Reset"), 10, 64); e == nil && seconds > 0 && seconds < 4102444800 {
			if reset := time.Unix(seconds, 0); reset.After(until) {
				until = reset
			}
		}
		if !until.After(time.Now()) {
			until = time.Now().Add(time.Hour)
		}
	}
	if !until.IsZero() {
		if _, e = db.Exec(ctx, "UPDATE discos_request_state SET next_eligible=greatest(next_eligible,$1) WHERE singleton=true", until); e != nil {
			response.Body.Close()
			return nil, e
		}
	}
	return response, nil
}

type discosObject struct {
	ID         string `json:"id"`
	Type       string `json:"type"`
	Attributes struct {
		Satno    *int64   `json:"satno"`
		COSPAR   string   `json:"cosparId"`
		Mass     *float64 `json:"mass"`
		Width    *float64 `json:"width"`
		Height   *float64 `json:"height"`
		Depth    *float64 `json:"depth"`
		Diameter *float64 `json:"diameter"`
		Span     *float64 `json:"span"`
	} `json:"attributes"`
}
type discosPage struct {
	Data   []discosObject             `json:"data"`
	Links  map[string]json.RawMessage `json:"links"`
	Errors json.RawMessage            `json:"errors"`
	Meta   struct {
		Pagination struct {
			TotalPages  int `json:"totalPages"`
			CurrentPage int `json:"currentPage"`
			PageSize    int `json:"pageSize"`
		} `json:"pagination"`
	} `json:"meta"`
}

// []byte uses base64: the wrapper preserves each HTTP response's exact bytes.
// It is a private multi-response archive, not a reconstructed upstream response.
type discosArchive struct {
	Format string   `json:"format"`
	Pages  [][]byte `json:"pages"`
}

func parseDiscosPage(raw []byte) (discosPage, error) {
	var page discosPage
	if e := json.Unmarshal(raw, &page); e != nil {
		return page, fmt.Errorf("invalid DISCOS JSON response")
	}
	if page.Data == nil || len(page.Data) > 100 || len(page.Errors) > 0 && string(page.Errors) != "null" && string(page.Errors) != "[]" {
		return page, fmt.Errorf("DISCOS response is not a valid object collection")
	}
	p := page.Meta.Pagination
	if p.PageSize != 100 || p.CurrentPage < 1 || p.TotalPages < 0 || p.TotalPages > 2000 || p.TotalPages > 0 && p.CurrentPage > p.TotalPages || p.TotalPages == 0 && (p.CurrentPage != 1 || len(page.Data) != 0) {
		return page, fmt.Errorf("invalid DISCOS pagination metadata")
	}
	for _, object := range page.Data {
		id, e := strconv.ParseInt(object.ID, 10, 64)
		if e != nil || id < 1 || strconv.FormatInt(id, 10) != object.ID || object.Type != "object" {
			return page, fmt.Errorf("invalid DISCOS object identity")
		}
		a := object.Attributes
		if a.Satno != nil && (*a.Satno < 1 || *a.Satno > 999999999) {
			return page, fmt.Errorf("invalid DISCOS satellite catalog identifier")
		}
		if len(a.COSPAR) > 100 {
			return page, fmt.Errorf("oversized DISCOS international designator")
		}
		for _, number := range []*float64{a.Mass, a.Width, a.Height, a.Depth, a.Diameter, a.Span} {
			if number != nil && (math.IsNaN(*number) || math.IsInf(*number, 0) || *number < 0) {
				return page, fmt.Errorf("invalid DISCOS physical property")
			}
		}
	}
	return page, nil
}

func discosNextURL(current string, page discosPage) (string, error) {
	base, _ := url.Parse(current)
	previous, _ := strconv.Atoi(base.Query().Get("page[number]"))
	p := page.Meta.Pagination
	if previous != p.CurrentPage {
		return "", fmt.Errorf("DISCOS returned an unexpected page")
	}
	raw, ok := page.Links["next"]
	if !ok || string(raw) == "null" {
		if p.CurrentPage < p.TotalPages {
			return "", fmt.Errorf("DISCOS collection ended before its last page")
		}
		return "", nil
	}
	if p.CurrentPage >= p.TotalPages {
		return "", fmt.Errorf("DISCOS next link exceeds last page")
	}
	var link string
	if e := json.Unmarshal(raw, &link); e != nil {
		var object struct {
			Href string `json:"href"`
		}
		if e = json.Unmarshal(raw, &object); e != nil {
			return "", fmt.Errorf("invalid DISCOS next link")
		}
		link = object.Href
	}
	ref, e := url.Parse(link)
	if e != nil || link == "" {
		return "", fmt.Errorf("invalid DISCOS next link")
	}
	u := base.ResolveReference(ref)
	if u.Scheme != base.Scheme || u.Host != base.Host || u.Path != base.Path || u.User != nil || u.Fragment != "" {
		return "", fmt.Errorf("unsafe DISCOS pagination link")
	}
	q, e := url.ParseQuery(u.RawQuery)
	if e != nil {
		return "", fmt.Errorf("invalid DISCOS pagination query")
	}
	for key, values := range q {
		if len(values) != 1 {
			return "", fmt.Errorf("duplicate DISCOS pagination parameter")
		}
		if key != "page[number]" && key != "page[size]" && key != "sort" && key != "fields[object]" {
			return "", fmt.Errorf("unexpected DISCOS pagination parameter")
		}
	}
	number, e := strconv.Atoi(q.Get("page[number]"))
	if e != nil || number != previous+1 {
		return "", fmt.Errorf("nonsequential DISCOS page")
	}
	// Some JSON:API next links omit the original page size/sort/fieldset. Restore our
	// immutable collection parameters, rejecting attempts to change them.
	if q.Get("page[size]") != "" && q.Get("page[size]") != "100" || q.Get("sort") != "" && q.Get("sort") != "id" {
		return "", fmt.Errorf("DISCOS collection parameters changed")
	}
	if fields, present := q["fields[object]"]; present && fields[0] != discosObjectFields {
		return "", fmt.Errorf("DISCOS sparse fieldset changed during pagination")
	}
	q.Set("page[size]", "100")
	q.Set("sort", "id")
	q.Set("fields[object]", discosObjectFields)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func collectDiscos(ctx context.Context, db *pgxpool.Pool, client *http.Client, first *http.Response, startURL string, c discosConfig, result *PullResult) ([]byte, *HTTPDiagnostics, error) {
	archive := discosArchive{Format: discosArchiveFormat}
	response, current, total := first, startURL, 0
	totalPages := -1
	for {
		result.Reason = "response_error"
		raw, e := io.ReadAll(io.LimitReader(response.Body, 4<<20+1))
		response.Body.Close()
		if e != nil {
			return nil, nil, fmt.Errorf("read DISCOS page: %w", e)
		}
		total += len(raw)
		if len(raw) > 4<<20 || total > 90<<20 {
			result.Reason = "response_too_large"
			return nil, nil, fmt.Errorf("DISCOS collection exceeds archive bounds")
		}
		result.Reason = "validation_error"
		page, e := parseDiscosPage(raw)
		if e != nil {
			return nil, nil, e
		}
		archive.Pages = append(archive.Pages, raw)
		if totalPages >= 0 && totalPages != page.Meta.Pagination.TotalPages {
			return nil, nil, fmt.Errorf("DISCOS page count changed during collection")
		}
		totalPages = page.Meta.Pagination.TotalPages
		if totalPages > c.MaxPages {
			return nil, nil, fmt.Errorf("DISCOS collection exceeds configured max_pages")
		}
		next, e := discosNextURL(current, page)
		if e != nil {
			return nil, nil, e
		}
		if next == "" {
			break
		}
		if len(archive.Pages) >= c.MaxPages {
			return nil, nil, fmt.Errorf("DISCOS max_pages reached before collection completed")
		}
		req, e := http.NewRequestWithContext(ctx, http.MethodGet, next, nil)
		if e != nil {
			return nil, nil, e
		}
		req.Header.Set("User-Agent", "Apsis/0.1 (configured DISCOS enrichment)")
		result.Reason, result.HTTPStatus = "transport_error", 0
		response, e = doDiscosRequest(ctx, db, client, req, c)
		if e != nil {
			if eligible, budgetErr := discosNext(ctx, db); budgetErr == nil && eligible.After(time.Now()) {
				result.RetryAfter = &eligible
				if time.Until(eligible) > c.Wait {
					result.Reason = "rate_limit"
				}
			}
			return nil, nil, e
		}
		result.HTTPStatus = response.StatusCode
		result.RetryAfter = parseRetryAfter(response.Header.Get("Retry-After"), time.Now())
		if response.StatusCode != 200 {
			result.Reason = "http_error"
			d := responseDiagnostics(response, next, client, true)
			response.Body.Close()
			if eligible, budgetErr := discosNext(ctx, db); budgetErr == nil && eligible.After(time.Now()) {
				result.RetryAfter = &eligible
			}
			return nil, &d, fmt.Errorf("DISCOS page returned HTTP %d; collection not imported", response.StatusCode)
		}
		current = next
	}
	raw, e := json.Marshal(archive)
	return raw, nil, e
}

func ImportDISCOS(ctx context.Context, db *pgxpool.Pool, path, source string, observed time.Time) (ImportResult, error) {
	var result ImportResult
	if strings.TrimSpace(source) == "" {
		return result, fmt.Errorf("DISCOS source is required")
	}
	hash, _, e := hashFile(path)
	if e != nil {
		return result, e
	}
	f, e := os.Open(path)
	if e != nil {
		return result, e
	}
	defer f.Close()
	var archive discosArchive
	d := json.NewDecoder(io.LimitReader(f, maxSnapshotBytes+1))
	if e = d.Decode(&archive); e != nil {
		return result, fmt.Errorf("invalid private DISCOS archive")
	}
	if e = d.Decode(new(any)); e != io.EOF || archive.Format != discosArchiveFormat || len(archive.Pages) < 1 || len(archive.Pages) > 2000 {
		return result, fmt.Errorf("invalid private DISCOS collection")
	}
	tx, e := db.Begin(ctx)
	if e != nil {
		return result, e
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(72819302)"); e != nil {
		return result, e
	}
	e = tx.QueryRow(ctx, "SELECT id,record_count FROM enrichment_imports WHERE kind='discos' AND source=$1 AND sha256=$2", source, hash).Scan(&result.ID, &result.Records)
	if e == nil {
		result.Duplicate = true
		return result, nil
	}
	if e != pgx.ErrNoRows {
		return result, e
	}
	if observed.IsZero() {
		observed = time.Now().UTC()
	}
	if e = tx.QueryRow(ctx, "INSERT INTO enrichment_imports(kind,source,filename,sha256,observed_at) VALUES('discos',$1,$2,$3,$4) RETURNING id", source, filepath.Base(path), hash, observed).Scan(&result.ID); e != nil {
		return result, e
	}
	seen := map[string]bool{}
	totalPages := -1
	for index, raw := range archive.Pages {
		page, e := parseDiscosPage(raw)
		if e != nil {
			return result, e
		}
		// Validate completeness even when seeding an archive without network access.
		if totalPages >= 0 && totalPages != page.Meta.Pagination.TotalPages {
			return result, fmt.Errorf("DISCOS page count changed during collection")
		}
		totalPages = page.Meta.Pagination.TotalPages
		current := fmt.Sprintf("https://discosweb.esoc.esa.int/api/objects?page[number]=%d", index+1)
		next, e := discosNextURL(current, page)
		if e != nil || (next == "") != (index == len(archive.Pages)-1) {
			return result, fmt.Errorf("incomplete DISCOS archive pagination")
		}
		for _, object := range page.Data {
			if seen[object.ID] {
				return result, fmt.Errorf("duplicate DISCOS object; collection changed during pagination")
			}
			seen[object.ID] = true
			private, _ := json.Marshal(object.Attributes)
			if _, e = tx.Exec(ctx, `INSERT INTO discos_records(import_id,discos_id,norad_id,designator,properties) VALUES($1,$2,$3,$4,$5)`, result.ID, object.ID, object.Attributes.Satno, object.Attributes.COSPAR, private); e != nil {
				return result, e
			}
			result.Records++
		}
	}
	if _, e = tx.Exec(ctx, "UPDATE enrichment_imports SET record_count=$1 WHERE id=$2", result.Records, result.ID); e != nil {
		return result, e
	}
	return result, tx.Commit(ctx)
}

type DISCOSBand struct {
	MassBand   string    `json:"mass_band"`
	SizeBand   string    `json:"size_band"`
	ObservedAt time.Time `json:"observed_at"`
	SHA256     string    `json:"sha256"`
}
type DISCOSSummary struct {
	Format            string          `json:"format"`
	NORAD             int64           `json:"norad_id"`
	Attribution       DataAttribution `json:"attribution"`
	Profiles          []DISCOSBand    `json:"profiles"`
	IdentityConflicts int             `json:"identity_conflicts"`
	Notice            string          `json:"notice"`
}

func discosBands(a discosObject) (string, string) {
	band := func(value *float64, edges []float64, labels []string) string {
		if value == nil || *value <= 0 {
			return "Unknown"
		}
		for i, edge := range edges {
			if *value < edge {
				return labels[i]
			}
		}
		return labels[len(labels)-1]
	}
	mass := band(a.Attributes.Mass, []float64{1, 10, 100, 1000, 10000}, []string{"Under 1 kg", "1–<10 kg", "10–<100 kg", "100–<1,000 kg", "1,000–<10,000 kg", "10,000 kg or more"})
	var largest *float64
	for _, value := range []*float64{a.Attributes.Width, a.Attributes.Height, a.Attributes.Depth, a.Attributes.Diameter, a.Attributes.Span} {
		if value != nil && (largest == nil || *value > *largest) {
			largest = value
		}
	}
	size := band(largest, []float64{0.1, 1, 10}, []string{"Under 0.1 m", "0.1–<1 m", "1–<10 m", "10 m or more"})
	return mass, size
}

// Only this allowlisted projection crosses HTTP. Do not return source objects,
// exact properties, source IDs, names, relationships or raw files here.
func DISCOSObjectSummary(ctx context.Context, db *pgxpool.Pool, id int64) (DISCOSSummary, error) {
	out := DISCOSSummary{Format: "apsis-discos-derived-v1", NORAD: id, Attribution: DISCOSAttribution(), Profiles: []DISCOSBand{}, Notice: "Apsis-derived bands from the latest retained ESA DISCOS snapshot. Size uses the largest available reported dimension, which may be incomplete. These bands do not establish collision probability, maneuverability, live operational status or reentry risk. Enrichment remains current during historical playback."}
	rows, e := db.Query(ctx, `WITH latest AS (SELECT DISTINCT ON(source) id,observed_at,sha256 FROM enrichment_imports WHERE kind='discos' ORDER BY source,observed_at DESC,id DESC)
SELECT r.properties,r.designator,i.observed_at,i.sha256,coalesce((SELECT payload->>'OBJECT_ID' FROM elements WHERE norad_id=$1 AND NOT historical_only ORDER BY epoch DESC,id DESC LIMIT 1),'')
FROM latest i JOIN discos_records r ON r.import_id=i.id WHERE r.norad_id=$1 ORDER BY i.observed_at DESC,r.discos_id LIMIT 101`, id)
	if e != nil {
		return out, e
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		count++
		if count > 100 {
			return out, fmt.Errorf("too many DISCOS identity candidates")
		}
		var raw []byte
		var sourceID, catalogID string
		var profile DISCOSBand
		if e = rows.Scan(&raw, &sourceID, &profile.ObservedAt, &profile.SHA256, &catalogID); e != nil {
			return out, e
		}
		if sourceID != "" && (designator(sourceID) == "" || designator(catalogID) != "" && sourceID != designator(catalogID)) {
			out.IdentityConflicts++
			continue
		}
		var object discosObject
		if e = json.Unmarshal(raw, &object.Attributes); e != nil {
			return out, e
		}
		profile.MassBand, profile.SizeBand = discosBands(object)
		out.Profiles = append(out.Profiles, profile)
	}
	return out, rows.Err()
}

// bytes.Reader is used when handing a composed private archive to the existing
// bounded archival path; no original bytes reach public enrichment tables.
func discosArchiveBody(raw []byte) io.ReadCloser { return io.NopCloser(bytes.NewReader(raw)) }
