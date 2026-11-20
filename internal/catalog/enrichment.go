package catalog

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type EnrichmentRow struct {
	Key        string
	NORAD      *int64
	Designator string
	Fields     map[string]string
	Payload    map[string]string
	Caution    string
}

var designatorPattern = regexp.MustCompile(`^\d{4}-\d{3}[A-Z]{1,3}$`)
var jcatPattern = regexp.MustCompile(`^[A-Z]\d{5,9}$`)

func designator(value string) string {
	value = strings.ToUpper(strings.TrimSpace(value))
	if designatorPattern.MatchString(value) {
		return value
	}
	return ""
}
func available(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || value == "-" || strings.EqualFold(value, "null") {
		return ""
	}
	return value
}

// Source code namespaces differ: SATCAT ownership is not GCAT's organization code.
// Normalize only exact day-precision dates; vague or uncertain GCAT dates stay literal.
func normalizeFacts(kind string, fields map[string]string) {
	if kind == "satcat" && fields["owner"] != "" {
		fields["ownership"] = fields["owner"]
		delete(fields, "owner")
	}
	value := strings.Join(strings.Fields(fields["launch_date"]), " ")
	if kind == "gcat" {
		if date, err := time.Parse("2006 Jan 2", value); err == nil {
			fields["launch_date"] = date.Format("2006-01-02")
		}
	}
}
func catalogNumber(value string) (int64, error) {
	n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil || n < 1 || n > 999999999 {
		return 0, fmt.Errorf("invalid catalog number %q", value)
	}
	return n, nil
}

