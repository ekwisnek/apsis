package catalog

import (
	"bufio"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed schema.sql
var schema string

func Migrate(ctx context.Context, db *pgxpool.Pool) error {
	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(72819301)"); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, schema); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

type ImportResult struct {
	ID        int64 `json:"id"`
	Records   int   `json:"records"`
	Duplicate bool  `json:"duplicate"`
}

// Import is atomic: a malformed line rolls back the whole snapshot. Element hashes
// preserve revisions at the same epoch; membership preserves every source observation.
func Import(ctx context.Context, db *pgxpool.Pool, path, source string) (ImportResult, error) {
	var result ImportResult
	f, err := os.Open(path)
	if err != nil {
		return result, err
	}
	defer f.Close()
	hash := sha256.New()
	if _, err = io.Copy(hash, f); err != nil {
		return result, err
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	if _, err = f.Seek(0, 0); err != nil {
		return result, err
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return result, err
	}
	defer tx.Rollback(ctx)
	// Serialize imports so concurrent source observations cannot race object inserts.
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(72819302)"); err != nil {
		return result, err
	}
	err = tx.QueryRow(ctx, "SELECT id,record_count FROM imports WHERE source=$1 AND sha256=$2", source, digest).Scan(&result.ID, &result.Records)
	if err == nil {
		result.Duplicate = true
		return result, nil
	}
	if err != pgx.ErrNoRows {
		return result, err
	}
	historical := source == spaceTrackHistorySource
	err = tx.QueryRow(ctx, "INSERT INTO imports(source,filename,sha256,historical) VALUES($1,$2,$3,$4) RETURNING id", source, filepath.Base(path), digest, historical).Scan(&result.ID)
	if err != nil {
		return result, err
	}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	line := 0
	for scanner.Scan() {
		line++
		raw := scanner.Bytes()
		m, id, epoch, e := Normalize(raw)
		if e != nil {
			return result, fmt.Errorf("line %d: %w", line, e)
		}
		normalized, e := json.Marshal(m)
		if e != nil {
			return result, e
		}
		h := sha256.Sum256(normalized)
		if _, e = tx.Exec(ctx, "INSERT INTO objects(norad_id) VALUES($1) ON CONFLICT DO NOTHING", id); e != nil {
			return result, e
		}
		var elementID int64
		e = tx.QueryRow(ctx, `INSERT INTO elements(norad_id,epoch,payload,sha256,historical_only) VALUES($1,$2,$3,$4,$5)
    ON CONFLICT(norad_id,sha256) DO UPDATE SET historical_only=elements.historical_only AND EXCLUDED.historical_only RETURNING id`, id, epoch, raw, hex.EncodeToString(h[:]), historical).Scan(&elementID)
		if e != nil {
			return result, e
		}
		if _, e = tx.Exec(ctx, "INSERT INTO import_elements VALUES($1,$2) ON CONFLICT DO NOTHING", result.ID, elementID); e != nil {
			return result, e
		}
		result.Records++
	}
	if err = scanner.Err(); err != nil {
		return result, err
	}
	if result.Records == 0 && !historical {
		return result, fmt.Errorf("snapshot is empty")
	}
	if _, err = tx.Exec(ctx, "UPDATE imports SET record_count=$1 WHERE id=$2", result.Records, result.ID); err != nil {
		return result, err
	}
	return result, tx.Commit(ctx)
}

type SourceReference struct {
	Source     string    `json:"source"`
	Filename   string    `json:"filename"`
	SHA256     string    `json:"sha256"`
	ImportedAt time.Time `json:"imported_at"`
}

type Record struct {
	ElementID     int64               `json:"element_id"`
	ElementSHA256 string              `json:"element_sha256"`
	Sources       []SourceReference   `json:"sources"`
	ID            int64               `json:"id"`
	Epoch         string              `json:"epoch"`
	OMM           json.RawMessage     `json:"omm"`
	Facets        map[string][]string `json:"facets"`
	Types         []string            `json:"types"`
	ImportedAt    *time.Time          `json:"imported_at"`
}

func Catalog(ctx context.Context, db *pgxpool.Pool) ([]Record, error) {
	facets, err := FacetIndex(ctx, db)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `WITH latest AS (SELECT DISTINCT ON(norad_id) id,norad_id,epoch,payload,sha256 FROM elements WHERE NOT historical_only ORDER BY norad_id,epoch DESC,id DESC)
 SELECT l.norad_id,l.epoch,l.payload,p.imported_at,l.id,l.sha256,p.sources FROM latest l LEFT JOIN LATERAL (SELECT max(i.imported_at) AS imported_at,coalesce(jsonb_agg(jsonb_build_object('source',i.source,'filename',i.filename,'sha256',i.sha256,'imported_at',i.imported_at) ORDER BY i.imported_at,i.id),'[]'::jsonb) AS sources FROM import_elements ie JOIN imports i ON i.id=ie.import_id WHERE ie.element_id=l.id) p ON true ORDER BY l.norad_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	records := make([]Record, 0)
	for rows.Next() {
		var r Record
		var raw, sources []byte
		var t time.Time
		if err = rows.Scan(&r.ID, &t, &raw, &r.ImportedAt, &r.ElementID, &r.ElementSHA256, &sources); err != nil {
			return nil, err
		}
		m, _, _, e := Normalize(raw)
		if e != nil {
			return nil, e
		}
		if err = json.Unmarshal(sources, &r.Sources); err != nil {
			return nil, err
		}
		r.Epoch = t.UTC().Format("2006-01-02T15:04:05.999999999Z07:00")
		r.Facets = facets[r.ID]
		if r.Facets == nil {
			r.Facets = map[string][]string{}
		}
		r.Types = r.Facets["object_type"]
		if r.Types == nil {
			r.Types = []string{}
		}
		r.OMM, _ = json.Marshal(m)
		records = append(records, r)
	}
	return records, rows.Err()
}
