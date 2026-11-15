package auth

import (
	"strings"
	"testing"
)

func TestProfileValidation(t *testing.T) {
	p, err := ValidateProfile(Profile{GivenName: "  Renée  ", Email: "person@example.org", TimeZone: "Asia/Kolkata"})
	if err != nil || p.GivenName != "Renée" {
		t.Fatal(p, err)
	}
	p, err = ValidateProfile(Profile{})
	if err != nil || p.TimeZone != "UTC" {
		t.Fatal("missing default", p, err)
	}
	for _, p := range []Profile{{Email: "Person <person@example.org>"}, {Email: "not an address"}, {GivenName: "name\nheader"}, {Phone: strings.Repeat("1", 41)}, {TimeZone: "Local"}, {TimeZone: "../private"}, {DisplayName: strings.Repeat("界", 121)}} {
		if _, err = ValidateProfile(p); err == nil {
			t.Fatal("invalid profile accepted", p)
		}
	}
}
