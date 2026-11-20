package catalog

import (
	"context"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const diagnosticBodyLimit = 4096
const diagnosticReadTimeout = 2 * time.Second

type HTTPDiagnostics struct {
	Headers       map[string]string `json:"headers,omitempty"`
	BodyPreview   string            `json:"body_preview,omitempty"`
	BodyTruncated bool              `json:"body_truncated,omitempty"`
	BodyOmitted   string            `json:"body_omitted,omitempty"`
	ReadError     string            `json:"read_error,omitempty"`
}

type ingestionLogKey struct{}
type ingestionTriggerKey struct{}

var defaultIngestionLogger = slog.New(slog.NewJSONHandler(os.Stderr, nil))

func ingestionLogger(ctx context.Context) *slog.Logger {
	if logger, ok := ctx.Value(ingestionLogKey{}).(*slog.Logger); ok {
		return logger
	}
	return defaultIngestionLogger
}
func ingestionTrigger(ctx context.Context) string {
	if trigger, ok := ctx.Value(ingestionTriggerKey{}).(string); ok {
		return trigger
	}
	return "manual"
}
func providerFamily(provider Provider) string {
	if isSpaceTrackProvider(provider.Name) {
		return "space-track"
	}
	if provider.Kind == "discos" {
		return "esa-discos"
	}
	if isCelestrakProvider(provider.Name) {
		return "celestrak"
	}
	if satNOGSProvider(provider.Name) {
		return "satnogs"
	}
	if provider.Kind == "ll2" {
		return "launches"
	}
	return provider.Name
}

// Preserve documented public query filters; redact every other query value.
var publicQueryKeys = map[string]bool{
	"format": true, "group": true, "source": true, "name": true, "special": true, "catnr": true, "intdes": true, "file": true,
	"start": true, "end": true, "index": true, "status": true, "mode": true, "limit": true, "ordering": true,
	"include_suborbital": true, "hide_recent_previous": true,
	"page[size]": true, "page[number]": true, "sort": true,
	"fields[object]": true,
}

func diagnosticURL(raw string) string {
	u, e := url.Parse(raw)
	if e != nil || u.Opaque != "" {
		return "[invalid URL]"
	}
	u.User = nil
	u.Fragment = ""
	values, e := url.ParseQuery(u.RawQuery)
	if e != nil {
		u.RawQuery = "redacted=invalid-query"
	} else {
		changed := false
		for key := range values {
			if !publicQueryKeys[strings.ToLower(key)] {
				values[key] = []string{"[redacted]"}
				changed = true
			}
		}
		// Retain exact public URL bytes for existing conditional-request baselines.
		if changed {
			u.RawQuery = values.Encode()
		}
	}
	return boundedText(u.String(), 2048)
}
func credentialURL(raw string) bool {
	u, e := url.Parse(raw)
	if e != nil || u.User != nil {
		return true
	}
	values, e := url.ParseQuery(u.RawQuery)
	if e != nil {
		return true
	}
	for key := range values {
		if !publicQueryKeys[strings.ToLower(key)] {
			return true
		}
	}
	return false
}

var diagnosticURLs = regexp.MustCompile(`(?i)https?://[^\s"'<>]+`)
var credentialLines = regexp.MustCompile(`(?im)\b(?:authorization|proxy-authorization|cookie|set-cookie)\s*[:=]\s*[^\r\n]*`)
var credentialPairs = regexp.MustCompile(`(?i)(["']?(?:authorization|proxy-authorization|cookie|set-cookie|password|passwd|secret|client_secret|access_token|refresh_token|api[_-]?key|token|session(?:[_-]?id)?)["']?\s*[:=]\s*)(?:"[^"]*"|'[^']*'|[^\s&<>,;]+)`)
var bearerValue = regexp.MustCompile(`(?i)\b(?:Bearer|Basic)\s+[A-Za-z0-9+/_=.-]+`)

func boundedText(value string, limit int) string {
	value = strings.ToValidUTF8(value, "�")
	value = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, value)
	if len(value) <= limit {
		return value
	}
	value = value[:limit]
	for !utf8.ValidString(value) {
		value = value[:len(value)-1]
	}
	return value
}
func diagnosticText(value string, limit int) string {
	value = diagnosticURLs.ReplaceAllStringFunc(value, diagnosticURL)
	value = credentialLines.ReplaceAllString(value, "[credential header redacted]")
	value = credentialPairs.ReplaceAllString(value, "${1}[redacted]")
	value = bearerValue.ReplaceAllString(value, "[authorization redacted]")
	return boundedText(value, limit)
}

