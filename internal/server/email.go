package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"apsis/internal/auth"
	"github.com/jackc/pgx/v5/pgxpool"
)

type smtp2go struct {
	key, from string
	client    *http.Client
}

func (m smtp2go) send(to, subject, body string) error {
	payload, err := json.Marshal(map[string]any{"sender": m.from, "to": []string{to}, "subject": subject, "text_body": body})
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, "https://api.smtp2go.com/v3/email/send", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Smtp2go-Api-Key", m.key)
	res, err := m.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var reply struct {
		Data struct {
			Succeeded int `json:"succeeded"`
		} `json:"data"`
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&reply) != nil || reply.Data.Succeeded != 1 {
		return errors.New("SMTP2GO rejected delivery")
	}
	return nil
}

func validMailbox(s string) bool {
	_, err := auth.ValidateProfile(auth.Profile{Email: s})
	return s != "" && err == nil && !strings.ContainsAny(s, "<>,;\r\n")
}

func registerEmail(mux *http.ServeMux, db *pgxpool.Pool, secure bool) bool {
	if os.Getenv("APSIS_SELF_REGISTRATION") != "true" {
		return false
	}
	mail := smtp2go{
		key:  strings.TrimSpace(os.Getenv("APSIS_SMTP2GO_API_KEY")),
		from: strings.TrimSpace(os.Getenv("APSIS_EMAIL_FROM")),
		client: &http.Client{
			Timeout: 10 * time.Second,
			// Never forward the provider credential across a redirect.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
	if !secure || mail.key == "" || !validMailbox(mail.from) {
		log.Print("account email disabled: configure secure cookies, sender and SMTP2GO credentials")
		return false
	}
	mux.HandleFunc("POST /api/auth/email", emailHandler(db, mail.send))
	return true
}

func emailHandler(db *pgxpool.Pool, send func(string, string, string) error) http.HandlerFunc {
	slots := make(chan struct{}, 8)
	// Keep provider latency independent of whether an address is eligible.
	deliver := func(to, subject, body string) {
		defer func() { <-slots }()
		if send(to, subject, body) != nil {
			log.Print("account email delivery failed")
		}
	}
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Action, Email, Code, Username, Password string }
		if !decodeAuth(w, r, &in) {
			return
		}
		email := strings.ToLower(strings.TrimSpace(in.Email))
		if !validMailbox(email) || (in.Action != "signup" && in.Action != "reset") {
			http.Error(w, "Enter a valid email address.", 400)
			return
		}
		reset := in.Action == "reset"
		if in.Code == "" {
			if !allowAttempts(w, r, db, "mail:", email, 30, 3) {
				return
			}
			select {
			case slots <- struct{}{}:
			default:
				http.Error(w, "Email busy. Try again shortly.", 503)
				return
			}
			code, err := auth.Token()
			if err != nil {
				<-slots
				authFailure(w, err)
				return
			}
			ok, err := auth.IssueCode(r.Context(), db, email, code, reset)
			if err != nil {
				<-slots
				http.Error(w, "Email service unavailable", 503)
				return
			}
			if ok {
				purpose := "create your Apsis account"
				if reset {
					purpose = "reset your Apsis password"
				}
				go deliver(email, "Apsis verification code", "Use this code to "+purpose+":\n\n"+code+"\n\nIt expires in 20 minutes. Never share this code. If you did not request it, ignore this message.")
			} else {
				<-slots
			}
			write(w, map[string]bool{"accepted": true})
			return
		}
		if !allowAttempts(w, r, db, "verify:", email, 60, 12) || !passwordSlot(w) {
			return
		}
		defer func() { <-passwordWork }()
		name, err := auth.CompleteCode(r.Context(), db, email, in.Code, in.Username, in.Password, reset)
		switch {
		case errors.Is(err, auth.ErrInvalid):
			http.Error(w, "Check the code, its expiry and the account requirements.", 400)
			return
		case errors.Is(err, auth.ErrConflict):
			http.Error(w, "Username or email unavailable. Try another username or reset your password.", 409)
			return
		case err != nil:
			http.Error(w, "Account service unavailable", 503)
			return
		}
		subject := "Apsis account created"
		if reset {
			subject = "Apsis password reset completed"
		}
		select {
		case slots <- struct{}{}:
			go deliver(email, subject, subject+" for "+name+". If you did not make this change, contact your administrator immediately.")
		default:
			log.Print("account confirmation email skipped: delivery busy")
		}
		write(w, map[string]string{"username": name})
	}
}
