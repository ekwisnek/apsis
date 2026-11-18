package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Bounded daily queries avoid repeatedly downloading the entire GFZ archive.
func gfzHistoryURL(now time.Time) string {
	end := now.UTC().Truncate(24 * time.Hour)
	q := url.Values{"start": {end.AddDate(-1, 0, 0).Format(time.RFC3339)}, "end": {end.Add(-time.Second).Format(time.RFC3339)}, "index": {"Kp"}}
	return "https://kp.gfz.de/app/json/?" + q.Encode()
}

func decodeWeather(r io.Reader, value any) error {
	d := json.NewDecoder(r)
	if e := d.Decode(value); e != nil {
		return e
	}
	if e := d.Decode(new(any)); e != io.EOF {
		return fmt.Errorf("unexpected trailing weather data")
	}
	return nil
}

func readGFZ(r io.Reader, visit func(map[string]any) error) error {
	var data struct {
		Datetime []string        `json:"datetime"`
		Kp       []*float64      `json:"Kp"`
		Status   []string        `json:"status"`
		Metadata json.RawMessage `json:"metadata"`
	}
	if e := decodeWeather(r, &data); e != nil {
		return e
	}
	if len(data.Datetime) == 0 || len(data.Datetime) != len(data.Kp) || len(data.Status) != 0 && len(data.Status) != len(data.Kp) {
		return fmt.Errorf("invalid GFZ series dimensions")
	}
	for i, tag := range data.Datetime {
		t, e := parseAnalysisTime(tag)
		if e != nil {
			return e
		}
		// A missing value is a gap, never a zero Kp observation.
		if data.Kp[i] == nil || *data.Kp[i] == -1 {
			continue
		}
		v, e := numeric(fmt.Sprint(*data.Kp[i]), 0, 9)
		if e != nil {
			return e
		}
		status := "unknown"
		if len(data.Status) > 0 {
			status = data.Status[i]
			if status != "def" && status != "pre" {
				return fmt.Errorf("unknown GFZ quality status")
			}
		}
		row := map[string]any{"observed_at": t.UTC().Format(time.RFC3339Nano), "kp": v, "quality": status, "interval_seconds": 10800, "value_kind": "observation"}
		if len(data.Metadata) > 0 {
			row["provider_metadata"] = data.Metadata
		}
		if e = visit(row); e != nil {
			return e
		}
	}
	return nil
}

var bulletinTime = regexp.MustCompile(`(?m)^(Valid From|Valid To|Now Valid Until|Begin Time|Threshold Reached):\s*(\d{4} [A-Z][a-z]{2} \d{2} \d{4} UTC)\s*$`)
var bulletinCode = regexp.MustCompile(`(?m)^Space Weather Message Code:\s*([A-Z0-9]+)\s*$`)
var bulletinSerial = regexp.MustCompile(`(?m)^Serial Number:\s*(\d+)\s*$`)
var bulletinHeadline = regexp.MustCompile(`(?m)^((?:(?:EXTENDED|CONTINUED|CANCELLED|CANCELED) )?(?:WATCH|WARNING|ALERT|SUMMARY|CANCEL(?:LATION)?(?: (?:WATCH|WARNING|ALERT))?)):\s*([^\n]*)`)

