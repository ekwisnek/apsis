package catalog

import (
	"context"
	_ "embed"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const satcatHeader = "NORAD_CAT_ID,OBJECT_ID,OBJECT_NAME,OBJECT_TYPE,OPS_STATUS_CODE,OWNER,LAUNCH_DATE,LAUNCH_SITE\n"

//go:embed testdata/satcat.csv
var satcatFixture string

//go:embed testdata/gcat.tsv
var gcatFixture string

func TestReadEnrichment(t *testing.T) {
	var parsed []EnrichmentRow
	collect := func(_ int, r EnrichmentRow) error { parsed = append(parsed, r); return nil }
	if err := readEnrichment(strings.NewReader(satcatFixture), "satcat", collect); err != nil {
		t.Fatal(err)
	}
	if parsed[0].Fields["name"] != "Synthetic station, test only" || parsed[0].Fields["object_type"] != "Payload" || parsed[0].Fields["operational_status"] != "Operational" {
		t.Fatal(parsed)
	}
	parsed = nil
	if err := readEnrichment(strings.NewReader(gcatFixture), "gcat", collect); err != nil {
		t.Fatal(err)
	}
	if len(parsed) != 3 || parsed[0].Caution != "" || parsed[1].Caution == "" || parsed[0].Fields["alternate_name"] != "Synthetic alternate" {
		t.Fatal(parsed)
	}
	if parsed[1].Fields["manufacturer"] != "" {
		t.Fatal("missing value should be omitted")
	}
	// Type strings are positional: byte nine marks uncertain identity.
	row, err := parseEnrichment("gcat", map[string]string{"JCAT": "S25544", "Satcat": "25544", "Type": "P-------?"})
	if err != nil || !strings.Contains(row.Caution, "uncertain identity") {
		t.Fatalf("%+v %v", row, err)
	}
	for _, input := range []string{"", satcatHeader, "NORAD_CAT_ID,NORAD_CAT_ID\n1,1\n", satcatHeader + "abc,,,,,,,\n", satcatHeader + "1,2\n"} {
		if err := readEnrichment(strings.NewReader(input), "satcat", collect); err == nil {
			t.Fatalf("accepted invalid input %q", input)
		}
	}
	if err := readEnrichment(strings.NewReader("# metadata only\n"), "gcat", collect); err == nil {
		t.Fatal("accepted empty GCAT")
	}
	// A source '-' status means nonoperational, not a missing value.
	parsed = nil
	if err := readEnrichment(strings.NewReader(strings.Replace(satcatFixture, "PAY,+", "PAY,-", 1)), "satcat", collect); err != nil {
		t.Fatal(err)
	}
	if parsed[0].Fields["operational_status"] != "Nonoperational" {
		t.Fatal(parsed)
	}
}

func TestConservativeMatching(t *testing.T) {
	id := int64(25544)
	other := int64(99999)
	identities := []Identity{{25544, "1998-067A"}, {900, "1964-063C"}}
	cases := []struct {
		name       string
		row        EnrichmentRow
		identities []Identity
		status     string
		candidates []int64
	}{
		{"exact", EnrichmentRow{NORAD: &id, Designator: "1998-067A"}, identities, "matched", []int64{25544}},
		{"piece only", EnrichmentRow{Designator: "1998-067A"}, identities, "matched", []int64{25544}},
		{"conflicting IDs", EnrichmentRow{NORAD: &id, Designator: "1964-063C"}, identities, "review", []int64{25544, 900}},
		{"unknown NORAD with known piece", EnrichmentRow{NORAD: &other, Designator: "1998-067A"}, identities, "review", []int64{25544}},
		{"ambiguous piece", EnrichmentRow{Designator: "1998-067A"}, []Identity{{25544, "1998-067A"}, {1, "1998-067A"}}, "review", []int64{25544, 1}},
		{"uncertain", EnrichmentRow{NORAD: &id, Caution: "flagged"}, identities, "review", []int64{25544}},
		{"unmatched", EnrichmentRow{NORAD: &other}, identities, "unmatched", []int64{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, reason, candidates := Match(tc.row, tc.identities)
			if status != tc.status || reason == "" || !reflect.DeepEqual(candidates, tc.candidates) {
				t.Fatalf("%s %s %v", status, reason, candidates)
			}
		})
	}
}

func TestFactNormalization(t *testing.T) {
	for _, tc := range []struct{ input, want string }{{"1964 Oct  6", "1964-10-06"}, {"1998 Nov 20", "1998-11-20"}, {"1998 Nov 20?", "1998 Nov 20?"}, {"1998 Nov", "1998 Nov"}} {
		fields := map[string]string{"launch_date": tc.input, "owner": "NRL"}
		normalizeFacts("gcat", fields)
		if fields["launch_date"] != tc.want || fields["owner"] != "NRL" {
			t.Fatal(fields)
		}
	}
	fields := map[string]string{"owner": "US"}
	normalizeFacts("satcat", fields)
	if fields["ownership"] != "US" || fields["owner"] != "" {
		t.Fatal(fields)
	}
}

func TestEnrichmentIntegration(t *testing.T) {
	url := os.Getenv("APSIS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("APSIS_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	db, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, "TRUNCATE enrichment_rows,enrichment_imports,import_elements,elements,objects,imports RESTART IDENTITY CASCADE"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "fixture.csv")
	save := func(text string) {
		t.Helper()
		if e := os.WriteFile(path, []byte(text), 0600); e != nil {
			t.Fatal(e)
		}
	}
	snapshot := time.Date(2026, 11, 13, 0, 0, 0, 0, time.UTC)
	save(satcatFixture)
	first, err := ImportEnrichment(ctx, db, path, "satcat", "synthetic-satcat", snapshot)
	if err != nil || first.Records != 1 {
		t.Fatalf("%+v %v", first, err)
	}
	repeat, err := ImportEnrichment(ctx, db, path, "satcat", "synthetic-satcat", snapshot)
	if err != nil || !repeat.Duplicate || first.ID != repeat.ID {
		t.Fatalf("repeat: %+v %v", repeat, err)
	}
	reviews, err := Enrichment(ctx, db, 0, true)
	if err != nil || len(reviews) != 1 || reviews[0].Status != "unmatched" {
		t.Fatalf("pre-OMM: %+v %v", reviews, err)
	}
	// Import orbital data later. Enrichment resolves without a reimport.
	save(strings.Replace(valid, `"OBJECT_NAME":"TEST"`, `"OBJECT_NAME":"TEST","OBJECT_ID":"1998-067A"`, 1) + "\n")
	if _, err = Import(ctx, db, path, "synthetic-omm"); err != nil {
		t.Fatal(err)
	}
	save(gcatFixture)
	if _, err = ImportEnrichment(ctx, db, path, "gcat", "synthetic-gcat", snapshot); err != nil {
		t.Fatal(err)
	}
	// Older archive and a later revision: both retained, timestamp selects current.
	save(strings.Replace(satcatFixture, ",TEST,", ",OLDER,", 1))
	if _, err = ImportEnrichment(ctx, db, path, "satcat", "synthetic-satcat", snapshot.Add(-24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	observations, err := Enrichment(ctx, db, 25544, false)
	if err != nil || len(observations) != 3 {
		t.Fatalf("enrichment: %+v %v", observations, err)
	}
	matches, reviewCount := 0, 0
	for _, o := range observations {
		if o.Status == "matched" {
			matches++
		} else {
			reviewCount++
		}
		if o.Kind == "satcat" && (o.Fields["ownership"] != "TEST" || o.SHA256 == "" || o.RowNumber != 2) {
			t.Fatalf("wrong observation: %+v", o)
		}
	}
	if matches != 2 || reviewCount != 1 {
		t.Fatalf("matches %d reviews %d", matches, reviewCount)
	}
	reviews, err = Enrichment(ctx, db, 0, true)
	if err != nil || len(reviews) != 2 {
		t.Fatalf("reviews: %+v %v", reviews, err)
	}
	// All rows survive, including old facts. Invalid late rows roll back everything.
	save(satcatFixture + "bad,1998-067A,invalid,PAY,+,BAD,,\n")
	if _, err = ImportEnrichment(ctx, db, path, "satcat", "bad-import", snapshot); err == nil {
		t.Fatal("expected rollback")
	}
	var count int
	if err = db.QueryRow(ctx, "SELECT count(*) FROM enrichment_imports").Scan(&count); err != nil || count != 3 {
		t.Fatalf("imports %d %v", count, err)
	}
	if err = db.QueryRow(ctx, "SELECT count(*) FROM enrichment_rows").Scan(&count); err != nil || count != 5 {
		t.Fatalf("rows %d %v", count, err)
	}
	// Same-epoch OMM remains unchanged by enrichment.
	catalog, err := Catalog(ctx, db)
	if err != nil || len(catalog) != 1 {
		t.Fatalf("catalog: %+v %v", catalog, err)
	}
	var omm map[string]any
	_ = json.Unmarshal(catalog[0].OMM, &omm)
	if omm["OBJECT_NAME"] != "TEST" {
		t.Fatal("enrichment overwrote OMM")
	}
	// Leave a newer conflicting identifier fixture to exercise browser review handling.
	save(satcatHeader + "25544,1964-063C,Synthetic conflicting ID,PAY,+,CONFLICT,,\n")
	if _, err = ImportEnrichment(ctx, db, path, "satcat", "synthetic-conflict", snapshot); err != nil {
		t.Fatal(err)
	}
}
