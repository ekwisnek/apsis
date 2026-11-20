package catalog

import (
	"context"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Filter facets use confirmed source associations, including explicit human
// decisions. Conflicting facts remain sets rather than picking one source.
func FacetIndex(ctx context.Context, db *pgxpool.Pool) (map[int64]map[string][]string, error) {
	rows, err := db.Query(ctx, `WITH current AS (
 SELECT DISTINCT ON(norad_id) norad_id,upper(trim(coalesce(payload->>'OBJECT_ID',''))) AS piece FROM elements WHERE NOT historical_only ORDER BY norad_id,epoch DESC,id DESC
 ),pieces AS (SELECT piece,count(*) AS n,min(norad_id) AS object_id FROM current WHERE piece<>'' GROUP BY piece),latest AS (
 SELECT DISTINCT ON(i.kind,i.source,r.record_key) i.kind,i.source,r.record_key,i.id FROM enrichment_rows r JOIN enrichment_imports i ON i.id=r.import_id ORDER BY i.kind,i.source,r.record_key,i.observed_at DESC,i.id DESC
 ),decisions AS (SELECT DISTINCT ON(observation_id) observation_id,object_id,action FROM identity_decisions ORDER BY observation_id,id DESC),
 resolved AS (
 SELECT CASE WHEN d.action='approve' THEN d.object_id ELSE c.norad_id END AS target,CASE WHEN l.kind='satcat' AND r.fields?'owner' THEN (r.fields-'owner')||jsonb_build_object('ownership',r.fields->'owner') ELSE r.fields END AS fields
 FROM latest l JOIN enrichment_rows r ON r.import_id=l.id AND r.record_key=l.record_key
 LEFT JOIN decisions d ON d.observation_id=r.id
 LEFT JOIN pieces p ON p.piece=r.designator
 LEFT JOIN current c ON c.norad_id=coalesce(r.norad_id,CASE WHEN p.n=1 THEN p.object_id END)
 WHERE d.action='approve' OR (d.action IS NULL AND r.caution='' AND c.norad_id IS NOT NULL
 AND (r.designator='' OR c.piece='' OR r.designator=c.piece)
 AND (p.object_id IS NULL OR (p.n=1 AND p.object_id=c.norad_id)))
 ),facts AS (SELECT target,CASE WHEN f.key='launch_date' THEN 'launch_year' ELSE f.key END AS key,CASE WHEN f.key='launch_date' THEN substring(f.value from '^([0-9]{4})') ELSE f.value END AS value FROM resolved CROSS JOIN LATERAL jsonb_each_text(fields) f WHERE f.key IN ('object_type','ownership','owner','operational_status','launch_date'))
 SELECT target,key,array_agg(DISTINCT value ORDER BY value) FROM facts WHERE target IS NOT NULL AND coalesce(value,'')<>'' GROUP BY target,key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[int64]map[string][]string{}
	for rows.Next() {
		var id int64
		var key string
		var values []string
		if err = rows.Scan(&id, &key, &values); err != nil {
			return nil, err
		}
		if result[id] == nil {
			result[id] = map[string][]string{}
		}
		result[id][key] = values
	}
	return result, rows.Err()
}

// TypeIndex preserves the classification API for callers needing only object type.
func TypeIndex(ctx context.Context, db *pgxpool.Pool) (map[int64][]string, error) {
	facets, err := FacetIndex(ctx, db)
	if err != nil {
		return nil, err
	}
	result := map[int64][]string{}
	for id, values := range facets {
		if len(values["object_type"]) > 0 {
			result[id] = values["object_type"]
		}
	}
	return result, nil
}
