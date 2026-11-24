package server

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"apsis/internal/catalog"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed all:dist
var assets embed.FS

func New(db *pgxpool.Pool, options ...Settings) http.Handler {
	settings := Settings{FreshHours: 72, StaleHours: 336, SecureCookies: true}
	if len(options) > 0 {
		settings = options[0]
	}
	mux := http.NewServeMux()
	registerAuth(mux, db, settings.SecureCookies)
	registerInvestigationRoutes(mux, db, settings)
	registerLocationRoutes(mux, db)
	registerAlertRoutes(mux, db)
	mux.HandleFunc("GET /api/objects/{id}/discos", func(w http.ResponseWriter, r *http.Request) {
		id, e := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if e != nil || id < 1 || id > 999999999 {
			http.Error(w, "invalid NORAD catalog ID", 400)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		data, e := catalog.DISCOSObjectSummary(ctx, db, id)
		if e != nil {
			fail(w, e)
			return
		}
		// Explicit derived-data DTO, including attribution. No raw/download mode.
		write(w, data)
	})
	mux.HandleFunc("GET /api/filter-labels", func(w http.ResponseWriter, r *http.Request) {
		names, err := catalog.Dictionary(r.Context(), db)
		if err != nil {
			fail(w, err)
			return
		}
		labels := map[string]map[string]string{"ownership": {}, "owner": {}}
		for _, entries := range names {
			if len(entries) == 0 {
				continue
			}
			field := ""
			switch entries[0].Namespace {
			case "satcat.ownership":
				field = "ownership"
			case "gcat.org":
				field = "owner"
			}
			if field == "" {
				continue
			}
			values := []string{}
			seen := map[string]bool{}
			for _, entry := range entries {
				if !seen[entry.Name] {
					values = append(values, entry.Name)
					seen[entry.Name] = true
				}
			}
			labels[field][entries[0].Code] = strings.Join(values, " / ")
		}
		write(w, labels)
	})
	mux.HandleFunc("GET /api/changes", func(w http.ResponseWriter, r *http.Request) {
		until := time.Now().UTC()
		since := until.Add(-24 * time.Hour)
		if raw := r.URL.Query().Get("since"); raw != "" {
			value, err := time.Parse(time.RFC3339Nano, raw)
			if err != nil || value.After(until) || value.Before(until.Add(-31*24*time.Hour)) {
				http.Error(w, "since must be an RFC3339 timestamp within the last 31 days", 400)
				return
			}
			since = value
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		digest, err := catalog.Changes(ctx, db, since, until)
		if err != nil {
			fail(w, err)
			return
		}
		write(w, digest)
	})
	mux.HandleFunc("GET /api/objects/{id}/satnogs", func(w http.ResponseWriter, r *http.Request) {
		id, e := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if e != nil || id < 1 || id > 999999999 {
			http.Error(w, "invalid NORAD catalog ID", 400)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		data, e := catalog.SatNOGSObject(ctx, db, id)
		if e != nil {
			fail(w, e)
			return
		}
		w.Header().Set("Link", "<"+catalog.SatNOGSLicenseURL+">; rel=\"license\"")
		if r.URL.Query().Get("download") == "1" {
			w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"apsis-satnogs-%d.json\"", id))
		}
		write(w, data)
	})
	mux.HandleFunc("GET /api/iss-oem", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		data, err := catalog.AnalysisSources(ctx, db, "iss-oem", 0)
		if err != nil {
			fail(w, err)
			return
		}
		write(w, data)
	})
	mux.HandleFunc("GET /api/supgp", func(w http.ResponseWriter, r *http.Request) {
		id, e := strconv.ParseInt(r.URL.Query().Get("object"), 10, 64)
		if e != nil || id < 1 || id > 999999999 {
			http.Error(w, "object must be a NORAD identifier", 400)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		data, e := catalog.SupGPSources(ctx, db, id)
		if e != nil {
			fail(w, e)
			return
		}
		write(w, data)
	})
	mux.HandleFunc("GET /api/lifecycle", func(w http.ResponseWriter, r *http.Request) {
		from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
		for _, value := range []string{from, to} {
			if value != "" {
				if _, err := time.Parse("2006-01-02", value); err != nil {
					http.Error(w, "dates must be YYYY-MM-DD", 400)
					return
				}
			}
		}
		if from != "" && to != "" && from > to {
			http.Error(w, "from must not follow to", 400)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		defer cancel()
		data, err := catalog.LifecycleSources(ctx, db, from, to)
		if err != nil {
			fail(w, err)
			return
		}
		write(w, data)
	})
	mux.HandleFunc("GET /api/ssa-data", func(w http.ResponseWriter, r *http.Request) {
		kind := r.URL.Query().Get("kind")
		if kind != "weather" && kind != "conjunctions" && kind != "launch-events" {
			http.Error(w, "kind must be weather, conjunctions, or launch-events", 400)
			return
		}
		var id int64
		if raw := r.URL.Query().Get("object"); raw != "" {
			var err error
			id, err = strconv.ParseInt(raw, 10, 64)
			if err != nil || id < 1 {
				http.Error(w, "invalid object ID", 400)
				return
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		var data []map[string]any
		var err error
		if kind == "weather" {
			from, to, e := catalog.WeatherWindow(r.URL.Query().Get("from"), r.URL.Query().Get("to"), time.Now())
			if e != nil {
				http.Error(w, e.Error(), 400)
				return
			}
			data, err = catalog.WeatherSources(ctx, db, from, to)
		} else {
			data, err = catalog.AnalysisSources(ctx, db, kind, id)
		}
		if err != nil {
			fail(w, err)
			return
		}
		write(w, data)
	})
	mux.HandleFunc("GET /api/settings", func(w http.ResponseWriter, r *http.Request) { write(w, settings) })
	mux.HandleFunc("GET /api/reviews/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id < 1 {
			http.Error(w, "invalid observation", 400)
			return
		}
		history, err := catalog.DecisionHistory(r.Context(), db, id)
		if err != nil {
			fail(w, err)
			return
		}
		write(w, history)
	})
	mux.HandleFunc("POST /api/reviews", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			http.Error(w, "same-origin request required", 403)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || u.Host != r.Host || (u.Scheme != "http" && u.Scheme != "https") {
				http.Error(w, "same-origin request required", 403)
				return
			}
		}
		media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if media != "application/json" {
			http.Error(w, "application/json required", 415)
			return
		}
		var d catalog.Decision
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&d); err != nil {
			http.Error(w, "invalid review request", 400)
			return
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			http.Error(w, "unexpected review data", 400)
			return
		}
		// Attribution comes from the authenticated identity, never the request body.
		d.Reviewer = current(r).User.Username
		decision, err := catalog.Decide(r.Context(), db, d)
		if err != nil {
			http.Error(w, err.Error(), 409)
			return
		}
		write(w, decision)
	})
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if err := db.Ping(ctx); err != nil {
			http.Error(w, "database unavailable", 503)
			return
		}
		write(w, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /api/catalog", func(w http.ResponseWriter, r *http.Request) {
		records, err := catalog.Catalog(r.Context(), db)
		if err != nil {
			fail(w, err)
			return
		}
		write(w, records)
	})
	mux.HandleFunc("GET /api/objects/{id}/history", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			http.Error(w, "invalid catalog ID", 400)
			return
		}
		rows, err := db.Query(r.Context(), `SELECT e.id,e.epoch,e.payload,i.source,i.filename,i.sha256,i.imported_at,e.sha256
   FROM elements e JOIN import_elements ie ON ie.element_id=e.id JOIN imports i ON i.id=ie.import_id
   WHERE e.norad_id=$1 ORDER BY e.epoch DESC,e.id DESC,i.imported_at DESC`, id)
		if err != nil {
			fail(w, err)
			return
		}
		defer rows.Close()
		type observation struct {
			ElementSHA256 string          `json:"element_sha256"`
			ElementID     int64           `json:"element_id"`
			Epoch         time.Time       `json:"epoch"`
			OMM           json.RawMessage `json:"omm"`
			Source        string          `json:"source"`
			Filename      string          `json:"filename"`
			SHA256        string          `json:"sha256"`
			ImportedAt    time.Time       `json:"imported_at"`
		}
		result := make([]observation, 0)
		for rows.Next() {
			var o observation
			if err = rows.Scan(&o.ElementID, &o.Epoch, &o.OMM, &o.Source, &o.Filename, &o.SHA256, &o.ImportedAt, &o.ElementSHA256); err != nil {
				fail(w, err)
				return
			}
			normalized, _, _, e := catalog.Normalize(o.OMM)
			if e != nil {
				fail(w, e)
				return
			}
			o.OMM, _ = json.Marshal(normalized)
			result = append(result, o)
		}
		if err = rows.Err(); err != nil {
			fail(w, err)
			return
		}
		write(w, result)
	})
	mux.HandleFunc("GET /api/objects/{id}/enrichment", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			http.Error(w, "invalid catalog ID", 400)
			return
		}
		records, err := catalog.Enrichment(r.Context(), db, id, false)
		if err != nil {
			fail(w, err)
			return
		}
		write(w, records)
	})
	sub, _ := fs.Sub(assets, "dist")
	for _, path := range []string{"/about", "/sources", "/methods", "/contact", "/privacy"} {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			data, err := fs.ReadFile(sub, "info.html")
			if err != nil {
				http.Error(w, "information page unavailable", 503)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(data)
		})
	}
	mux.Handle("GET /", http.FileServer(http.FS(sub)))
	protected := withAuth(db, mux, settings.SecureCookies)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		// Browser network access is restricted to this executable, including Cesium assets.
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'wasm-unsafe-eval'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; worker-src 'self' blob:; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
		protected.ServeHTTP(w, r)
	})
}
func write(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Print(err)
	}
}
func fail(w http.ResponseWriter, err error) {
	log.Print(err)
	http.Error(w, "unable to read catalog", 500)
}
