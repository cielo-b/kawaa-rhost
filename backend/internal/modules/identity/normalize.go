package identity

import (
	"strings"

	"kawaa/internal/platform/contact"
)

// Aliases kept so callers in this module read naturally.
var (
	NormalizePhone = contact.NormalizePhone
	NormalizeEmail = contact.NormalizeEmail
)

// splitIdentifier decides whether a login identifier is an email or a phone.
func splitIdentifier(ident string) (email, phone string) {
	if strings.Contains(ident, "@") {
		return NormalizeEmail(ident), ""
	}
	p, _ := NormalizePhone(ident)
	return "", p
}
