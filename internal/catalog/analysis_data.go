package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func analysisKind(kind string) bool {
	return kind == issOEMKind || kind == spaceTrackTIPKind || isSatNOGS(kind) || kind == "gfz-kp" || kind == "noaa-alerts" || kind == "supgp" || kind == "ll2" || kind == "socrates" || kind == "noaa-kp" || kind == "noaa-f107" || kind == "cdm"
}
func parseAnalysisTime(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	if len(value) > 10 && value[10] == ' ' {
		value = value[:10] + "T" + value[11:]
	}
	if !strings.HasSuffix(value, "Z") && !strings.Contains(value, "+") && !(len(value) >= 6 && value[len(value)-6] == '-' && value[len(value)-3] == ':') {
		value += "Z"
	}
	return time.Parse(time.RFC3339Nano, value)
}
func numeric(value string, min, max float64) (float64, error) {
	v, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < min || v > max {
		return 0, fmt.Errorf("invalid numeric value %q", value)
	}
	return v, nil
}
func readAnalysis(r io.Reader, kind string, visit func(map[string]any) error) error {
	count := 0
	emit := func(row map[string]any) error {
		count++
		if count > 1_000_000 {
			return fmt.Errorf("analysis snapshot exceeds one million rows")
		}
		return visit(row)
	}
	if isSatNOGS(kind) {
		return readSatNOGS(r, kind, emit)
	}
	if kind == "noaa-kp" {
		return readNOAAKp(r, emit)
	}
	if kind == "gfz-kp" {
		return readGFZ(r, emit)
	}
	if kind == "noaa-alerts" {
		return readNOAAAlerts(r, emit)
	}
	if kind == "supgp" {
		return readSupGP(r, emit)
	}
	if kind == issOEMKind {
		return readISSOEM(r, emit)
	}
	if kind == spaceTrackTIPKind {
		return readSpaceTrackTIP(r, emit)
	}
	if kind == "ll2" {
		return readLaunches(r, emit)
	}
	if kind == "socrates" {
		reader := csv.NewReader(r)
		reader.FieldsPerRecord = -1
		headers, err := reader.Read()
		if err != nil {
			return err
		}
		index := map[string]int{}
		for i, h := range headers {
			index[strings.TrimPrefix(strings.TrimSpace(h), "\ufeff")] = i
		}
		for _, key := range []string{"NORAD_CAT_ID_1", "NORAD_CAT_ID_2", "TCA", "TCA_RANGE", "TCA_RELATIVE_SPEED"} {
			if _, ok := index[key]; !ok {
				return fmt.Errorf("SOCRATES header missing %s", key)
			}
		}
		for {
			values, err := reader.Read()
			if err == io.EOF {
				break
			}
			if err != nil {
				return err
			}
			if len(values) != len(headers) {
				return fmt.Errorf("invalid SOCRATES row width")
			}
			get := func(key string) string {
				if i, ok := index[key]; ok {
					return values[i]
				}
				return ""
			}
			a, err := strconv.ParseInt(strings.TrimSpace(get("NORAD_CAT_ID_1")), 10, 64)
			if err != nil || a < 1 {
				return fmt.Errorf("invalid first NORAD ID")
			}
			b, err := strconv.ParseInt(strings.TrimSpace(get("NORAD_CAT_ID_2")), 10, 64)
			if err != nil || b < 1 || a == b {
				return fmt.Errorf("invalid second NORAD ID")
			}
			tca, err := parseAnalysisTime(get("TCA"))
			if err != nil {
				return err
			}
			distance, err := numeric(get("TCA_RANGE"), 0, 1e6)
			if err != nil {
				return err
			}
			speed, err := numeric(get("TCA_RELATIVE_SPEED"), 0, 100)
			if err != nil {
				return err
			}
			row := map[string]any{"primary_id": a, "secondary_id": b, "tca": tca.UTC().Format(time.RFC3339Nano), "miss_distance_km": distance, "relative_speed_km_s": speed, "primary_name": get("OBJECT_NAME_1"), "secondary_name": get("OBJECT_NAME_2"), "probability_kind": "maximum-model", "method": "CelesTrak SOCRATES Plus; published GP screening, not covariance-based operator Pc"}
			if value := get("MAX_PROB"); strings.TrimSpace(value) != "" {
				p, err := numeric(value, 0, 1)
				if err != nil {
					return err
				}
				row["maximum_probability"] = p
			}
			for key, target := range map[string]string{"DSE_1": "primary_element_age_days", "DSE_2": "secondary_element_age_days"} {
				if value := get(key); strings.TrimSpace(value) != "" {
					age, err := numeric(value, -1e6, 1e6)
					if err != nil {
						return err
					}
					row[target] = age
				}
			}
			if err = emit(row); err != nil {
				return err
			}
		}
	} else if kind == "noaa-kp" || kind == "noaa-f107" {
		var rows []map[string]json.RawMessage
		decoder := json.NewDecoder(r)
		if err := decoder.Decode(&rows); err != nil {
			return err
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			return fmt.Errorf("unexpected trailing source data")
		}
		for _, raw := range rows {
			var tag string
			if err := json.Unmarshal(raw["time_tag"], &tag); err != nil {
				return err
			}
			t, err := parseAnalysisTime(tag)
			if err != nil {
				return err
			}
			key, field, max := "Kp", "kp", 9.0
			if kind == "noaa-f107" {
				key, field, max = "flux", "f107_sfu", 1000
			}
			var number json.Number
			if err = json.Unmarshal(raw[key], &number); err != nil {
				return err
			}
			v, err := numeric(string(number), 0, max)
			if err != nil {
				return err
			}
			row := map[string]any{"observed_at": t.UTC().Format(time.RFC3339Nano), field: v}
			if err = emit(row); err != nil {
				return err
			}
		}
	} else if kind == "cdm" {
		// A normalized public/operator report interchange. Native authenticated
		// Space-Track CDMs will be a separate adapter; never infer units or Pc.
		var rows []map[string]any
		decoder := json.NewDecoder(r)
		decoder.UseNumber()
		if err := decoder.Decode(&rows); err != nil {
			return err
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			return fmt.Errorf("unexpected trailing report data")
		}
		for _, row := range rows {
			a, ea := strconv.ParseInt(fmt.Sprint(row["primary_id"]), 10, 64)
			b, eb := strconv.ParseInt(fmt.Sprint(row["secondary_id"]), 10, 64)
			t, et := parseAnalysisTime(fmt.Sprint(row["tca"]))
			d, ed := numeric(fmt.Sprint(row["miss_distance_km"]), 0, 1e6)
			if ea != nil || eb != nil || et != nil || ed != nil || a < 1 || b < 1 || a == b {
				return fmt.Errorf("invalid normalized conjunction report")
			}
			row["primary_id"], row["secondary_id"], row["tca"], row["miss_distance_km"] = a, b, t.UTC().Format(time.RFC3339Nano), d
			for key, max := range map[string]float64{"collision_probability": 1, "maximum_probability": 1, "relative_speed_km_s": 100} {
				if value, ok := row[key]; ok {
					n, err := numeric(fmt.Sprint(value), 0, max)
					if err != nil {
						return err
					}
					row[key] = n
				}
			}
			if err := emit(row); err != nil {
				return err
			}
		}
	} else {
		return fmt.Errorf("unsupported analysis source %q", kind)
	}
	if count == 0 {
		return fmt.Errorf("analysis snapshot has no records")
	}
	return nil
}
func ImportAnalysis(ctx context.Context, db *pgxpool.Pool, path, kind, source string, observed time.Time) (ImportResult, error) {
	var result ImportResult
	if !analysisKind(kind) || strings.TrimSpace(source) == "" {
		return result, fmt.Errorf("invalid analysis import kind/source")
	}
	file, err := os.Open(path)
	if err != nil {
		return result, err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err = io.Copy(hash, file); err != nil {
		return result, err
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	if _, err = file.Seek(0, 0); err != nil {
		return result, err
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return result, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(72819302)"); err != nil {
		return result, err
	}
	err = tx.QueryRow(ctx, "SELECT id,record_count FROM enrichment_imports WHERE kind=$1 AND source=$2 AND sha256=$3", kind, source, digest).Scan(&result.ID, &result.Records)
	if err == nil {
		result.Duplicate = true
		return result, nil
	}
	if err != pgx.ErrNoRows {
		return result, err
	}
	if observed.IsZero() {
		observed = time.Now().UTC()
	}
	if err = tx.QueryRow(ctx, "INSERT INTO enrichment_imports(kind,source,filename,sha256,observed_at) VALUES($1,$2,$3,$4,$5) RETURNING id", kind, source, filepath.Base(path), digest, observed).Scan(&result.ID); err != nil {
		return result, err
	}
	err = readAnalysis(file, kind, func(data map[string]any) error {
		payload, err := json.Marshal(data)
		if err != nil {
			return err
		}
		if isSatNOGS(kind) {
			_, err = tx.Exec(ctx, "INSERT INTO satnogs_records(import_id,row_number,data) VALUES($1,$2,$3)", result.ID, result.Records+1, payload)
		} else {
			_, err = tx.Exec(ctx, "INSERT INTO analysis_rows(import_id,row_number,data) VALUES($1,$2,$3)", result.ID, result.Records+1, payload)
		}
		if err == nil {
			result.Records++
		}
		return err
	})
	if err != nil {
		return result, err
	}
	if _, err = tx.Exec(ctx, "UPDATE enrichment_imports SET record_count=$1 WHERE id=$2", result.Records, result.ID); err != nil {
		return result, err
	}
	return result, tx.Commit(ctx)
}

// AnalysisSources exposes retained normalized data. Requests never pull providers.
func AnalysisSources(ctx context.Context, db *pgxpool.Pool, category string, primary int64) ([]map[string]any, error) {
	if category == "weather" {
		from, to, _ := WeatherWindow("", "", time.Now())
		return WeatherSources(ctx, db, from, to)
	}
	rows, err := db.Query(ctx, `WITH latest AS (SELECT DISTINCT ON(kind,source) id,kind,source,filename,sha256,observed_at,imported_at,record_count FROM enrichment_imports WHERE ($1='weather' AND kind IN ('noaa-kp','noaa-f107')) OR ($1='conjunctions' AND kind IN ('socrates','cdm')) OR ($1='launch-events' AND kind='ll2') OR ($1='iss-oem' AND kind='iss-oem' AND source='nasa-jsc-iss-oem') ORDER BY kind,source,imported_at DESC,id DESC)
 SELECT i.id,i.kind,i.source,i.filename,i.sha256,i.observed_at,i.imported_at,coalesce(p.source_url,''),i.record_count,
 coalesce((SELECT jsonb_agg(x.data ORDER BY x.row_number) FROM (SELECT CASE WHEN i.kind='ll2' THEN r.data || coalesce((SELECT jsonb_build_object('previous_net',p.data->'net','previous_status',p.data->'status','previous_window_start',p.data->'window_start','previous_window_end',p.data->'window_end','previous_precision',p.data->'precision','previous_sha256',pi.sha256,'previous_source',pi.source,'previous_observed_at',pi.observed_at) FROM analysis_rows p JOIN enrichment_imports pi ON pi.id=p.import_id WHERE pi.kind='ll2' AND pi.id<i.id AND p.data ? 'id' AND p.data->>'id'=r.data->>'id' AND (p.data->'net',p.data->'status',p.data->'window_start',p.data->'window_end',p.data->'precision') IS DISTINCT FROM (r.data->'net',r.data->'status',r.data->'window_start',r.data->'window_end',r.data->'precision') ORDER BY pi.imported_at DESC,pi.id DESC LIMIT 1),'{}'::jsonb) ELSE r.data END AS data,r.row_number FROM analysis_rows r WHERE r.import_id=i.id AND ($2::bigint=0 OR $1 IN ('weather','launch-events') OR (r.data->>'primary_id')::bigint=$2 OR (r.data->>'secondary_id')::bigint=$2) ORDER BY r.row_number LIMIT CASE WHEN $1='iss-oem' THEN 20000 ELSE 10000 END) x),'[]') FROM latest i LEFT JOIN LATERAL(SELECT source_url FROM pull_runs WHERE import_id=i.id AND outcome IN ('imported','unchanged','revalidated') ORDER BY id DESC LIMIT 1)p ON true ORDER BY i.kind,i.source`, category, primary)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []map[string]any{}
	for rows.Next() {
		var id int64
		var kind, source, filename, hash, url string
		var observed, imported time.Time
		var total int
		var raw json.RawMessage
		if err = rows.Scan(&id, &kind, &source, &filename, &hash, &observed, &imported, &url, &total, &raw); err != nil {
			return nil, err
		}
		var data []json.RawMessage
		if err = json.Unmarshal(raw, &data); err != nil {
			return nil, err
		}
		result = append(result, map[string]any{"kind": category, "feed_kind": kind, "source": source, "source_url": url, "filename": filename, "sha256": hash, "observed_at": observed, "imported_at": imported, "record_count": total, "returned_count": len(data), "truncated": category != issOEMKind && len(data) == 10000, "data": data})
	}
	return result, rows.Err()
}
