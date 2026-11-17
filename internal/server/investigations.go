package server

import (
	"apsis/internal/investigations"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5/pgxpool"
	"io"
	"mime"
	"net/http"
	"time"
)

var investigationUploads = make(chan struct{}, 1)

func investigationFailure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, investigations.ErrInvalid):
		http.Error(w, "Invalid investigation document or revision", 400)
	case errors.Is(err, investigations.ErrNotFound):
		http.Error(w, err.Error(), 404)
	case errors.Is(err, investigations.ErrConflict):
		http.Error(w, err.Error(), 409)
	case errors.Is(err, investigations.ErrQuota):
		http.Error(w, err.Error(), 413)
	case errors.Is(err, investigations.ErrAccount):
		http.Error(w, err.Error(), 401)
	default:
		authFailure(w, err)
	}
}
func registerInvestigationRoutes(mux *http.ServeMux, db *pgxpool.Pool, settings Settings) {
	limits := investigations.Limits{Count: settings.InvestigationCount, Bytes: settings.InvestigationBytes}
	if limits.Count == 0 {
		limits.Count = 100
	}
	if limits.Bytes == 0 {
		limits.Bytes = 256 << 20
	}
	mux.HandleFunc("GET /api/investigations", func(w http.ResponseWriter, r *http.Request) {
		result, err := investigations.List(r.Context(), db, current(r).User.ID)
		if err != nil {
			investigationFailure(w, err)
			return
		}
		write(w, result)
	})
	mux.HandleFunc("GET /api/investigations/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !investigations.ValidID(r.PathValue("id")) {
			http.Error(w, "saved investigation not found", 404)
			return
		}
		result, err := investigations.Get(r.Context(), db, current(r).User.ID, r.PathValue("id"))
		if err != nil {
			investigationFailure(w, err)
			return
		}
		w.Header().Set("ETag", `"`+result.Revision+`"`)
		write(w, result)
	})
	precondition := func(w http.ResponseWriter, r *http.Request) (string, bool) {
		if r.Header.Get("If-Match") == "" {
			http.Error(w, "If-Match is required to update or delete saved work", 428)
			return "", false
		}
		revision, err := investigations.Preconditions(r.Header.Get("If-Match"))
		if err != nil {
			investigationFailure(w, err)
			return "", false
		}
		return revision, true
	}
	save := func(w http.ResponseWriter, r *http.Request) {
		expected := ""
		if r.Method == "PUT" {
			var ok bool
			expected, ok = precondition(w, r)
			if !ok {
				return
			}
		}
		media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if media != "application/json" {
			http.Error(w, "application/json required", 415)
			return
		}
		select {
		case investigationUploads <- struct{}{}:
			defer func() { <-investigationUploads }()
		default:
			w.Header().Set("Retry-After", "2")
			http.Error(w, "investigation storage busy; try again shortly", 429)
			return
		}
		controller := http.NewResponseController(w)
		_ = controller.SetReadDeadline(time.Now().Add(2 * time.Minute))
		defer controller.SetReadDeadline(time.Time{})
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, investigations.MaxDocumentBytes))
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				http.Error(w, "investigation exceeds 64 MiB", 413)
			} else {
				http.Error(w, "could not read investigation", 400)
			}
			return
		}
		var doc struct {
			ID string `json:"id"`
		}
		if err = json.Unmarshal(raw, &doc); err != nil {
			http.Error(w, "Invalid investigation document", 400)
			return
		}
		if r.Method == "PUT" && doc.ID != r.PathValue("id") {
			http.Error(w, "document and URL identifiers must match", 400)
			return
		}
		result, err := investigations.Save(r.Context(), db, current(r).User.ID, raw, expected, limits)
		if err != nil {
			investigationFailure(w, err)
			return
		}
		w.Header().Set("ETag", `"`+result.Revision+`"`)
		if r.Method == "POST" {
			w.Header().Set("Location", "/api/investigations/"+result.ID)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
		}
		write(w, result)
	}
	mux.HandleFunc("POST /api/investigations", save)
	mux.HandleFunc("PUT /api/investigations/{id}", save)
	mux.HandleFunc("DELETE /api/investigations/{id}", func(w http.ResponseWriter, r *http.Request) {
		expected, ok := precondition(w, r)
		if !ok {
			return
		}
		if err := investigations.Delete(r.Context(), db, current(r).User.ID, r.PathValue("id"), expected); err != nil {
			investigationFailure(w, err)
			return
		}
		write(w, map[string]bool{"ok": true})
	})
}
