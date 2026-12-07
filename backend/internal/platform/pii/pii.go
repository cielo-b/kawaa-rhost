// Package pii protects sensitive personal data (e.g. national ID numbers).
//
// Values are encrypted with AES-256-GCM. The organization id is bound in as
// additional authenticated data, so a ciphertext copied into another tenant's
// row fails to decrypt. For exact-match lookups (duplicate detection) a keyed
// HMAC "blind index" is stored next to the ciphertext; it reveals nothing about
// the value without the key.
//
// Both keys are derived from one 32-byte master key (KAWAA_DATA_KEY). Losing
// that key makes encrypted values unrecoverable, so back it up with the secrets.
package pii

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
)

const version = "v1:"

type Protector struct {
	aead     cipher.AEAD
	indexKey []byte
}

func New(masterKey []byte) (*Protector, error) {
	if len(masterKey) != 32 {
		return nil, errors.New("pii: master key must be 32 bytes")
	}
	block, err := aes.NewCipher(derive(masterKey, "kawaa/pii/encryption/v1"))
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Protector{aead: aead, indexKey: derive(masterKey, "kawaa/pii/blind-index/v1")}, nil
}

func derive(master []byte, label string) []byte {
	m := hmac.New(sha256.New, master)
	m.Write([]byte(label))
	return m.Sum(nil)
}

// Encrypt seals plaintext. scope (the organization id) must match on Decrypt.
func (p *Protector) Encrypt(plaintext, scope string) (string, error) {
	nonce := make([]byte, p.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := p.aead.Seal(nonce, nonce, []byte(plaintext), []byte(scope))
	return version + base64.RawStdEncoding.EncodeToString(sealed), nil
}

func (p *Protector) Decrypt(ciphertext, scope string) (string, error) {
	raw, ok := strings.CutPrefix(ciphertext, version)
	if !ok {
		return "", errors.New("pii: unknown ciphertext version")
	}
	data, err := base64.RawStdEncoding.DecodeString(raw)
	if err != nil || len(data) < p.aead.NonceSize() {
		return "", errors.New("pii: malformed ciphertext")
	}
	n := p.aead.NonceSize()
	plain, err := p.aead.Open(nil, data[:n], data[n:], []byte(scope))
	if err != nil {
		return "", errors.New("pii: decryption failed")
	}
	return string(plain), nil
}

// NormalizeID removes separators from an identity document number and
// upper-cases it, so "1 1990 8 0012345 6 78" and "1199080012345678" match.
func NormalizeID(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if r == ' ' || r == '-' || r == '/' || r == '.' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Sealed is an encrypted identity number ready to store: ciphertext, blind
// index for exact matching, and the last four characters for display.
type Sealed struct {
	Encrypted, Index, Last4 *string
}

// SealID normalizes, encrypts and indexes an identity number within scope (the
// organization id). An empty input returns an empty Sealed (all nil).
func (p *Protector) SealID(raw, scope string) (Sealed, error) {
	v := NormalizeID(raw)
	if v == "" {
		return Sealed{}, nil
	}
	enc, err := p.Encrypt(v, scope)
	if err != nil {
		return Sealed{}, err
	}
	idx := p.BlindIndex(scope, v)
	last4 := v
	if len(v) > 4 {
		last4 = v[len(v)-4:]
	}
	return Sealed{Encrypted: &enc, Index: &idx, Last4: &last4}, nil
}

// Masked renders the display form of a stored identity number.
func Masked(last4 *string) *string {
	if last4 == nil {
		return nil
	}
	m := "****" + *last4
	return &m
}

// BlindIndex returns a deterministic keyed hash of value within scope, for
// equality lookups without decrypting.
func (p *Protector) BlindIndex(scope, value string) string {
	m := hmac.New(sha256.New, p.indexKey)
	m.Write([]byte(scope))
	m.Write([]byte{0})
	m.Write([]byte(value))
	return hex.EncodeToString(m.Sum(nil))
}
