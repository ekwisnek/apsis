package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// GCAT DDate ends a phase. Only documented terminal status codes qualify;
// docking, explosions, orbit loss, escape and renaming are not reentry reports.
func lifecycleEvent(kind string, fields map[string]string) string {
	if center := fields["central_body"]; center != "" && center != "Earth" && center != "EA" {
		return ""
	}
	if kind == "satcat" {
		if fields["decay_date"] != "" {
			return "Reported decay"
		}
		if fields["operational_status"] == "Decayed" {
			return "Reported decayed status"
		}
		return ""
	}
	switch fields["gcat_status"] {
	case "R":
		return "Reported natural reentry"
	case "D":
		return "Reported active deorbit"
	case "L":
		return "Reported landing"
	case "LF":
		return "Reported failed landing"
	case "AR", "AR IN":
		return "Reported attached reentry"
	case "AL", "AL IN":
		return "Reported attached landing"
	}
	return ""
}
func lifecycleFacts(kind string, fields, raw map[string]string) {
	if kind == "gcat" {
		for field, column := range map[string]string{"phase_end_date": "DDate", "central_body": "Primary", "gcat_status": "Status"} {
			if v := available(raw[column]); v != "" {
				fields[field] = v
			}
		}
	} else if kind == "satcat" {
		if v := available(raw["ORBIT_CENTER"]); v != "" {
			fields["central_body"] = v
		}
	}
	if event := lifecycleEvent(kind, fields); event != "" {
		date := fields["decay_date"]
		if kind == "gcat" {
			date = fields["phase_end_date"]
		}
		fields["lifecycle_event"], fields["lifecycle_date"], fields["lifecycle_day"] = event, date, lifecycleDay(kind, date)
	}
}

var gcatEventDay = regexp.MustCompile(`^\d{4} [A-Z][a-z]{2} \d{1,2}(?: (?:\d{4}(?::\d{2}(?:\.\d+)?)?))?$`)

// Only unqualified exact calendar days/times are placed in a date range. Vague,
// scheduled (s), approximate (?) and unsupported date forms remain literal.
func lifecycleDay(kind, value string) string {
	value = strings.Join(strings.Fields(value), " ")
	if kind == "satcat" {
		if t, e := time.Parse("2006-01-02", value); e == nil {
			return t.Format("2006-01-02")
		}
		if t, e := time.Parse(time.RFC3339Nano, value); e == nil {
			return t.UTC().Format("2006-01-02")
		}
		return ""
	}
	if !gcatEventDay.MatchString(value) {
		return ""
	}
	for _, layout := range []string{"2006 Jan 2", "2006 Jan 2 1504", "2006 Jan 2 1504:05", "2006 Jan 2 1504:05.999999999"} {
		if t, e := time.Parse(layout, value); e == nil {
			return t.Format("2006-01-02")
		}
	}
	return ""
}

func lifecycleInstant(kind, value string) string {
	value = strings.Join(strings.Fields(value), " ")
	if kind == "satcat" {
		if t, e := time.Parse(time.RFC3339Nano, value); e == nil {
			return t.UTC().Format(time.RFC3339Nano)
		}
		return ""
	}
	if !gcatEventDay.MatchString(value) {
		return ""
	}
	for _, layout := range []string{"2006 Jan 2 1504", "2006 Jan 2 1504:05", "2006 Jan 2 1504:05.999999999"} {
		if t, e := time.Parse(layout, value); e == nil {
			return t.Format(time.RFC3339Nano)
		}
	}
	return ""
}

type LifecycleReport struct {
	PredictionIssuedAt string    `json:"prediction_issued_at,omitempty"`
	PredictionWindow   *int64    `json:"prediction_window_minutes,omitempty"`
	DateTime           string    `json:"date_time"`
	ObservationID      int64     `json:"observation_id"`
	NORAD              *int64    `json:"norad_id"`
	TargetID           *int64    `json:"target_id"`
	Name               string    `json:"name"`
	Designator         string    `json:"designator"`
	Kind               string    `json:"source_kind"`
	Source             string    `json:"source"`
	RecordKey          string    `json:"record_key"`
	SHA256             string    `json:"sha256"`
	ObservedAt         time.Time `json:"observed_at"`
	SourceURL          string    `json:"source_url"`
	Event              string    `json:"event"`
	DateText           string    `json:"date_text"`
	DateDay            string    `json:"date_day"`
	Status             string    `json:"reported_status"`
	Center             string    `json:"central_body"`
	Association        string    `json:"association"`
	Reason             string    `json:"reason"`
}

// LifecycleSources derives a compact evidence set from retained enrichment only.
// Its hash describes the normalized result; every report carries its raw source
// snapshot hash. The streaming visitor bounds response memory at 10,000 reports.
func LifecycleSources(ctx context.Context, db *pgxpool.Pool, from, to string) ([]map[string]any, error) {
	predictions, predictionTotal, err := spaceTrackPredictions(ctx, db, from, to, 200)
	if err != nil {
		return nil, err
	}
	reports := []LifecycleReport{}
	total := 0
	_, err = enrichment(ctx, db, 0, false, true, func(o *EnrichmentObservation) bool {
		event := lifecycleEvent(o.Kind, o.Fields)
		center := o.Fields["central_body"]
		if event == "" || (center != "" && center != "Earth" && center != "EA") {
			return false
		}
		date := o.Fields["decay_date"]
		status := o.Fields["operational_status"]
		if o.Kind == "gcat" {
			date = o.Fields["phase_end_date"]
			status = o.Fields["gcat_status"]
		}
		day := lifecycleDay(o.Kind, date)
		if day != "" && (from != "" && day < from || to != "" && day > to) && o.Status != "matched" {
			return false
		}
		total++
		if len(reports)+len(predictions) >= 10000 {
			return false
		}
		var target *int64
		if o.Status == "matched" && len(o.Candidates) == 1 {
			id := o.Candidates[0]
			target = &id
		}
		reports = append(reports, LifecycleReport{ObservationID: o.ID, NORAD: o.NORAD, TargetID: target, Name: o.Fields["name"], Designator: o.Designator, Kind: o.Kind, Source: o.Source, RecordKey: o.RecordKey, SHA256: o.SHA256, ObservedAt: o.ObservedAt, SourceURL: o.SourceURL, Event: event, DateText: date, DateDay: day, DateTime: lifecycleInstant(o.Kind, date), Status: status, Center: center, Association: o.Status, Reason: o.Reason})
		return false
	})
	if err != nil {
		return nil, err
	}
	reports = append(reports, predictions...)
	total += predictionTotal
	source := "Apsis retained SATCAT/GCAT evidence"
	if predictionTotal > 0 {
		source += " and " + spaceTrackAttribution
	}
	raw, err := json.Marshal(reports)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	return []map[string]any{{"kind": "lifecycle", "feed_kind": "lifecycle", "source": source, "source_url": "/api/lifecycle", "filename": "retained-lifecycle.json", "sha256": hex.EncodeToString(sum[:]), "observed_at": time.Now().UTC(), "record_count": total, "returned_count": len(reports), "truncated": total > len(reports), "data": reports}}, nil
}
