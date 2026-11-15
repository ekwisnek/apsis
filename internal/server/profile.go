package server

import (
	"errors"
	"net/http"
	"strconv"

	"apsis/internal/auth"
	"github.com/jackc/pgx/v5/pgxpool"
)

func accountID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		http.Error(w, "invalid account", 400)
		return 0, false
	}
	return id, true
}
func registerProfileRoutes(mux *http.ServeMux, db *pgxpool.Pool) {
	mux.HandleFunc("GET /api/profile", func(w http.ResponseWriter, r *http.Request) {
		record, err := auth.GetRecord(r.Context(), db, current(r).User.ID)
		if err != nil {
			authFailure(w, err)
			return
		}
		write(w, record)
	})
	mux.HandleFunc("PATCH /api/profile", func(w http.ResponseWriter, r *http.Request) {
		var profile auth.Profile
		if !decodeAuth(w, r, &profile) {
			return
		}
		if err := auth.UpdateProfile(r.Context(), db, current(r).User.ID, profile); err != nil {
			if errors.Is(err, auth.ErrInvalid) {
				http.Error(w, err.Error(), 400)
			} else {
				authFailure(w, err)
			}
			return
		}
		record, err := auth.GetRecord(r.Context(), db, current(r).User.ID)
		if err != nil {
			authFailure(w, err)
			return
		}
		write(w, record)
	})
	mux.HandleFunc("GET /api/admin/users/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := accountID(w, r)
		if !ok {
			return
		}
		record, err := auth.GetRecord(r.Context(), db, id)
		if err != nil {
			if errors.Is(err, auth.ErrInvalid) {
				http.Error(w, "account not found", 404)
			} else {
				authFailure(w, err)
			}
			return
		}
		write(w, record)
	})
	mux.HandleFunc("DELETE /api/admin/users/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := accountID(w, r)
		if !ok {
			return
		}
		var in struct {
			Confirm string `json:"confirm_username"`
		}
		if !decodeAuth(w, r, &in) {
			return
		}
		if err := auth.Delete(r.Context(), db, current(r).User.ID, id, in.Confirm); err != nil {
			if errors.Is(err, auth.ErrConflict) || errors.Is(err, auth.ErrSelfDelete) {
				http.Error(w, err.Error(), 409)
			} else if errors.Is(err, auth.ErrInvalid) {
				http.Error(w, err.Error(), 400)
			} else {
				authFailure(w, err)
			}
			return
		}
		write(w, map[string]bool{"ok": true})
	})
}