func parseEnrichment(kind string, raw map[string]string) (EnrichmentRow, error) {
	row := EnrichmentRow{Fields: map[string]string{}, Payload: raw}
	put := func(key, value string) {
		if value = available(value); value != "" {
			row.Fields[key] = value
		}
	}
	caution := func(reason string) {
		if row.Caution != "" {
			row.Caution += "; "
		}
		row.Caution += reason
	}
	if kind == "satcat" {
		n, err := catalogNumber(raw["NORAD_CAT_ID"])
		if err != nil {
			return row, err
		}
		row.NORAD = &n
		row.Key = strconv.FormatInt(n, 10)
		row.Designator = designator(raw["OBJECT_ID"])
		if available(raw["OBJECT_ID"]) != "" && row.Designator == "" {
			caution("Uncertain international designator")
		}
		for field, column := range map[string]string{"name": "OBJECT_NAME", "international_designator": "OBJECT_ID", "owner": "OWNER", "launch_date": "LAUNCH_DATE", "launch_site": "LAUNCH_SITE", "decay_date": "DECAY_DATE"} {
			put(field, raw[column])
		}
		// Space-Track's SATCAT uses legacy column names for these facts.
		for field, column := range map[string]string{"owner": "COUNTRY", "launch_date": "LAUNCH", "launch_site": "SITE", "decay_date": "DECAY"} {
			if row.Fields[field] == "" {
				put(field, raw[column])
			}
		}

		types := map[string]string{"PAY": "Payload", "PAYLOAD": "Payload", "R/B": "Rocket body", "ROCKET BODY": "Rocket body", "DEB": "Debris", "DEBRIS": "Debris", "UNK": "Unknown"}
		code := available(raw["OBJECT_TYPE"])
		if value, ok := types[code]; ok {
			put("object_type", value)
		} else {
			put("object_type", code)
		}
		statuses := map[string]string{"+": "Operational", "-": "Nonoperational", "P": "Partially operational", "B": "Backup/standby", "S": "Spare", "X": "Extended mission", "D": "Decayed", "?": "Unknown"}
		code = strings.TrimSpace(raw["OPS_STATUS_CODE"])
		if value, ok := statuses[code]; ok {
			row.Fields["operational_status"] = value
		} else {
			put("operational_status", code)
		}
	} else if kind == "gcat" {
		row.Key = strings.TrimSpace(raw["JCAT"])
		if !jcatPattern.MatchString(row.Key) {
			return row, fmt.Errorf("invalid JCAT %q", row.Key)
		}
		satcat := strings.TrimSpace(raw["Satcat"])
		if n, err := catalogNumber(satcat); err == nil {
			row.NORAD = &n
		} else if available(satcat) != "" && !strings.HasPrefix(satcat, "NNA") {
			caution("Uncertain SATCAT identifier")
		}
		row.Designator = designator(raw["Piece"])
		if available(raw["Piece"]) != "" && row.Designator == "" {
			caution("Uncertain international designator")
		}
		typ := raw["Type"]
		if row.Key[0] != 'S' {
			caution("GCAT related or nonstandard object; identity requires review")
		}
		if row.Key[0] == 'S' {
			n, _ := catalogNumber(row.Key[1:])
			if row.NORAD == nil || *row.NORAD != n {
				caution("JCAT and SATCAT identifiers disagree")
			}
		}
		if len(typ) > 8 && typ[8] != '-' && typ[8] != ' ' {
			caution("GCAT uncertain identity flag")
		}
		if len(typ) > 2 && typ[2] != '-' && typ[2] != ' ' {
			caution("GCAT attached object flag")
		}
		if strings.HasPrefix(typ, "PA") {
			caution("GCAT alias phase requires review")
		}
		if strings.HasPrefix(typ, "X") || strings.HasPrefix(typ, "Z") {
			caution("GCAT deleted or spurious entry")
		}
		for field, column := range map[string]string{"name": "Name", "alternate_name": "PLName", "international_designator": "Piece", "owner": "Owner", "launch_date": "LDate", "manufacturer": "Manufacturer", "owner_state": "State", "launch_vehicle": "LV", "launch_site": "Lsite", "gcat_type": "Type", "gcat_status": "Status", "parent": "Parent", "dry_mass": "DryMass", "mass": "Mass", "orbit_category": "OpOrbit"} {
			put(field, raw[column])
		}
		if row.Fields["launch_date"] == "" {
			put("launch_date", raw["LaunchDate"])
		}
		for field, flag := range map[string]string{"mass": "MassFlag", "dry_mass": "DryFlag"} {
			if row.Fields[field] != "" && available(raw[flag]) != "" {
				row.Fields[field] += " (" + strings.TrimSpace(raw[flag]) + ")"
			}
		}
		put("gcat_id", row.Key)
		if len(typ) > 0 {
			put("object_type", map[byte]string{'P': "Payload", 'R': "Rocket body", 'C': "Component", 'D': "Debris"}[typ[0]])
		}
	} else {
		return row, fmt.Errorf("unknown enrichment kind %q", kind)
	}
	lifecycleFacts(kind, row.Fields, raw)
	normalizeFacts(kind, row.Fields)
	return row, nil
}

// readEnrichment reads SATCAT RFC4180 CSV or GCAT tab-separated object catalogs.
// Header comments (#JCAT) and metadata comments are accepted for GCAT.
func readEnrichment(r io.Reader, kind string, visit func(int, EnrichmentRow) error) error {
	reader := csv.NewReader(bufio.NewReader(r))
	reader.FieldsPerRecord = -1
	if kind == "gcat" {
		reader.Comma = '\t'
		reader.LazyQuotes = true
	} else if kind != "satcat" {
		return fmt.Errorf("kind must be satcat or gcat")
	}
	var headers []string
	records := 0
	for {
		values, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		line, _ := reader.FieldPos(0)
		first := strings.TrimPrefix(strings.TrimSpace(values[0]), "\ufeff")
		if kind == "gcat" && strings.HasPrefix(first, "#") {
			if strings.TrimSpace(strings.TrimPrefix(first, "#")) != "JCAT" {
				continue
			}
			first = "JCAT"
		}
		if headers == nil {
			headers = make([]string, len(values))
			seen := map[string]bool{}
			for i, v := range values {
				if i == 0 {
					v = first
				}
				v = strings.TrimSpace(v)
				if v == "" || seen[v] {
					return fmt.Errorf("line %d: empty or duplicate header", line)
				}
				seen[v] = true
				headers[i] = v
			}
			required := []string{"NORAD_CAT_ID", "OBJECT_NAME"}
			if kind == "gcat" {
				required = []string{"JCAT", "Satcat", "Piece", "Name", "Type"}
			}
			for _, key := range required {
				if !seen[key] {
					return fmt.Errorf("missing %s header", key)
				}
			}
			continue
		}
		if len(values) != len(headers) {
			return fmt.Errorf("line %d: expected %d fields, got %d", line, len(headers), len(values))
		}
		raw := make(map[string]string, len(headers))
		for i, key := range headers {
			raw[key] = values[i]
		}
		row, err := parseEnrichment(kind, raw)
		if err != nil {
			return fmt.Errorf("line %d: %w", line, err)
		}
		if err = visit(line, row); err != nil {
			return fmt.Errorf("line %d: %w", line, err)
		}
		records++
	}
	if headers == nil || records == 0 {
		return fmt.Errorf("enrichment snapshot is empty")
	}
	return nil
}