type ingestionError struct {
	cause error
	text  string
}

func (e ingestionError) Error() string { return e.text }
func (e ingestionError) Unwrap() error { return e.cause }
func safeIngestionError(e error) error {
	if e == nil {
		return nil
	}
	return ingestionError{e, diagnosticText(e.Error(), 2048)}
}

func credentialRequest(response *http.Response, rawURL string, client *http.Client) bool {
	if strings.HasPrefix(rawURL, spaceTrackOrigin+"/") || credentialURL(rawURL) || client != nil && client.Jar != nil {
		return true
	}
	if response.Request != nil {
		for _, key := range []string{"Authorization", "Proxy-Authorization", "Cookie"} {
			if response.Request.Header.Get(key) != "" {
				return true
			}
		}
	}
	return false
}
func responseDiagnostics(response *http.Response, rawURL string, client *http.Client, preview bool) HTTPDiagnostics {
	diagnostics := HTTPDiagnostics{Headers: map[string]string{}}
	private := credentialRequest(response, rawURL, client)
	for _, key := range []string{"Content-Type", "Content-Length", "Date", "ETag", "Last-Modified", "Retry-After", "Location", "X-Request-ID", "Request-ID", "CF-Ray", "X-RateLimit-Limit", "X-RateLimit-Remaining", "X-RateLimit-Reset", "RateLimit-Limit", "RateLimit-Remaining", "RateLimit-Reset"} {
		value := response.Header.Get(key)
		if value == "" {
			continue
		}
		if key == "Location" {
			if private {
				continue
			}
			value = diagnosticURL(value)
		}
		diagnostics.Headers[key] = diagnosticText(value, 256)
	}
	if !preview {
		diagnostics.BodyOmitted = "non_error_response_not_copied"
		return diagnostics
	}
	if private {
		diagnostics.BodyOmitted = "credential_bearing_request"
		return diagnostics
	}
	media, _, e := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if e != nil || !(strings.HasPrefix(media, "text/") || media == "application/json" || media == "application/problem+json" || media == "application/xml" || media == "application/xhtml+xml") {
		diagnostics.BodyOmitted = "unsupported_content_type"
		return diagnostics
	}
	// Closing the HTTP body interrupts a slow error stream, without another request.
	timer := time.AfterFunc(diagnosticReadTimeout, func() { _ = response.Body.Close() })
	defer timer.Stop()
	raw, e := io.ReadAll(io.LimitReader(response.Body, diagnosticBodyLimit+1))
	if e != nil {
		diagnostics.ReadError = diagnosticText(e.Error(), 512)
	}
	diagnostics.BodyTruncated = len(raw) > diagnosticBodyLimit || e != nil
	if len(raw) > diagnosticBodyLimit {
		raw = raw[:diagnosticBodyLimit]
	}
	sanitized := diagnosticText(string(raw), diagnosticBodyLimit*8)
	if len(sanitized) > diagnosticBodyLimit {
		diagnostics.BodyTruncated = true
	}
	diagnostics.BodyPreview = boundedText(sanitized, diagnosticBodyLimit)
	return diagnostics
}

func logPullResult(ctx context.Context, provider Provider, result PullResult, err error) {
	level := slog.LevelInfo
	if err != nil {
		level = slog.LevelError
	}
	fields := []any{"event", "ingestion.pull", "trigger", ingestionTrigger(ctx), "provider", provider.Name, "family", result.Family, "run_id", result.RunID, "attempted", result.RunID > 0, "outcome", result.Outcome, "reason", result.Reason, "blocked_by", result.BlockedBy, "http_status", result.HTTPStatus, "duration_ms", result.DurationMS, "records", result.Records, "halted", result.Halted, "next_eligible", result.NextEligible, "retry_after", result.RetryAfter, "source_url", diagnosticURL(provider.URL), "diagnostics_available", result.DiagnosticCaptured}
	if err != nil {
		fields = append(fields, "error", diagnosticText(err.Error(), 2048))
	}
	if result.Message != "" {
		fields = append(fields, "message", diagnosticText(result.Message, 1024))
	}
	ingestionLogger(ctx).Log(ctx, level, "Ingestion pull completed", fields...)
}

func inferPullReason(result PullResult, err error) string {
	if result.Reason != "" {
		return result.Reason
	}
	if err != nil {
		if result.HTTPStatus != 0 {
			return "response_error"
		}
		return "internal_error"
	}
	return result.Outcome
}
