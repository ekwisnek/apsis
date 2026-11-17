package server

import (
	"apsis/internal/alerts"
	"apsis/internal/investigations"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5/pgxpool"
	"io"
	"mime"
	"net/http"
	"strconv"
)

func alertFailure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, alerts.ErrInvalid):
		http.Error(w, err.Error(), 400)
	case errors.Is(err, alerts.ErrNotFound):
		http.Error(w, err.Error(), 404)
	case errors.Is(err, alerts.ErrConflict):
		http.Error(w, err.Error(), 409)
	case errors.Is(err, alerts.ErrQuota):
		http.Error(w, err.Error(), 413)
	case errors.Is(err, alerts.ErrAccount):
		http.Error(w, err.Error(), 401)
	default:
		authFailure(w, err)
	}
}
func alertJSON(w http.ResponseWriter, r *http.Request, out any) bool {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		http.Error(w, "application/json required", 415)
		return false
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			http.Error(w, "monitoring document exceeds 32 KiB", 413)
			return false
		}
		http.Error(w, "invalid monitoring document (maximum 32 KiB)", 400)
		return false
	}
	if d.Decode(new(any)) != io.EOF {
		http.Error(w, "one monitoring document required", 400)
		return false
	}
	return true
}
func registerAlertRoutes(mux *http.ServeMux, db *pgxpool.Pool) {
	mux.HandleFunc("GET /api/watchlists", func(w http.ResponseWriter, r *http.Request) {
		items, err := alerts.Lists(r.Context(), db, current(r).User.ID)
		if err != nil {
			alertFailure(w, err)
			return
		}
		write(w, items)
	})
	mux.HandleFunc("GET /api/alert-rules", func(w http.ResponseWriter, r *http.Request) {
		items, err := alerts.Rules(r.Context(), db, current(r).User.ID)
		if err != nil {
			alertFailure(w, err)
			return
		}
		write(w, items)
	})
	for _, kind := range []string{"watchlists", "alert-rules"} {
		kind := kind
		change := func(w http.ResponseWriter, r *http.Request) {
			id, revision := "", ""
			if r.Method != "POST" {
				id = r.PathValue("id")
				if !investigations.RevisionPattern.MatchString(id) {
					http.Error(w, "saved monitoring settings not found", 404)
					return
				}
				if r.Header.Get("If-Match") == "" {
					http.Error(w, "If-Match required", 428)
					return
				}
				var err error
				revision, err = investigations.Preconditions(r.Header.Get("If-Match"))
				if err != nil {
					http.Error(w, "invalid revision", 400)
					return
				}
			}
			var list *alerts.Watchlist
			var rule *alerts.Rule
			if kind == "watchlists" {
				list = &alerts.Watchlist{}
			}
			if r.Method != "DELETE" {
				if list != nil {
					var doc struct {
						Name    string  `json:"name"`
						Notes   string  `json:"notes"`
						Objects []int64 `json:"object_ids"`
					}
					if !alertJSON(w, r, &doc) {
						return
					}
					*list = alerts.Watchlist{Name: doc.Name, Notes: doc.Notes, Objects: doc.Objects}
				} else {
					var doc struct {
						Name        string            `json:"name"`
						WatchlistID string            `json:"watchlist_id"`
						Kind        string            `json:"kind"`
						Enabled     bool              `json:"enabled"`
						Settings    alerts.Thresholds `json:"settings"`
					}
					if !alertJSON(w, r, &doc) {
						return
					}
					rule = &alerts.Rule{Name: doc.Name, WatchlistID: doc.WatchlistID, Kind: doc.Kind, Enabled: doc.Enabled, Settings: doc.Settings}
				}
			}
			result, err := alerts.Save(r.Context(), db, current(r).User.ID, id, revision, list, rule, r.Method == "DELETE")
			if err != nil {
				alertFailure(w, err)
				return
			}
			if v, ok := result.(*alerts.Watchlist); ok {
				w.Header().Set("ETag", `"`+v.Revision+`"`)
			}
			if v, ok := result.(*alerts.Rule); ok {
				w.Header().Set("ETag", `"`+v.Revision+`"`)
			}
			if r.Method == "POST" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(201)
			}
			write(w, result)
		}
		mux.HandleFunc("POST /api/"+kind, change)
		mux.HandleFunc("PUT /api/"+kind+"/{id}", change)
		mux.HandleFunc("DELETE /api/"+kind+"/{id}", change)
	}
	mux.HandleFunc("GET /api/alerts/status", func(w http.ResponseWriter, r *http.Request) {
		var raw []byte
		err := db.QueryRow(r.Context(), `SELECT jsonb_build_object('unread',(SELECT count(*) FROM alert_events WHERE owner_id=$1 AND read_at IS NULL),'unacknowledged',(SELECT count(*) FROM alert_events WHERE owner_id=$1 AND acknowledged_at IS NULL),'enabled',coalesce((SELECT enabled FROM alert_processor_state WHERE singleton),false),'browser_poll_seconds',coalesce((SELECT browser_poll_seconds FROM alert_processor_state WHERE singleton),0),'worker_poll_seconds',coalesce((SELECT worker_poll_seconds FROM alert_processor_state WHERE singleton),0),'last_poll',(SELECT last_poll FROM alert_processor_state WHERE singleton),'last_error',coalesce((SELECT last_error FROM alert_processor_state WHERE singleton),''))`, current(r).User.ID).Scan(&raw)
		if err != nil {
			alertFailure(w, err)
			return
		}
		write(w, json.RawMessage(raw))
	})
	mux.HandleFunc("GET /api/alerts", func(w http.ResponseWriter, r *http.Request) {
		before := int64(0)
		if value := r.URL.Query().Get("before"); value != "" {
			var err error
			before, err = strconv.ParseInt(value, 10, 64)
			if err != nil || before < 1 {
				http.Error(w, "invalid alert cursor", 400)
				return
			}
		}
		unread := r.URL.Query().Get("unread") == "true"
		items, err := alerts.Inbox(r.Context(), db, current(r).User.ID, before, unread)
		if err != nil {
			alertFailure(w, err)
			return
		}
		write(w, items)
	})
	mux.HandleFunc("PATCH /api/alerts/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id < 1 {
			http.Error(w, "alert not found", 404)
			return
		}
		var body struct {
			Action string `json:"action"`
		}
		if !alertJSON(w, r, &body) {
			return
		}
		if body.Action != "read" && body.Action != "acknowledge" {
			http.Error(w, "use read or acknowledge", 400)
			return
		}
		if err = alerts.Mark(r.Context(), db, current(r).User.ID, id, body.Action == "acknowledge"); err != nil {
			alertFailure(w, err)
			return
		}
		write(w, map[string]bool{"ok": true})
	})
}