func readNOAAAlerts(r io.Reader, visit func(map[string]any) error) error {
	var rows []struct {
		Product string `json:"product_id"`
		Issued  string `json:"issue_datetime"`
		Message string `json:"message"`
	}
	if e := decodeWeather(r, &rows); e != nil {
		return e
	}
	if rows == nil {
		return fmt.Errorf("NOAA bulletins must be an array")
	}
	// An empty NOAA bulletin list is valid; old retained bulletins remain evidence.
	for _, raw := range rows {
		t, e := parseAnalysisTime(raw.Issued)
		if e != nil {
			return e
		}
		if strings.TrimSpace(raw.Product) == "" || len(raw.Product) > 100 || strings.TrimSpace(raw.Message) == "" || len(raw.Message) > 20000 {
			return fmt.Errorf("invalid NOAA bulletin")
		}
		message := strings.ReplaceAll(raw.Message, "\r\n", "\n")
		row := map[string]any{"issued_at": t.UTC().Format(time.RFC3339Nano), "product_id": raw.Product, "message": raw.Message, "category": "Other", "headline": raw.Product, "value_kind": "bulletin"}
		if m := bulletinHeadline.FindStringSubmatch(message); m != nil {
			category := m[1]
			if strings.Contains(category, "CANCEL") {
				category = "Cancellation"
			} else if strings.Contains(category, "WARNING") {
				category = "Warning"
			} else if strings.Contains(category, "WATCH") {
				category = "Watch"
			} else if strings.Contains(category, "ALERT") {
				category = "Alert"
			} else {
				category = "Summary"
			}
			row["category"], row["headline"] = category, m[0]
		}
		if m := bulletinCode.FindStringSubmatch(message); m != nil {
			row["message_code"] = m[1]
		}
		if m := bulletinSerial.FindStringSubmatch(message); m != nil {
			row["serial_number"] = m[1]
		}
		for _, m := range bulletinTime.FindAllStringSubmatch(message, -1) {
			t, e := time.Parse("2006 Jan 02 1504 MST", m[2])
			if e != nil {
				return fmt.Errorf("invalid declared NOAA time: %w", e)
			}
			key := map[string]string{"Valid From": "valid_from", "Valid To": "valid_to", "Now Valid Until": "valid_to", "Begin Time": "begin_at", "Threshold Reached": "threshold_at"}[m[1]]
			row[key] = t.UTC().Format(time.RFC3339)
		}
		if a, ok := row["valid_from"].(string); ok {
			if b, ok := row["valid_to"].(string); ok && a > b {
				return fmt.Errorf("reversed NOAA validity")
			}
		}
		if e = visit(row); e != nil {
			return e
		}
	}
	return nil
}

// WeatherWindow is bounded independently of ingestion. Reads never fetch providers.
func WeatherWindow(from, to string, now time.Time) (time.Time, time.Time, error) {
	end := now.UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
	start := end.AddDate(-1, 0, 0)
	var e error
	if from != "" {
		start, e = time.Parse("2006-01-02", from)
		if e != nil {
			return start, end, fmt.Errorf("invalid weather From date")
		}
	}
	if to != "" {
		end, e = time.Parse("2006-01-02", to)
		if e != nil {
			return start, end, fmt.Errorf("invalid weather Through date")
		}
		end = end.Add(24 * time.Hour)
	}
	if !start.Before(end) || end.Sub(start) > 366*24*time.Hour {
		return start, end, fmt.Errorf("weather range must be ordered and at most 366 days")
	}
	return start, end, nil
}

