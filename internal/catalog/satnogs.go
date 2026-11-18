package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const SatNOGSLicenseURL = "https://creativecommons.org/licenses/by-sa/4.0/"

type DataAttribution struct {
	Title      string `json:"title"`
	Creator    string `json:"creator"`
	SourceURL  string `json:"source_url"`
	LicenseID  string `json:"license_id"`
	LicenseURL string `json:"license_url"`
	Changes    string `json:"changes"`
	Notice     string `json:"notice"`
}

func SatNOGSAttribution() DataAttribution {
	return DataAttribution{"SatNOGS DB", "SatNOGS contributors / Libre Space Foundation", "https://db.satnogs.org/", "CC-BY-SA-4.0", SatNOGSLicenseURL, "Apsis selects fields, normalizes numbers and timestamps, and associates records by exact identifiers. Original records and citations are retained.", "Adapted SatNOGS dataset: CC BY-SA 4.0. Provided as-is, without warranties; no endorsement by the source is implied."}
}
func isSatNOGS(kind string) bool {
	return kind == "satnogs-satellites" || kind == "satnogs-transmitters"
}

var satNOGSID = regexp.MustCompile(`^[A-Z]{4}(?:-[0-9]{4}){4}$`)
var transmitterID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{15,63}$`)

// Read only public catalog metadata, never telemetry, observations or imagery.
func readSatNOGS(r io.Reader, kind string, visit func(map[string]any) error) error {
	d := json.NewDecoder(r)
	d.UseNumber()
	var rows []map[string]any
	if e := d.Decode(&rows); e != nil {
		return fmt.Errorf("SatNOGS requires a complete JSON array (pagination is not followed): %w", e)
	}
	if e := d.Decode(new(any)); e != io.EOF {
		return fmt.Errorf("unexpected trailing SatNOGS data")
	}
	if rows == nil || len(rows) > 100000 {
		return fmt.Errorf("SatNOGS snapshot must be an array of at most 100,000 records")
	}
	keys := map[string]bool{}
	for _, raw := range rows {
		if raw == nil {
			return fmt.Errorf("null SatNOGS record")
		}
		row := map[string]any{"attribution": SatNOGSAttribution(), "original": raw}
		for key, value := range raw {
			if len(key) > 200 {
				return fmt.Errorf("oversized SatNOGS field name")
			}
			if text, ok := value.(string); ok && len(text) > 20000 {
				return fmt.Errorf("oversized SatNOGS text field")
			}
		}
		for _, key := range []string{"norad_cat_id", "norad_follow_id"} {
			value := raw[key]
			if value == nil {
				row[key] = nil
				continue
			}
			number, e := numeric(fmt.Sprint(value), 0, 999999999)
			if e != nil || math.Trunc(number) != number {
				return fmt.Errorf("invalid SatNOGS %s", key)
			}
			if number == 0 {
				row[key] = nil
			} else {
				row[key] = number
			}
		}
		id, ok := raw["sat_id"].(string)
		if raw["sat_id"] != nil && (!ok || !satNOGSID.MatchString(id)) {
			return fmt.Errorf("invalid SatNOGS satellite identifier")
		}
		if kind == "satnogs-satellites" && !satNOGSID.MatchString(id) {
			return fmt.Errorf("missing SatNOGS satellite identifier")
		}
		row["sat_id"] = id
		key := id
		fields := []string{"name", "names", "status", "operator", "countries", "website", "citation", "reception_status"}
		if kind == "satnogs-transmitters" {
			key, ok = raw["uuid"].(string)
			if !ok || !transmitterID.MatchString(key) {
				return fmt.Errorf("invalid SatNOGS transmitter identifier")
			}
			row["uuid"] = key
			fields = []string{"description", "status", "type", "mode", "uplink_mode", "service", "citation", "iaru_coordination", "iaru_coordination_url"}
			for _, field := range []string{"uplink_low", "uplink_high", "downlink_low", "downlink_high", "baud"} {
				value := raw[field]
				if value == nil {
					row[field] = nil
					continue
				}
				max := 40000000000.0
				if field == "baud" {
					max = 1e12
				}
				number, e := numeric(fmt.Sprint(value), 0, max)
				if e != nil {
					return fmt.Errorf("invalid SatNOGS %s", field)
				}
				row[field] = number
			}
			for _, prefix := range []string{"uplink", "downlink"} {
				a, aok := row[prefix+"_low"].(float64)
				b, bok := row[prefix+"_high"].(float64)
				if aok && bok && a > b {
					return fmt.Errorf("reversed SatNOGS frequency range")
				}
			}
			for _, field := range []string{"alive", "invert", "unconfirmed", "frequency_violation"} {
				if value, exists := raw[field]; exists && value != nil {
					if _, ok := value.(bool); !ok {
						return fmt.Errorf("invalid SatNOGS %s", field)
					}
					row[field] = value
				}
			}
		}
		if keys[key] {
			return fmt.Errorf("duplicate SatNOGS record identifier")
		}
		keys[key] = true
		row["record_id"] = key
		for _, field := range fields {
			if value := raw[field]; value != nil {
				if _, ok := value.(string); !ok {
					return fmt.Errorf("invalid SatNOGS %s text", field)
				}
				row[field] = value
			}
		}
		for _, field := range []string{"updated", "launched", "deployed", "decayed"} {
			if value := raw[field]; value != nil && value != "" {
				text, ok := value.(string)
				if !ok {
					return fmt.Errorf("invalid SatNOGS %s time", field)
				}
				t, e := parseAnalysisTime(text)
				if e != nil {
					return e
				}
				row[field] = t.UTC().Format(time.RFC3339Nano)
			}
		}
		if e := visit(row); e != nil {
			return e
		}
	}
	return nil
}

// SatNOGSObject distributes a source-specific CC BY-SA dataset. It neither
// contributes facts to GP/filter fusion nor inherits identity from follow IDs.
func SatNOGSObject(ctx context.Context, db *pgxpool.Pool, object int64) (map[string]any, error) {
	rows, e := db.Query(ctx, `WITH latest AS (
 SELECT DISTINCT ON(kind,source) id,kind,source,filename,sha256,observed_at,imported_at,record_count
 FROM enrichment_imports WHERE kind IN ('satnogs-satellites','satnogs-transmitters') ORDER BY kind,source,observed_at DESC,imported_at DESC,id DESC)
 SELECT i.kind,i.source,i.filename,i.sha256,i.observed_at,i.imported_at,r.data,coalesce(p.source_url,'')
 FROM latest i JOIN satnogs_records r ON r.import_id=i.id
 LEFT JOIN LATERAL(SELECT source_url FROM pull_runs WHERE import_id=i.id AND outcome IN ('imported','unchanged','revalidated') ORDER BY id DESC LIMIT 1)p ON true
 WHERE r.data->>'norad_cat_id'=$1 ORDER BY i.kind,i.source,r.data->>'record_id' LIMIT 1001`, fmt.Sprint(object))
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	satellites := []map[string]any{}
	transmitters := []map[string]any{}
	truncated := false
	count := 0
	for rows.Next() {
		if count == 1000 {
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
		var record map[string]any
		if e = json.Unmarshal(raw, &record); e != nil {
			return nil, e
		}
		record["provenance"] = map[string]any{"kind": kind, "source": source, "filename": filename, "sha256": hash, "observed_at": observed, "imported_at": imported, "source_url": url}
		record["association"] = "Exact source NORAD catalog ID"
		if kind == "satnogs-satellites" {
			satellites = append(satellites, record)
		} else {
			transmitters = append(transmitters, record)
		}
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	ids := map[string]bool{}
	for _, r := range satellites {
		ids[fmt.Sprint(r["sat_id"])] = true
	}
	conflicts := 0
	for _, r := range transmitters {
		if id, ok := r["sat_id"].(string); ok && id != "" && len(ids) > 0 && !ids[id] {
			r["association"] = "Conflicting SatNOGS satellite identifier; not confirmed"
			conflicts++
		}
	}
	notices := []string{"Source-reported catalog metadata, not live reception or operational verification.", "NORAD follow IDs are propagation references and are never used for identity matching.", "Latest retained snapshot per source is shown. Missing records do not establish spacecraft or transmitter loss; older snapshots remain retained."}
	if len(ids) > 1 {
		notices = append(notices, "Multiple SatNOGS satellite identifiers report this NORAD ID; source records remain separate.")
	}
	if conflicts > 0 {
		notices = append(notices, "Some transmitter satellite identifiers conflict with retained satellite records; they are not confirmed associations.")
	}
	return map[string]any{"format": "apsis-satnogs-object", "version": 1, "norad_id": object, "attribution": SatNOGSAttribution(), "satellites": satellites, "transmitters": transmitters, "identity_conflicts": conflicts, "truncated": truncated, "notices": notices}, nil
}

func satNOGSURL(kind string) string {
	if kind == "satnogs-satellites" {
		return "https://db.satnogs.org/api/satellites/"
	}
	return "https://db.satnogs.org/api/transmitters/"
}

func satNOGSProvider(name string) bool { return isSatNOGS(name) }
