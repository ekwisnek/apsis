package catalog

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func dictionaryNamespace(kind string) string {
	return map[string]string{"satcat-owners": "satcat.ownership", "satcat-sites": "satcat.site", "gcat-orgs": "gcat.org"}[kind]
}

type dictionaryEntry struct {
	Code, Name string
	Raw        map[string]string
}

var tableRow = regexp.MustCompile(`(?is)<tr\b[^>]*>(.*?)</tr>`)
var tableCell = regexp.MustCompile(`(?is)<t[dh]\b[^>]*>(.*?)</t[dh]>`)
var htmlTag = regexp.MustCompile(`(?s)<[^>]*>`)
var dictionaryCode = regexp.MustCompile(`^[A-Z0-9][A-Z0-9/_.-]{0,30}$`)

func plainHTML(value string) string {
	return strings.Join(strings.Fields(html.UnescapeString(htmlTag.ReplaceAllString(value, " "))), " ")
}
func readDictionary(r io.Reader, kind string, visit func(dictionaryEntry) error) error {
	if dictionaryNamespace(kind) == "" {
		return fmt.Errorf("unknown dictionary kind %q", kind)
	}
	b := bufio.NewReader(r)
	prefix, _ := b.Peek(1)
	count := 0
	add := func(code, name string, raw map[string]string) error {
		code = strings.TrimSpace(code)
		name = available(name)
		if code == "" || name == "" {
			return fmt.Errorf("dictionary code and name are required")
		}
		if err := visit(dictionaryEntry{code, name, raw}); err != nil {
			return err
		}
		count++
		return nil
	}
	if kind != "gcat-orgs" && string(prefix) == "<" {
		raw, err := io.ReadAll(io.LimitReader(b, 8<<20))
		if err != nil {
			return err
		}
		foundHeader := false
		for _, row := range tableRow.FindAllStringSubmatch(string(raw), -1) {
			cells := tableCell.FindAllStringSubmatch(row[1], -1)
			if len(cells) != 2 {
				continue
			}
			code, name := plainHTML(cells[0][1]), plainHTML(cells[1][1])
			if strings.Contains(code, "Source Code") || strings.Contains(code, "Launch Site Codes") {
				foundHeader = true
				continue
			}
			if foundHeader && dictionaryCode.MatchString(code) {
				if err = add(code, name, map[string]string{"code": code, "name": name}); err != nil {
					return err
				}
			}
		}
		if !foundHeader {
			return fmt.Errorf("provider dictionary table header not found")
		}
	} else {
		reader := csv.NewReader(b)
		reader.FieldsPerRecord = -1
		if kind == "gcat-orgs" {
			reader.Comma = '\t'
			reader.LazyQuotes = true
		}
		var headers []string
		for {
			values, err := reader.Read()
			if err == io.EOF {
				break
			}
			if err != nil {
				return err
			}
			first := strings.TrimPrefix(strings.TrimSpace(values[0]), "\ufeff")
			if strings.HasPrefix(first, "#") {
				if strings.TrimSpace(strings.TrimPrefix(first, "#")) != "Code" {
					continue
				}
				values[0] = "Code"
			}
			if headers == nil {
				headers = make([]string, len(values))
				seen := map[string]bool{}
				for i, v := range values {
					v = strings.TrimSpace(v)
					if i == 0 {
						v = strings.TrimPrefix(v, "\ufeff")
					}
					v = strings.ToLower(v)
					if seen[v] || v == "" {
						return fmt.Errorf("empty or duplicate dictionary header")
					}
					seen[v] = true
					headers[i] = v
				}
				if !seen["code"] || !seen["name"] {
					return fmt.Errorf("dictionary requires Code and Name columns")
				}
				continue
			}
			if len(values) != len(headers) {
				return fmt.Errorf("dictionary row has %d fields, expected %d", len(values), len(headers))
			}
			raw := map[string]string{}
			for i, key := range headers {
				raw[key] = values[i]
			}
			name := available(raw["ename"])
			if name == "" {
				name = available(raw["name"])
			}
			if name == "" {
				name = available(raw["shortename"])
			}
			if name == "" {
				name = available(raw["shortname"])
			}
			if err = add(raw["code"], name, raw); err != nil {
				return err
			}
		}
	}
	if count == 0 {
		return fmt.Errorf("dictionary contains no entries")
	}
	return nil
}