func WeatherSources(ctx context.Context, db *pgxpool.Pool, from, to time.Time) ([]map[string]any, error) {
	rows, e := db.Query(ctx, `WITH revisions AS (
 SELECT DISTINCT ON(i.kind,i.source,coalesce(r.data->>'observed_at',r.data->>'issued_at'),coalesce(r.data->>'product_id',''))
 i.kind,i.source,i.filename,i.sha256,i.observed_at,i.imported_at,i.id,r.data,
 coalesce(r.data->>'observed_at',r.data->>'issued_at') AS event_time
 FROM analysis_rows r JOIN enrichment_imports i ON i.id=r.import_id
 WHERE i.kind IN ('noaa-kp','noaa-f107','gfz-kp','noaa-alerts') AND
 (i.kind='noaa-alerts' OR ((r.data->>'observed_at')::timestamptz >= $1::timestamptz-interval '24 hours' AND
 (r.data->>'observed_at')::timestamptz < $2::timestamptz+interval '24 hours'))
 ORDER BY i.kind,i.source,coalesce(r.data->>'observed_at',r.data->>'issued_at'),coalesce(r.data->>'product_id',''),i.imported_at DESC,i.id DESC,r.id DESC)
 SELECT d.kind,d.source,d.filename,d.sha256,d.observed_at,d.imported_at,d.data,coalesce(p.source_url,'')
 FROM revisions d LEFT JOIN LATERAL(SELECT source_url FROM pull_runs WHERE import_id=d.id AND outcome IN ('imported','unchanged','revalidated') ORDER BY id DESC LIMIT 1)p ON true
 WHERE (d.event_time::timestamptz >= $1::timestamptz-interval '24 hours' AND d.event_time::timestamptz < $2::timestamptz+interval '24 hours')
 OR (d.data->>'valid_from')::timestamptz < $2 AND (d.data->>'valid_to')::timestamptz >= $1
 ORDER BY d.event_time DESC,d.kind,d.source,coalesce(d.data->>'product_id','') LIMIT 10001`, from, to)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	result := []map[string]any{}
	groups := map[string]int{}
	count := 0
	truncated := false
	for rows.Next() {
		if count == 10000 {
			truncated = true
			break
		}
		count++
		var kind, source, filename, hash, url string
		var observed, imported time.Time
		var raw []byte
		if e = rows.Scan(&kind, &source, &filename, &hash, &observed, &imported, &raw, &url); e != nil {
			return nil, e
		}
		var data map[string]any
		if e = json.Unmarshal(raw, &data); e != nil {
			return nil, e
		}
		data["snapshot_sha256"], data["snapshot_observed_at"], data["snapshot_imported_at"], data["source_url"] = hash, observed, imported, url
		key := kind + "\x00" + source
		index, ok := groups[key]
		if !ok {
			index = len(result)
			groups[key] = index
			result = append(result, map[string]any{"kind": "weather", "feed_kind": kind, "source": source, "source_url": "/api/ssa-data?kind=weather", "filename": "retained-" + kind + ".json", "data": []map[string]any{}, "range_from": from, "range_to": to})
		}
		result[index]["data"] = append(result[index]["data"].([]map[string]any), data)
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	for _, group := range result {
		raw, _ := json.Marshal(group["data"])
		hash := sha256.Sum256(raw)
		group["sha256"], group["truncated"], group["returned_count"] = hex.EncodeToString(hash[:]), truncated, len(group["data"].([]map[string]any))
	}
	return result, nil
}

// NOAA publishes a header-first JSON table; accept the older object form for
// archived snapshots as well. All values remain provider-reported observations.
func readNOAAKp(r io.Reader, visit func(map[string]any) error) error {
	var rows []json.RawMessage
	if e := decodeWeather(r, &rows); e != nil {
		return e
	}
	if len(rows) == 0 {
		return fmt.Errorf("empty NOAA Kp feed")
	}
	var header []string
	if e := json.Unmarshal(rows[0], &header); e == nil {
		indices := map[string]int{}
		for i, key := range header {
			if _, exists := indices[key]; exists {
				return fmt.Errorf("duplicate NOAA Kp header")
			}
			indices[key] = i
		}
		ti, ok := indices["time_tag"]
		if !ok {
			return fmt.Errorf("missing NOAA Kp time header")
		}
		ki, ok := indices["Kp"]
		if !ok {
			return fmt.Errorf("missing NOAA Kp value header")
		}
		if len(rows) < 2 {
			return fmt.Errorf("empty NOAA Kp table")
		}
		for _, raw := range rows[1:] {
			var cells []string
			if e := json.Unmarshal(raw, &cells); e != nil {
				return e
			}
			if len(cells) != len(header) {
				return fmt.Errorf("invalid NOAA Kp row width")
			}
			if e := emitNOAAKp(cells[ti], cells[ki], visit); e != nil {
				return e
			}
		}
	} else {
		for _, raw := range rows {
			var row struct {
				Time string      `json:"time_tag"`
				Kp   json.Number `json:"Kp"`
			}
			if e := json.Unmarshal(raw, &row); e != nil {
				return e
			}
			if e := emitNOAAKp(row.Time, string(row.Kp), visit); e != nil {
				return e
			}
		}
	}
	return nil
}
func emitNOAAKp(tag, value string, visit func(map[string]any) error) error {
	t, e := parseAnalysisTime(tag)
	if e != nil {
		return e
	}
	v, e := numeric(value, 0, 9)
	if e != nil {
		return e
	}
	return visit(map[string]any{"observed_at": t.UTC().Format(time.RFC3339Nano), "kp": v, "quality": "reported", "interval_seconds": 10800, "value_kind": "observation"})
}