func ImportEnrichment(ctx context.Context, db *pgxpool.Pool, path, kind, source string, observedAt time.Time) (ImportResult, error) {
	var result ImportResult
	if (kind != "satcat" && kind != "gcat") || strings.TrimSpace(source) == "" {
		return result, fmt.Errorf("kind must be satcat or gcat and source must be nonempty")
	}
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
	if observedAt.IsZero() {
		observedAt = time.Now().UTC()
	}
	err = tx.QueryRow(ctx, "INSERT INTO enrichment_imports(kind,source,filename,sha256,observed_at) VALUES($1,$2,$3,$4,$5) RETURNING id", kind, source, filepath.Base(path), digest, observedAt).Scan(&result.ID)
	if err != nil {
		return result, err
	}
	err = readEnrichment(f, kind, func(line int, row EnrichmentRow) error {
		fields, _ := json.Marshal(row.Fields)
		raw, _ := json.Marshal(row.Payload)
		_, e := tx.Exec(ctx, `INSERT INTO enrichment_rows(import_id,row_number,record_key,norad_id,designator,fields,payload,caution) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, result.ID, line, row.Key, row.NORAD, row.Designator, fields, raw, row.Caution)
		if e == nil {
			result.Records++
		}
		return e
	})
	if err != nil {
		return result, err
	}
	if _, err = tx.Exec(ctx, "UPDATE enrichment_imports SET record_count=$1 WHERE id=$2", result.Records, result.ID); err != nil {
		return result, err
	}
	return result, tx.Commit(ctx)
}

type Identity struct {
	ID         int64
	Designator string
}
type EnrichmentObservation struct {
	ID           int64                     `json:"id"`
	Kind         string                    `json:"kind"`
	Source       string                    `json:"source"`
	RecordKey    string                    `json:"record_key"`
	NORAD        *int64                    `json:"norad_id"`
	Designator   string                    `json:"designator"`
	Fields       map[string]string         `json:"fields"`
	Payload      map[string]string         `json:"payload"`
	Filename     string                    `json:"filename"`
	SHA256       string                    `json:"sha256"`
	ObservedAt   time.Time                 `json:"observed_at"`
	ImportedAt   time.Time                 `json:"imported_at"`
	SourceURL    string                    `json:"source_url"`
	FetchedAt    *time.Time                `json:"fetched_at"`
	ETag         string                    `json:"etag"`
	LastModified string                    `json:"last_modified"`
	RowNumber    int                       `json:"row_number"`
	Status       string                    `json:"status"`
	Reason       string                    `json:"reason"`
	Decision     *Decision                 `json:"decision,omitempty"`
	Names        map[string][]ResolvedName `json:"names"`
	Candidates   []int64                   `json:"candidates"`
}

// Match never uses names. A numeric ID and a conflicting piece designation cannot
// be silently reconciled. Uncertain/attached GCAT rows remain review candidates.
type identityIndex struct {
	byID    map[int64]Identity
	byPiece map[string][]Identity
}

func indexIdentities(identities []Identity) identityIndex {
	idx := identityIndex{byID: map[int64]Identity{}, byPiece: map[string][]Identity{}}
	for _, i := range identities {
		idx.byID[i.ID] = i
		if i.Designator != "" {
			idx.byPiece[i.Designator] = append(idx.byPiece[i.Designator], i)
		}
	}
	return idx
}
func Match(row EnrichmentRow, identities []Identity) (string, string, []int64) {
	return indexIdentities(identities).match(row)
}
func (idx identityIndex) match(row EnrichmentRow) (string, string, []int64) {
	candidates := make([]int64, 0)
	var numeric *Identity
	if row.NORAD != nil {
		if i, ok := idx.byID[*row.NORAD]; ok {
			numeric = &i
			candidates = append(candidates, i.ID)
		}
	}
	pieces := idx.byPiece[row.Designator]
	for _, i := range pieces {
		if numeric == nil || numeric.ID != i.ID {
			candidates = append(candidates, i.ID)
		}
	}
	if row.Caution != "" {
		return "review", row.Caution, candidates
	}
	if numeric != nil {
		if row.Designator != "" && numeric.Designator != "" && row.Designator != numeric.Designator {
			return "review", "NORAD and international designator disagree", candidates
		}
		if len(pieces) > 1 || (len(pieces) == 1 && pieces[0].ID != numeric.ID) {
			return "review", "International designator has competing matches", candidates
		}
		return "matched", "Exact NORAD identifier", []int64{numeric.ID}
	}
	if row.NORAD != nil && len(pieces) > 0 {
		return "review", "Designator matches but the supplied NORAD identifier differs", candidates
	}
	if len(pieces) == 1 {
		return "matched", "Unique international designator", []int64{pieces[0].ID}
	}
	if len(pieces) > 1 {
		return "review", "International designator is ambiguous", candidates
	}
	return "unmatched", "No catalog object with these identifiers", candidates
}

func Enrichment(ctx context.Context, db *pgxpool.Pool, target int64, reviewOnly bool) ([]EnrichmentObservation, error) {
	return enrichment(ctx, db, target, reviewOnly, false, nil)
}
func enrichment(ctx context.Context, db *pgxpool.Pool, target int64, reviewOnly, lifecycleOnly bool, visit func(*EnrichmentObservation) bool) ([]EnrichmentObservation, error) {
	identityRows, err := db.Query(ctx, `SELECT DISTINCT ON(norad_id) norad_id,coalesce(payload->>'OBJECT_ID','') FROM elements WHERE NOT historical_only ORDER BY norad_id,epoch DESC,id DESC`)
	if err != nil {
		return nil, err
	}
	identities := []Identity{}
	for identityRows.Next() {
		var i Identity
		if err = identityRows.Scan(&i.ID, &i.Designator); err != nil {
			identityRows.Close()
			return nil, err
		}
		i.Designator = designator(i.Designator)
		identities = append(identities, i)
	}
	err = identityRows.Err()
	identityRows.Close()
	if err != nil {
		return nil, err
	}
	idx := indexIdentities(identities)
	decisions := map[int64]Decision{}
	decisionRows, err := db.Query(ctx, "SELECT DISTINCT ON(observation_id) id,observation_id,object_id,action,reviewer,reason,decided_at FROM identity_decisions ORDER BY observation_id,id DESC")
	if err != nil {
		return nil, err
	}
	for decisionRows.Next() {
		var d Decision
		if err = decisionRows.Scan(&d.ID, &d.ObservationID, &d.ObjectID, &d.Action, &d.Reviewer, &d.Reason, &d.DecidedAt); err != nil {
			decisionRows.Close()
			return nil, err
		}
		decisions[d.ObservationID] = d
	}
	err = decisionRows.Err()
	decisionRows.Close()
	if err != nil {
		return nil, err
	}
	names, err := Dictionary(ctx, db)
	if err != nil {
		return nil, err
	}
	targetPieces := []string{}
	if i, ok := idx.byID[target]; ok && i.Designator != "" {
		targetPieces = append(targetPieces, i.Designator)
	}
	// Keep all rows in the newest snapshot for each source record, including phases.
	// Missing records do not imply deletion. Original observations remain in storage.
	rows, err := db.Query(ctx, `WITH latest AS (
  SELECT DISTINCT ON(i.kind,i.source,r.record_key) i.kind,i.source,r.record_key,i.id AS import_id
  FROM enrichment_rows r JOIN enrichment_imports i ON i.id=r.import_id
  ORDER BY i.kind,i.source,r.record_key,i.observed_at DESC,i.id DESC
 ) SELECT r.id,i.kind,i.source,r.record_key,r.norad_id,r.designator,r.fields,r.payload,i.filename,i.sha256,i.observed_at,i.imported_at,r.row_number,r.caution,coalesce(p.source_url,''),p.finished_at,coalesce(p.etag,''),coalesce(p.last_modified,'')
 FROM latest l JOIN enrichment_imports i ON i.id=l.import_id JOIN enrichment_rows r ON r.import_id=l.import_id AND r.record_key=l.record_key
 LEFT JOIN LATERAL (SELECT source_url,finished_at,etag,last_modified FROM pull_runs WHERE import_id=i.id AND outcome IN ('imported','unchanged') ORDER BY id DESC LIMIT 1) p ON true
 WHERE ($1::bigint=0 OR r.norad_id=$1 OR r.designator=ANY($2::text[]) OR EXISTS(SELECT 1 FROM identity_decisions d WHERE d.observation_id=r.id AND d.object_id=$1))
 AND (NOT $3::boolean OR (i.kind='satcat' AND (r.fields ? 'decay_date' OR r.fields->>'operational_status'='Decayed')) OR (i.kind='gcat' AND btrim(r.payload->>'Status') IN ('R','D','L','LF','AR','AR IN','AL','AL IN')))
 ORDER BY i.kind,i.source,r.record_key,r.row_number`, target, targetPieces, lifecycleOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]EnrichmentObservation, 0)
	for rows.Next() {
		var o EnrichmentObservation
		var fields, raw []byte
		var caution string
		if err = rows.Scan(&o.ID, &o.Kind, &o.Source, &o.RecordKey, &o.NORAD, &o.Designator, &fields, &raw, &o.Filename, &o.SHA256, &o.ObservedAt, &o.ImportedAt, &o.RowNumber, &caution, &o.SourceURL, &o.FetchedAt, &o.ETag, &o.LastModified); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(fields, &o.Fields); err != nil {
			return nil, err
		}
		normalizeFacts(o.Kind, o.Fields)
		if err = json.Unmarshal(raw, &o.Payload); err != nil {
			return nil, err
		}
		lifecycleFacts(o.Kind, o.Fields, o.Payload)
		o.Status, o.Reason, o.Candidates = idx.match(EnrichmentRow{NORAD: o.NORAD, Designator: o.Designator, Caution: caution})
		if d, ok := decisions[o.ID]; ok {
			o.Decision = &d
			if d.Action == "approve" {
				o.Status = "matched"
				o.Reason = "Manually approved association"
				o.Candidates = []int64{d.ObjectID}
			} else {
				o.Status = "rejected"
				o.Reason = "Manually rejected association"
				o.Candidates = append(o.Candidates, d.ObjectID)
			}
		}
		if visit != nil && !visit(&o) {
			continue
		}
		o.Names = resolveNames(o, names)
		if reviewOnly && (o.Status == "matched" || o.Status == "rejected") {
			continue
		}
		if target > 0 {
			found := false
			for _, id := range o.Candidates {
				if id == target {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}
		result = append(result, o)
	}
	return result, rows.Err()
}