func ImportDictionary(ctx context.Context, db *pgxpool.Pool, path, kind, source string, observed time.Time) (ImportResult, error) {
	var result ImportResult
	if dictionaryNamespace(kind) == "" || strings.TrimSpace(source) == "" {
		return result, fmt.Errorf("valid dictionary kind and nonempty source required")
	}
	f, err := os.Open(path)
	if err != nil {
		return result, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return result, err
	}
	digest := hex.EncodeToString(h.Sum(nil))
	if _, err = f.Seek(0, 0); err != nil {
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
	err = tx.QueryRow(ctx, "INSERT INTO enrichment_imports(kind,source,filename,sha256,observed_at) VALUES($1,$2,$3,$4,$5) RETURNING id", kind, source, filepath.Base(path), digest, observed).Scan(&result.ID)
	if err != nil {
		return result, err
	}
	err = readDictionary(f, kind, func(entry dictionaryEntry) error {
		raw, _ := json.Marshal(entry.Raw)
		_, e := tx.Exec(ctx, "INSERT INTO dictionary_rows(import_id,namespace,code,name,payload) VALUES($1,$2,$3,$4,$5)", result.ID, dictionaryNamespace(kind), entry.Code, entry.Name, raw)
		if e == nil {
			result.Records++
		}
		return e
	})
	if err != nil {
		return result, err
	}
	if _, err = tx.Exec(ctx, "UPDATE enrichment_imports SET record_count=$2 WHERE id=$1", result.ID, result.Records); err != nil {
		return result, err
	}
	return result, tx.Commit(ctx)
}

type ResolvedName struct {
	Code       string    `json:"code"`
	Name       string    `json:"name"`
	Namespace  string    `json:"namespace"`
	Source     string    `json:"source"`
	SHA256     string    `json:"sha256"`
	ObservedAt time.Time `json:"observed_at"`
}

func Dictionary(ctx context.Context, db *pgxpool.Pool) (map[string][]ResolvedName, error) {
	rows, err := db.Query(ctx, `WITH latest AS (SELECT DISTINCT ON(r.namespace,r.code,i.source) r.namespace,r.code,i.source,i.id FROM dictionary_rows r JOIN enrichment_imports i ON i.id=r.import_id ORDER BY r.namespace,r.code,i.source,i.observed_at DESC,i.id DESC)
 SELECT DISTINCT r.namespace,r.code,r.name,i.source,i.sha256,i.observed_at FROM latest l JOIN dictionary_rows r ON r.import_id=l.id AND r.namespace=l.namespace AND r.code=l.code JOIN enrichment_imports i ON i.id=r.import_id ORDER BY r.namespace,r.code,r.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string][]ResolvedName{}
	for rows.Next() {
		var n ResolvedName
		if err = rows.Scan(&n.Namespace, &n.Code, &n.Name, &n.Source, &n.SHA256, &n.ObservedAt); err != nil {
			return nil, err
		}
		key := n.Namespace + ":" + n.Code
		result[key] = append(result[key], n)
	}
	return result, rows.Err()
}
func resolveNames(o EnrichmentObservation, names map[string][]ResolvedName) map[string][]ResolvedName {
	result := map[string][]ResolvedName{}
	fields := map[string]string{"ownership": "satcat.ownership", "launch_site": "satcat.site"}
	if o.Kind == "gcat" {
		fields = map[string]string{"owner": "gcat.org", "manufacturer": "gcat.org", "owner_state": "gcat.org"}
	}
	for field, namespace := range fields {
		if value := o.Fields[field]; value != "" {
			if found := names[namespace+":"+value]; len(found) > 0 {
				result[field] = found
			}
		}
	}
	return result
}
