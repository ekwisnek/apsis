package catalog

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Supplemental elements live in analysis_rows, never in the default GP catalog.
// Keep every supplied OMM field, including DATA_SOURCE, RMS and variant markers.
func readSupGP(r io.Reader, visit func(map[string]any) error) error {
	reader := bufio.NewReader(r)
	// Detect content, not filenames: archived HTTP payloads often end in .php.
	for {
		b, e := reader.Peek(1)
		if e != nil {
			return e
		}
		if !bytes.ContainsAny(b, " \t\r\n") {
			break
		}
		_, _ = reader.ReadByte()
	}
	b, _ := reader.Peek(1)
	if b[0] == '[' {
		return readSupGPJSON(reader, visit)
	}
	csvReader := csv.NewReader(reader)
	headers, e := csvReader.Read()
	if e != nil {
		return e
	}
	seen := map[string]bool{}
	for i, key := range headers {
		key = strings.TrimSpace(strings.TrimPrefix(key, "\ufeff"))
		if key == "" || seen[key] {
			return fmt.Errorf("empty or duplicate SupGP CSV header")
		}
		headers[i], seen[key] = key, true
	}
	if !seen["NORAD_CAT_ID"] || !seen["EPOCH"] {
		return fmt.Errorf("missing SupGP CSV identity/epoch headers")
	}
	rows := []map[string]any{}
	for {
		values, e := csvReader.Read()
		if e == io.EOF {
			break
		}
		if e != nil {
			return e
		}
		if len(rows) == 100000 {
			return fmt.Errorf("too many SupGP solutions")
		}
		row := map[string]any{}
		for i, value := range values {
			// Optional blank metadata is absent; required blank numbers still fail Normalize.
			if value != "" {
				row[headers[i]] = value
			}
		}
		rows = append(rows, row)
	}
	raw, e := json.Marshal(rows)
	if e != nil {
		return e
	}
	return readSupGPJSON(bytes.NewReader(raw), visit)
}

func readSupGPJSON(r io.Reader, visit func(map[string]any) error) error {
	decoder := json.NewDecoder(r)
	var rows []json.RawMessage
	if e := decoder.Decode(&rows); e != nil {
		return e
	}
	if e := decoder.Decode(new(any)); e != io.EOF {
		return fmt.Errorf("unexpected trailing SupGP data")
	}
	if len(rows) == 0 || len(rows) > 100000 {
		return fmt.Errorf("SupGP snapshot must contain 1–100,000 solutions")
	}
	for _, raw := range rows {
		normalized, _, _, e := Normalize(raw)
		if e != nil {
			return e
		}
		if ep, ok := normalized["EPHEMERIS_TYPE"].(float64); ok && ep != 0 && ep != 2 {
			return fmt.Errorf("unsupported supplemental ephemeris type")
		}
		for _, key := range []string{"VALID_FROM", "VALID_TO", "MANEUVER_TIME"} {
			if value, ok := normalized[key]; ok {
				v, ok := value.(string)
				if !ok {
					return fmt.Errorf("invalid %s", key)
				}
				t, e := parseAnalysisTime(v)
				if e != nil {
					return fmt.Errorf("invalid %s", key)
				}
				normalized[key] = t.UTC().Format(time.RFC3339Nano)
			}
		}
		if a, ok := normalized["VALID_FROM"].(string); ok {
			if b, ok := normalized["VALID_TO"].(string); ok {
				start, _ := time.Parse(time.RFC3339Nano, a)
				end, _ := time.Parse(time.RFC3339Nano, b)
				if start.After(end) {
					return fmt.Errorf("reversed SupGP validity interval")
				}
			}
		}
		if e = visit(normalized); e != nil {
			return e
		}
	}
	return nil
}

func SupGPSources(ctx context.Context, db *pgxpool.Pool, object int64) ([]map[string]any, error) {
	// Repeated identical solutions retain all observations in storage but appear
	// once in the selector, with their newest source observation. Revisions remain.
	rows, e := db.Query(ctx, `WITH distinct_solutions AS (
 SELECT DISTINCT ON(i.source,r.data) r.id,i.source,i.filename,i.sha256,i.observed_at,i.imported_at,r.data,i.id AS import_id
 FROM analysis_rows r JOIN enrichment_imports i ON i.id=r.import_id
 WHERE i.kind='supgp' AND r.data ? 'NORAD_CAT_ID' AND r.data->>'NORAD_CAT_ID'=$1
 ORDER BY i.source,r.data,i.imported_at DESC,i.id DESC,r.id DESC
 ) SELECT d.id,d.source,d.filename,d.sha256,d.observed_at,d.imported_at,d.data,coalesce(p.source_url,'')
 FROM distinct_solutions d LEFT JOIN LATERAL(SELECT source_url FROM pull_runs WHERE import_id=d.import_id AND outcome IN ('imported','unchanged','revalidated') ORDER BY id DESC LIMIT 1)p ON true
 ORDER BY d.imported_at DESC,d.id DESC LIMIT 201`, fmt.Sprint(object))
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	solutions := []map[string]any{}
	truncated := false
	for rows.Next() {
		if len(solutions) == 200 {
			truncated = true
			break
		}
		var id int64
		var source, filename, hash, url string
		var observed, imported time.Time
		var raw []byte
		if e = rows.Scan(&id, &source, &filename, &hash, &observed, &imported, &raw, &url); e != nil {
			return nil, e
		}
		normalized, _, _, err := Normalize(raw)
		if err != nil {
			return nil, err
		}
		canonical, _ := json.Marshal(normalized)
		digest := sha256.Sum256(canonical)
		solutions = append(solutions, map[string]any{"solution_id": id, "norad_id": object, "source": source, "filename": filename, "sha256": hash, "source_url": url, "observed_at": observed, "imported_at": imported, "element_sha256": hex.EncodeToString(digest[:]), "omm": normalized})
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	payload, _ := json.Marshal(solutions)
	digest := sha256.Sum256(payload)
	return []map[string]any{{"kind": "supgp", "feed_kind": "supgp", "source": "Retained supplemental orbital solutions", "source_url": "/api/supgp", "filename": "retained-supgp.json", "sha256": hex.EncodeToString(digest[:]), "observed_at": time.Now().UTC(), "truncated": truncated, "data": solutions}}, nil
}
