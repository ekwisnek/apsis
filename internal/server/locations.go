package server

import (
	"apsis/internal/investigations"
	"apsis/internal/locations"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5/pgxpool"
	"io"
	"mime"
	"net/http"
)

func locationFailure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, locations.ErrInvalid):
		http.Error(w, err.Error(), 400)
	case errors.Is(err, locations.ErrNotFound):
		http.Error(w, err.Error(), 404)
	case errors.Is(err, locations.ErrConflict):
		http.Error(w, err.Error(), 409)
	case errors.Is(err, locations.ErrQuota):
		http.Error(w, err.Error(), 413)
	case errors.Is(err, locations.ErrAccount):
		http.Error(w, err.Error(), 401)
	default:
		authFailure(w, err)
	}
}
func registerLocationRoutes(mux *http.ServeMux, db *pgxpool.Pool) {
	mux.HandleFunc("GET /api/locations", func(w http.ResponseWriter, r *http.Request) {
		items, err := locations.List(r.Context(), db, current(r).User.ID)
		if err != nil {
			locationFailure(w, err)
			return
		}
		write(w, items)
	})
	mux.HandleFunc("GET /api/locations/{id}", func(w http.ResponseWriter, r *http.Request) {
		item, err := locations.Get(r.Context(), db, current(r).User.ID, r.PathValue("id"))
		if err != nil {
			locationFailure(w, err)
			return
		}
		w.Header().Set("ETag", `"`+item.Revision+`"`)
		write(w, item)
	})

	change := func(w http.ResponseWriter, r *http.Request) {
		expected := ""
		id := ""
		if r.Method != "POST" {
			id = r.PathValue("id")
			if !investigations.RevisionPattern.MatchString(id) {
				http.Error(w, "saved location not found", 404)
				return
			}
			if r.Header.Get("If-Match") == "" {
				http.Error(w, "If-Match required", 428)
				return
			}
			var err error
			expected, err = investigations.Preconditions(r.Header.Get("If-Match"))
			if err != nil {
				http.Error(w, "invalid revision", 400)
				return
			}
		}
		var doc locations.Document
		if r.Method != "DELETE" {
			media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if media != "application/json" {
				http.Error(w, "application/json required", 415)
				return
			}
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&doc); err != nil {
				var large *http.MaxBytesError
				if errors.As(err, &large) {
					http.Error(w, "location exceeds 32 KiB", 413)
				} else {
					http.Error(w, "invalid location JSON", 400)
				}
				return
			}
			if err := decoder.Decode(new(any)); err != io.EOF {
				http.Error(w, "one location document required", 400)
				return
			}
		}
		result, err := locations.Write(r.Context(), db, current(r).User.ID, id, expected, &doc, r.Method == "DELETE")
		if err != nil {
			locationFailure(w, err)
			return
		}
		if r.Method == "DELETE" {
			write(w, map[string]bool{"ok": true})
			return
		}
		w.Header().Set("ETag", `"`+result.Revision+`"`)
		if r.Method == "POST" {
			w.Header().Set("Location", "/api/locations/"+result.ID)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(201)
		}
		write(w, result)
	}
	mux.HandleFunc("POST /api/locations", change)
	mux.HandleFunc("PUT /api/locations/{id}", change)
	mux.HandleFunc("DELETE /api/locations/{id}", change)
}
