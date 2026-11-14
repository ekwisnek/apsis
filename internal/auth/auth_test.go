package auth

import (
	"strings"
	"testing"
)

func TestPasswords(t *testing.T) {
	password := "an orbital password with spaces"
	a, err := HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	b, err := HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if a == b || !Verify(a, password) || Verify(a, password+"x") {
		t.Fatal("salt or verification failed")
	}
	for _, bad := range []string{"", "short", strings.Repeat("x", 1025)} {
		if _, err := HashPassword(bad); err == nil {
			t.Fatal("accepted invalid password")
		}
	}
	for _, bad := range []string{"", "$argon2id$v=19$m=999999999,t=99,p=1$AA$AA", a + "$extra"} {
		if Verify(bad, password) {
			t.Fatal("accepted malformed hash")
		}
	}
	tok, err := Token()
	if err != nil || len(tok) != 43 || len(Digest(tok)) != 64 || CSRF(tok) == Digest(tok) {
		t.Fatal("invalid token")
	}
}
