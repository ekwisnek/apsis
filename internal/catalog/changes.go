package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Change struct {
	Kind           string          `json:"kind"`
	ObjectID       *int64          `json:"object_id"`
	Source         string          `json:"source"`
	ImportedAt     time.Time       `json:"imported_at"`
	SHA256         string          `json:"sha256"`
	PreviousSHA256 string          `json:"previous_sha256"`
	Before         json.RawMessage `json:"before"`
	After          json.RawMessage `json:"after"`
}
type SnapshotReference struct {
	Kind       string    `json:"kind"`
	Source     string    `json:"source"`
	SHA256     string    `json:"sha256"`
	ImportedAt time.Time `json:"imported_at"`
}
type Digest struct {
	Snapshots []SnapshotReference `json:"snapshots"`
	Since     time.Time           `json:"since"`
	Until     time.Time           `json:"until"`
	Total     int                 `json:"total"`
	Baselines int                 `json:"baselines"`
	Changes   []Change            `json:"changes"`
}

// Changes compares source snapshots by ingestion order, never orbital epoch.
// Initial imports establish baselines. An absent record is only absent from
// that source snapshot; it does not imply that an object has decayed.
func Changes(ctx context.Context, db *pgxpool.Pool, since, until time.Time) (Digest, error) {
	result := Digest{Since: since, Until: until, Changes: []Change{}}
	// Normalize both families to snapshot/key/fields. Enrichment comparisons use
	// explicit catalog IDs only; uncertain identity matches are not promoted.
	query := `WITH snapshots AS (
 SELECT 'omm' AS family,id,source,imported_at,sha256 FROM imports WHERE NOT historical AND imported_at<=$2
 UNION ALL SELECT kind,id,source,imported_at,sha256 FROM enrichment_imports WHERE kind IN ('satcat','gcat') AND imported_at<=$2
 ), ordered AS (
 SELECT *,lag(id) OVER(PARTITION BY family,source ORDER BY imported_at,id) previous_id,
 lag(sha256) OVER(PARTITION BY family,source ORDER BY imported_at,id) previous_sha FROM snapshots
 ), recent AS (SELECT * FROM ordered WHERE imported_at>$1),
 needed AS (SELECT family,id FROM recent UNION SELECT family,previous_id FROM recent WHERE previous_id IS NOT NULL),
 records AS (
 SELECT 'omm' AS family,ie.import_id,e.norad_id, e.norad_id::text AS key,e.payload AS fields,true eligible FROM import_elements ie JOIN needed n ON n.family='omm' AND n.id=ie.import_id JOIN elements e ON e.id=ie.element_id
 UNION ALL SELECT i.kind,r.import_id,r.norad_id,r.record_key,r.fields,(r.norad_id IS NOT NULL AND r.caution='') eligible FROM enrichment_rows r JOIN enrichment_imports i ON i.id=r.import_id JOIN needed n ON n.family=i.kind AND n.id=r.import_id WHERE i.kind IN ('satcat','gcat')
 ), events AS (
 SELECT CASE WHEN s.previous_id IS NULL THEN 'baseline' WHEN a.fields IS NULL THEN 'absent' WHEN b.fields IS NULL THEN 'added' WHEN s.family='omm' THEN 'elements' ELSE 'metadata' END AS kind,
 coalesce(a.norad_id,b.norad_id) object_id,s.family||' · '||s.source source,s.imported_at,s.sha256,coalesce(s.previous_sha,'') previous_sha,b.fields AS before,a.fields AS after
 FROM recent s LEFT JOIN LATERAL (
 SELECT a.norad_id,a.key,a.fields,a.eligible FROM records a WHERE a.family=s.family AND a.import_id=s.id
 ) a ON s.previous_id IS NOT NULL
 LEFT JOIN records b ON b.family=s.family AND b.import_id=s.previous_id AND b.key=a.key
 WHERE s.previous_id IS NULL OR (a.eligible AND (b.key IS NULL OR b.eligible) AND (b.fields IS NULL OR a.fields IS DISTINCT FROM b.fields))
 UNION ALL
 SELECT 'absent',b.norad_id,s.family||' · '||s.source,s.imported_at,s.sha256,coalesce(s.previous_sha,''),b.fields,NULL::jsonb
 FROM recent s JOIN records b ON b.family=s.family AND b.import_id=s.previous_id
 WHERE b.eligible AND NOT EXISTS (SELECT 1 FROM records a WHERE a.family=s.family AND a.import_id=s.id AND a.key=b.key)
 ), counted AS (SELECT *,count(*) FILTER(WHERE kind<>'baseline') OVER() total,count(*) FILTER(WHERE kind='baseline') OVER() baselines FROM events)
 SELECT coalesce(max(total),0),coalesce(max(baselines),0),
 coalesce((SELECT jsonb_agg(entry) FROM (SELECT kind,object_id,source,imported_at,sha256,previous_sha AS previous_sha256,before,after FROM counted ORDER BY imported_at DESC,source,object_id NULLS FIRST LIMIT 200) entry),'[]'::jsonb),
 coalesce((SELECT jsonb_agg(jsonb_build_object('kind',s.family,'source',s.source,'sha256',s.sha256,'imported_at',s.imported_at) ORDER BY s.imported_at,s.family,s.source) FROM snapshots s JOIN needed n ON n.family=s.family AND n.id=s.id),'[]'::jsonb)
 FROM counted`
	var changes, snapshots []byte
	err := db.QueryRow(ctx, query, since, until).Scan(&result.Total, &result.Baselines, &changes, &snapshots)
	if err != nil {
		return result, fmt.Errorf("change digest: %w", err)
	}
	if err = json.Unmarshal(changes, &result.Changes); err != nil {
		return result, err
	}
	if err = json.Unmarshal(snapshots, &result.Snapshots); err != nil {
		return result, err
	}
	return result, nil
}
