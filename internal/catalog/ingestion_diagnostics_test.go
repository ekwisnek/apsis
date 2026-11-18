package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"
)

func diagnosticTestContext(buffer *bytes.Buffer) context.Context {
	return context.WithValue(context.Background(), ingestionLogKey{}, slog.New(slog.NewJSONHandler(buffer, nil)))
}
func TestDiagnosticRedaction(t *testing.T) {
	for _, provider := range Providers() {
		if safe := diagnosticURL(provider.URL); safe != provider.URL {
			t.Fatalf("public provider URL/cache identity changed: %s -> %s", provider.URL, safe)
		}
	}
	raw := "https://private-user:private-password@example.invalid/data?FORMAT=json&api_key=private-key#private-fragment"
	safe := diagnosticURL(raw)
	for _, secret := range []string{"private-user", "private-password", "private-key", "private-fragment"} {
		if strings.Contains(safe, secret) {
			t.Fatal("credential URL leak", safe)
		}
	}
	if !strings.Contains(safe, "FORMAT=json") || !credentialURL(raw) {
		t.Fatal("public filters or credential detection")
	}
	text := diagnosticText(`{"error":"moved","token":"body-secret","password":"password-secret","cookie":"cookie-secret"} Bearer bearer-secret https://u:p@example.invalid/x?api_key=url-secret`, 4096)
	for _, secret := range []string{"body-secret", "password-secret", "cookie-secret", "bearer-secret", "url-secret", "u:p"} {
		if strings.Contains(text, secret) {
			t.Fatal("credential text leak", text)
		}
	}
	err := safeIngestionError(fmtErrorForTest(raw))
	if !errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "private-password") {
		t.Fatal("safe error lost identity or leaked URL", err)
	}
	value := boundedText(strings.Repeat("🌎", 100), 17)
	if len(value) > 17 || !utf8.ValidString(value) {
		t.Fatal("invalid bounded UTF-8")
	}
}
func fmtErrorForTest(raw string) error { return &urlTestError{raw: raw} }

type urlTestError struct{ raw string }

func (e *urlTestError) Error() string { return "download " + e.raw + ": deadline" }
func (e *urlTestError) Unwrap() error { return context.DeadlineExceeded }

type countedReader struct {
	io.Reader
	n int
}

func (r *countedReader) Read(p []byte) (int, error) { n, e := r.Reader.Read(p); r.n += n; return n, e }
func TestBoundedResponseDiagnostics(t *testing.T) {
	reader := &countedReader{Reader: strings.NewReader(strings.Repeat("x", 100000))}
	response := &http.Response{Header: http.Header{"Content-Type": {"text/plain"}, "Set-Cookie": {"private-cookie"}, "Authorization": {"private-auth"}, "X-Request-Id": {"request-42"}}, Body: io.NopCloser(reader)}
	d := responseDiagnostics(response, "https://example.invalid/data", nil, true)
	if reader.n != diagnosticBodyLimit+1 || len(d.BodyPreview) != diagnosticBodyLimit || !d.BodyTruncated || d.Headers["X-Request-ID"] != "request-42" {
		t.Fatalf("unbounded or missing diagnostics: %+v read=%d", d, reader.n)
	}
	if d.Headers["Set-Cookie"] != "" || d.Headers["Authorization"] != "" {
		t.Fatal("sensitive headers retained")
	}
	reader.n = 0
	response.Header.Set("Content-Type", "image/png")
	d = responseDiagnostics(response, "https://example.invalid/data", nil, true)
	if d.BodyOmitted != "unsupported_content_type" || reader.n != 0 {
		t.Fatal("binary preview read")
	}
	response.Header.Set("Content-Type", "text/plain")
	d = responseDiagnostics(response, "https://u:p@example.invalid/data", nil, true)
	if d.BodyOmitted != "credential_bearing_request" || reader.n != 0 {
		t.Fatal("credential-bearing body captured")
	}
	response.Request = httptest.NewRequest("GET", "https://example.invalid/data", nil)
	response.Request.Header.Set("Authorization", "Bearer hidden")
	d = responseDiagnostics(response, "https://example.invalid/data", nil, true)
	if d.BodyOmitted != "credential_bearing_request" {
		t.Fatal("authenticated response previewed")
	}
}

