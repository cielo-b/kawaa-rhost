package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"kawaa/internal/platform/ids"
)

const issuerName = "kawaa"

// Claims of a short-lived access token.
type Claims struct {
	jwt.RegisteredClaims
	OrgID string `json:"org,omitempty"` // active organization
	// PlatformAdmin grants platform-wide data access in row-level security.
	// Both admin tiers get it; AdminTier is what separates their capabilities.
	PlatformAdmin bool `json:"pa,omitempty"`
	// AdminTier is "system" or "national", empty for an ordinary member.
	AdminTier string `json:"tier,omitempty"`
	Family    string `json:"fam"` // refresh-token family (login session)
}

type Issuer struct {
	secret []byte
	ttl    time.Duration
}

func NewIssuer(secret []byte, ttl time.Duration) *Issuer {
	return &Issuer{secret: secret, ttl: ttl}
}

// Issue mints an access token. adminTier is "system", "national", or empty for
// an ordinary member; either tier carries platform-wide data access.
func (i *Issuer) Issue(userID, orgID uuid.UUID, adminTier string, family uuid.UUID) (string, time.Time, error) {
	now := time.Now()
	exp := now.Add(i.ttl)
	claims := Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    issuerName,
			Subject:   userID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(exp),
			ID:        ids.New().String(),
		},
		PlatformAdmin: adminTier != "",
		AdminTier:     adminTier,
		Family:        family.String(),
	}
	if orgID != uuid.Nil {
		claims.OrgID = orgID.String()
	}
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(i.secret)
	return s, exp, err
}

func (i *Issuer) Parse(token string) (*Claims, error) {
	claims := &Claims{}
	_, err := jwt.ParseWithClaims(token, claims,
		func(*jwt.Token) (any, error) { return i.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(issuerName),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return nil, err
	}
	return claims, nil
}

// NewRefreshToken returns an opaque token for the client and the hash to store.
func NewRefreshToken() (plain string, hash []byte, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	plain = base64.RawURLEncoding.EncodeToString(b)
	return plain, HashRefreshToken(plain), nil
}

func HashRefreshToken(plain string) []byte {
	h := sha256.Sum256([]byte(plain))
	return h[:]
}
