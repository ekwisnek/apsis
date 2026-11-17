package server

import (
	"fmt"
	"os"
	"strconv"
)

type Settings struct {
	InvestigationCount int     `json:"-"`
	InvestigationBytes int64   `json:"-"`
	SecureCookies      bool    `json:"-"`
	FreshHours         float64 `json:"fresh_hours"`
	StaleHours         float64 `json:"stale_hours"`
}

func LoadSettings() (Settings, error) {
	s := Settings{InvestigationCount: 100, InvestigationBytes: 256 << 20, FreshHours: 72, StaleHours: 336, SecureCookies: true}
	if value := os.Getenv("APSIS_AUTH_COOKIE_SECURE"); value != "" {
		var err error
		s.SecureCookies, err = strconv.ParseBool(value)
		if err != nil {
			return s, fmt.Errorf("invalid APSIS_AUTH_COOKIE_SECURE")
		}
	}
	for key, target := range map[string]*float64{"APSIS_FRESH_HOURS": &s.FreshHours, "APSIS_STALE_HOURS": &s.StaleHours} {
		if value := os.Getenv(key); value != "" {
			n, err := strconv.ParseFloat(value, 64)
			if err != nil || !(n > 0 && n <= 8760) {
				return s, fmt.Errorf("invalid %s", key)
			}
			*target = n
		}
	}
	if s.StaleHours <= s.FreshHours {
		return s, fmt.Errorf("APSIS_STALE_HOURS must exceed APSIS_FRESH_HOURS")
	}
	if value := os.Getenv("APSIS_INVESTIGATION_MAX_COUNT"); value != "" {
		n, e := strconv.Atoi(value)
		if e != nil || n < 1 || n > 1000 {
			return s, fmt.Errorf("invalid APSIS_INVESTIGATION_MAX_COUNT")
		}
		s.InvestigationCount = n
	}
	if value := os.Getenv("APSIS_INVESTIGATION_MAX_BYTES"); value != "" {
		n, e := strconv.ParseInt(value, 10, 64)
		if e != nil || n < 1 || n > 8<<30 {
			return s, fmt.Errorf("invalid APSIS_INVESTIGATION_MAX_BYTES")
		}
		s.InvestigationBytes = n
	}
	return s, nil
}