func TestSlowErrorPreviewIsBounded(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(404)
		w.Write([]byte("partial"))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer upstream.Close()
	response, e := upstream.Client().Get(upstream.URL)
	if e != nil {
		t.Fatal(e)
	}
	defer response.Body.Close()
	started := time.Now()
	d := responseDiagnostics(response, upstream.URL, nil, true)
	if time.Since(started) > diagnosticReadTimeout+time.Second || d.ReadError == "" || !d.BodyTruncated || d.BodyPreview != "partial" {
		t.Fatal("slow diagnostics were not bounded", d)
	}
}

func TestIngestionDiagnosticsIntegration(t *testing.T) {
	connection := os.Getenv("APSIS_TEST_DATABASE_URL")
	if connection == "" {
		t.Skip("APSIS_TEST_DATABASE_URL not set")
	}
	var logs bytes.Buffer
	ctx := diagnosticTestContext(&logs)
	db, e := pgxpool.New(ctx, connection)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if e = Migrate(ctx, db); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec(ctx, "TRUNCATE schedule_state,pull_runs,enrichment_imports RESTART IDENTITY CASCADE"); e != nil {
		t.Fatal(e)
	}
	defer db.Exec(context.Background(), "TRUNCATE schedule_state")
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("X-Request-ID", "lookup-42")
		w.Header().Set("Set-Cookie", "credential-cookie")
		w.Header().Set("Retry-After", "7200")
		w.WriteHeader(404)
		w.Write([]byte("BODY-MARKER token=secret-value " + strings.Repeat("public-notice ", 2000)))
	}))
	defer upstream.Close()
	provider := Provider{"supgp-intelsat", "supgp", "diagnostic-test", upstream.URL + "/sup-gp.php?SOURCE=Intelsat-E&FORMAT=csv"}
	result, e := PullWithSnapshots(ctx, db, provider, upstream.Client(), t.TempDir(), false)
	if e == nil || result.Reason != "http_error" || !result.Halted || !result.DiagnosticCaptured || result.Family != "celestrak" || result.RunID == 0 {
		t.Fatalf("missing failure context: %+v %v", result, e)
	}
	var raw []byte
	var storedReason string
	var elapsed int64
	if e = db.QueryRow(ctx, "SELECT diagnostics,reason,duration_ms FROM pull_runs WHERE id=$1", result.RunID).Scan(&raw, &storedReason, &elapsed); e != nil {
		t.Fatal(e)
	}
	var d HTTPDiagnostics
	if e = json.Unmarshal(raw, &d); e != nil {
		t.Fatal(e)
	}
	if !d.BodyTruncated || len(d.BodyPreview) > diagnosticBodyLimit || !strings.Contains(d.BodyPreview, "BODY-MARKER") || strings.Contains(d.BodyPreview, "secret-value") || d.Headers["X-Request-ID"] != "lookup-42" || storedReason != "http_error" || elapsed < 0 {
		t.Fatal("missing/redaction diagnostics", d)
	}
	if strings.Contains(logs.String(), "BODY-MARKER") || strings.Contains(logs.String(), "credential-cookie") || strings.Contains(logs.String(), "secret-value") {
		t.Fatal("body or credential data entered container logs")
	}
	// Shared-family deferrals never make another HTTP request or fake a pull run.
	blocked, e := PullWithSnapshots(ctx, db, Provider{"omm-active", "omm-json", "test", upstream.URL + "/gp.php"}, upstream.Client(), "", false)
	if e != nil || blocked.Reason != "family_paused" || blocked.BlockedBy != "supgp-intelsat" || blocked.RunID != 0 || calls.Load() != 1 {
		t.Fatalf("family context lost: %+v %v", blocked, e)
	}
	now := time.Now()
	config := ScheduleConfig{Backoff: 168 * time.Hour, Tasks: []ScheduleTask{{Provider: "omm-active", Every: 2 * time.Hour}}}
	if _, e = db.Exec(ctx, "INSERT INTO schedule_state(provider,interval_seconds,next_run) VALUES('omm-active',7200,$1)", now.Add(-time.Minute)); e != nil {
		t.Fatal(e)
	}
	if e = RunDue(ctx, db, config, now, func(c context.Context, pool *pgxpool.Pool, p Provider, _ *http.Client) (PullResult, error) {
		return PullWithSnapshots(c, pool, Provider{p.Name, p.Kind, p.Source, upstream.URL + "/gp.php"}, upstream.Client(), "", false)
	}); e != nil {
		t.Fatal(e)
	}
	var reason, blocking string
	if e = db.QueryRow(ctx, "SELECT last_reason,blocked_by FROM schedule_state WHERE provider='omm-active'").Scan(&reason, &blocking); e != nil || reason != "family_paused" || blocking != "supgp-intelsat" {
		t.Fatal("schedule reason not retained", reason, blocking, e)
	}
	if e = ResumeSchedule(ctx, db, "supgp-intelsat"); e != nil {
		t.Fatal(e)
	}
	deferred, e := PullWithSnapshots(ctx, db, provider, upstream.Client(), "", false)
	if e != nil || deferred.Reason != "retry_after" || deferred.NextEligible == nil || calls.Load() != 1 {
		t.Fatal("resume bypassed Retry-After", deferred, e)
	}
	history, e := PullHistoryForProvider(ctx, db, "supgp-intelsat")
	if e != nil || len(history) != 1 || history[0]["diagnostics"] == nil {
		t.Fatal("filtered diagnostic history", e)
	}
	if wrong, e := PullHistoryForProvider(ctx, db, "noaa-alerts"); e != nil || len(wrong) != 0 {
		t.Fatal("provider filter ignored")
	}
	privateProvider := Provider{"private-diagnostic", "satcat", "private-test", strings.Replace(upstream.URL, "http://", "http://private-user:private-password@", 1) + "/source?api_key=private-key"}
	privateResult, privateErr := PullWithSnapshots(ctx, db, privateProvider, upstream.Client(), "", false)
	if privateErr == nil || !privateResult.DiagnosticCaptured {
		t.Fatal("missing private-request metadata")
	}
	privateHistory, e := PullHistoryForProvider(ctx, db, "private-diagnostic")
	if e != nil || len(privateHistory) != 1 {
		t.Fatal(e)
	}
	encoded, _ := json.Marshal(privateHistory)
	for _, secret := range []string{"private-user", "private-password", "private-key", "BODY-MARKER", "credential-cookie"} {
		if strings.Contains(string(encoded), secret) {
			t.Fatal("credential-bearing history leaked data", string(encoded))
		}
	}
	if !strings.Contains(string(encoded), "credential_bearing_request") {
		t.Fatal("missing preview omission reason")
	}
	decoder := json.NewDecoder(strings.NewReader(logs.String()))
	pulls, schedules, resumes := 0, 0, 0
	for decoder.More() {
		var event map[string]any
		if e = decoder.Decode(&event); e != nil {
			t.Fatal("non-JSON ingestion log", e)
		}
		switch event["event"] {
		case "ingestion.pull":
			pulls++
			if event["provider"] == nil || event["reason"] == nil || event["duration_ms"] == nil {
				t.Fatal("missing structured fields")
			}
		case "ingestion.schedule":
			schedules++
			if event["blocked_by"] != "supgp-intelsat" || event["next_run"] == nil {
				t.Fatal("schedule decision context lost")
			}
		case "ingestion.resume":
			resumes++
		}
	}
	if pulls < 3 || schedules != 1 || resumes != 1 {
		t.Fatal("missing operational log events", pulls, schedules, resumes)
	}
}
