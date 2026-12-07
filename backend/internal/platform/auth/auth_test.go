package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPasswordHashAndVerify(t *testing.T) {
	hash, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$") {
		t.Fatalf("unexpected hash format: %s", hash)
	}
	if ok, err := VerifyPassword("correct horse battery", hash); err != nil || !ok {
		t.Fatalf("expected match, got ok=%v err=%v", ok, err)
	}
	if ok, _ := VerifyPassword("wrong", hash); ok {
		t.Fatal("wrong password must not match")
	}
	other, _ := HashPassword("correct horse battery")
	if other == hash {
		t.Fatal("hashes must be salted")
	}
	if _, err := VerifyPassword("x", "not-a-hash"); err == nil {
		t.Fatal("expected error for malformed hash")
	}
}

func TestAccessTokenRoundTrip(t *testing.T) {
	iss := NewIssuer([]byte(strings.Repeat("s", 32)), time.Minute)
	user, org, fam := uuid.New(), uuid.New(), uuid.New()
	tok, exp, err := iss.Issue(user, org, "system", fam)
	if err != nil {
		t.Fatal(err)
	}
	if time.Until(exp) <= 0 {
		t.Fatal("expiry must be in the future")
	}
	c, err := iss.Parse(tok)
	if err != nil {
		t.Fatal(err)
	}
	if c.Subject != user.String() || c.OrgID != org.String() || c.Family != fam.String() || !c.PlatformAdmin {
		t.Fatalf("claims mismatch: %+v", c)
	}
}

func TestAccessTokenRejectsTamperingAndExpiry(t *testing.T) {
	iss := NewIssuer([]byte(strings.Repeat("s", 32)), time.Minute)
	tok, _, _ := iss.Issue(uuid.New(), uuid.Nil, "", uuid.New())

	other := NewIssuer([]byte(strings.Repeat("x", 32)), time.Minute)
	if _, err := other.Parse(tok); err == nil {
		t.Fatal("token signed with another key must be rejected")
	}

	expired := NewIssuer([]byte(strings.Repeat("s", 32)), -time.Minute)
	old, _, _ := expired.Issue(uuid.New(), uuid.Nil, "", uuid.New())
	if _, err := iss.Parse(old); err == nil {
		t.Fatal("expired token must be rejected")
	}
}

func TestRefreshTokenHash(t *testing.T) {
	plain, hash, err := NewRefreshToken()
	if err != nil {
		t.Fatal(err)
	}
	if string(HashRefreshToken(plain)) != string(hash) {
		t.Fatal("hash must be deterministic")
	}
}
