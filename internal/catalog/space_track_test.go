package catalog

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const spaceTrackTIPFixture = `[
		{"ID":"10","NORAD_CAT_ID":"12345","MSG_EPOCH":"2026-11-19 13:00:00","DECAY_EPOCH":"2026-11-20 03:00:00","WINDOW":"15"},
		{"ID":11,"NORAD_CAT_ID":12345,"MSG_EPOCH":"2026-11-19 14:00:00","DECAY_EPOCH":"2026-11-20 04:00:00","WINDOW":0},
		{"ID":12,"NORAD_CAT_ID":null,"MSG_EPOCH":"2026-11-19 15:00:00","DECAY_EPOCH":"2026-11-20 05:00:00","WINDOW":null}
	]`

func TestSpaceTrackTIPParsing(t *testing.T) {
	var records []map[string]any
	if err := readAnalysis(strings.NewReader(spaceTrackTIPFixture), spaceTrackTIPKind, func(row map[string]any) error {
		records = append(records, row)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(records) != 3 || records[0]["window_minutes"] != int64(15) || records[1]["window_minutes"] != int64(0) || records[2]["norad_id"] != nil ||
		records[1]["estimated_at"].(time.Time).Format(time.RFC3339) != "2026-11-20T04:00:00Z" {
		t.Fatalf("unexpected TIP records: %#v", records)
	}
	for _, invalid := range []string{"<html>login</html>", "null", "[]{}", `[{"ID":0}]`} {
		if err := readAnalysis(strings.NewReader(invalid), spaceTrackTIPKind, func(map[string]any) error { return nil }); err == nil {
			t.Fatalf("accepted %s", invalid)
		}
	}
	if err := readAnalysis(strings.NewReader("[]"), spaceTrackTIPKind, func(map[string]any) error {
		t.Fatal("empty response emitted a row")
		return nil
	}); err != nil {
		t.Fatal(err)
	}

}

func TestSpaceTrackTIPImportAndLifecycle(t *testing.T) {
	db := discosTestDB(t)
	ctx := context.Background()
	t.Setenv("SPACE_TRACK_USERNAME", "user@example.test")
	t.Setenv("SPACE_TRACK_PASSWORD", "synthetic-password")
	client := &http.Client{Transport: spaceTrackTransport(func(req *http.Request) (*http.Response, error) {
		header := make(http.Header)
		body := spaceTrackTIPFixture
		if req.Method == http.MethodPost {
			header.Add("Set-Cookie", "session=synthetic; Path=/; Secure")
			body = ""
		}
		return &http.Response{StatusCode: http.StatusOK, Header: header, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})}
	provider := Provider{spaceTrackTIPKind, spaceTrackTIPKind, spaceTrackTIPSource, spaceTrackTIPURL}
	root := t.TempDir()
	result, err := PullWithSnapshots(ctx, db, provider, client, root, false)
	if err != nil || result.Outcome != "imported" || result.Records != 3 || result.SnapshotManifest == "" {
		t.Fatalf("TIP pull failed: %+v, %v", result, err)
	}
	retry, err := PullWithSnapshots(ctx, db, provider, client, root, false)
	if err != nil || retry.Reason != "request_floor" || retry.RunID != 0 {
		t.Fatalf("TIP pull bypassed request floor: %+v, %v", retry, err)
	}
	reports, total, err := spaceTrackPredictions(ctx, db, "2026-11-20", "2026-11-20", 10)
	if err != nil || total != 2 || len(reports) != 2 {
		t.Fatalf("expected two latest TIPs: %+v, %d, %v", reports, total, err)
	}
	for _, report := range reports {
		if report.NORAD != nil && (report.RecordKey != "TIP 11" || report.TargetID != nil || report.PredictionWindow == nil || *report.PredictionWindow != 0) {
			t.Fatalf("unexpected latest TIP: %+v", report)
		}
	}
}

type spaceTrackTransport func(*http.Request) (*http.Response, error)

func (f spaceTrackTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestSpaceTrackSession(t *testing.T) {
	var calls int
	client := &http.Client{Transport: spaceTrackTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		h := make(http.Header)
		if calls == 1 {
			if req.Method != http.MethodPost || req.URL.String() != spaceTrackOrigin+"/ajaxauth/login" ||
				req.ParseForm() != nil || req.PostForm.Get("identity") != "user@example.test" || req.PostForm.Get("password") != "test + $ &" {
				t.Fatal("unexpected Space-Track login request")
			}
			h.Add("Set-Cookie", "session=synthetic; Path=/; Secure")
		} else if req.Method != http.MethodGet || req.URL.String() != spaceTrackTIPURL || req.Header.Get("Cookie") != "session=synthetic" {
			t.Fatal("unexpected Space-Track retrieval request")
		}
		return &http.Response{StatusCode: http.StatusOK, Header: h, Body: io.NopCloser(strings.NewReader("[]")), Request: req}, nil
	})}
	req, err := http.NewRequest(http.MethodGet, spaceTrackTIPURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := doSpaceTrackRequest(client, req, "user@example.test", "test + $ &")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if calls != 2 || client.Jar != nil {
		t.Fatalf("session did not stay isolated, request count %d", calls)
	}
}

func TestSpaceTrackSATCATScheduleAndImport(t *testing.T) {
	ctx := context.Background()
	db := discosTestDB(t)
	now := time.Date(2026, 11, 20, 16, 55, 0, 0, time.UTC)
	config := ScheduleConfig{
		Backoff: 7 * 24 * time.Hour,
		Tasks:   []ScheduleTask{{Provider: spaceTrackSATCAT, Every: 24 * time.Hour}},
	}
	if err := ConfigureSchedules(ctx, db, config, now); err != nil {
		t.Fatal(err)
	}
	calls := 0
	run := func(_ context.Context, _ *pgxpool.Pool, p Provider, _ *http.Client) (PullResult, error) {
		calls++
		if p.Name != spaceTrackSATCAT || p.Kind != "satcat" {
			t.Fatalf("unexpected scheduled provider: %+v", p)
		}
		return PullResult{Outcome: "imported"}, nil
	}
	for _, at := range []time.Time{now, now.Add(4 * time.Minute), now.Add(5 * time.Minute), now.Add(time.Hour)} {
		if err := RunDue(ctx, db, config, at, run); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Fatalf("scheduled SATCAT calls: %d", calls)
	}
	path := filepath.Join(t.TempDir(), "satcat.csv")
	const data = "NORAD_CAT_ID,OBJECT_NAME,OBJECT_ID,COUNTRY,LAUNCH,SITE,DECAY,OBJECT_TYPE\n12345,SYNTHETIC,2000-001A,US,2000-01-01,AFETR,2026-11-19,PAYLOAD\n"
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if err := validateSpaceTrackPayload(path, Provider{Kind: "satcat"}); err != nil {
		t.Fatal(err)
	}
	imp, err := ImportSnapshot(ctx, db, path, "satcat", "usspacecom-space-track-satcat", now)
	if err != nil || imp.Records != 1 {
		t.Fatalf("SATCAT import failed: %+v, %v", imp, err)
	}
	var decay, site string
	if err = db.QueryRow(ctx, `SELECT fields->>'decay_date',fields->>'launch_site' FROM enrichment_rows WHERE import_id=$1`, imp.ID).Scan(&decay, &site); err != nil || decay != "2026-11-19" || site != "AFETR" {
		t.Fatalf("legacy SATCAT fields: %q %q %v", decay, site, err)
	}
}

func TestSpaceTrackGPHistoryRetention(t *testing.T) {
	ctx := context.Background()
	db := discosTestDB(t)
	t.Setenv("SPACE_TRACK_USERNAME", "user@example.test")
	t.Setenv("SPACE_TRACK_PASSWORD", "synthetic-password")
	const body = `[{"OBJECT_NAME":"SYNTHETIC","NORAD_CAT_ID":"25544","EPOCH":"2026-11-10T00:12:55","MEAN_MOTION":"15.5","ECCENTRICITY":"0.0005","INCLINATION":"51.6","RA_OF_ASC_NODE":"200.1","ARG_OF_PERICENTER":"18.5","MEAN_ANOMALY":"142","BSTAR":"0.00004","MEAN_MOTION_DOT":"0","MEAN_MOTION_DDOT":"0","GP_ID":"123"}]`
	calls := 0
	client := &http.Client{Transport: spaceTrackTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		header := make(http.Header)
		if req.Method == http.MethodPost {
			header.Add("Set-Cookie", "session=synthetic; Path=/; Secure")
		}
		return &http.Response{StatusCode: http.StatusOK, Header: header, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})}
	root := t.TempDir()
	pull := func(from, through string) (PullResult, error) {
		p, err := SpaceTrackHistoryProvider(25544, from, through, time.Date(2026, 11, 20, 1, 0, 0, 0, time.UTC))
		if err != nil {
			t.Fatal(err)
		}
		return PullWithSnapshots(ctx, db, p, client, root, false)
	}
	first, err := pull("2026-11-10", "2026-11-11")
	if err != nil || first.Outcome != "imported" || first.Records != 1 {
		t.Fatalf("history pull failed: %+v %v", first, err)
	}
	repeat, err := pull("2026-11-10", "2026-11-10")
	if err != nil || repeat.Outcome != "available" || repeat.ImportID == nil || *repeat.ImportID != *first.ImportID {
		t.Fatalf("history reuse failed: %+v %v", repeat, err)
	}
	if _, err = pull("2026-11-11", "2026-11-12"); err == nil || !strings.Contains(err.Error(), "overlaps a retained range") || calls != 2 {
		t.Fatalf("overlapping history made another request: %d requests, %v", calls, err)
	}
	var sourceMetadata bool
	if err = db.QueryRow(ctx, `SELECT payload ? 'GP_ID' FROM elements WHERE norad_id=25544`).Scan(&sourceMetadata); err != nil || sourceMetadata {
		t.Fatalf("unexpected unprojected upstream GP metadata: %v %v", sourceMetadata, err)
	}
	if records, err := Catalog(ctx, db); err != nil || len(records) != 0 {
		t.Fatalf("historical-only object entered current catalog: %d %v", len(records), err)
	}
	path := filepath.Join(t.TempDir(), "gp.json")
	if err = os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = ImportSnapshot(ctx, db, path, "omm-json", spaceTrackGPSource, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if records, err := Catalog(ctx, db); err != nil || len(records) != 1 || len(records[0].Sources) != 2 {
		t.Fatalf("matching current GP did not promote the same retained element: %+v %v", records, err)
	}
}
