// Package contact normalizes phone numbers and email addresses so the same
// person is always stored and matched the same way.
package contact

import (
	"regexp"
	"strings"
)

var e164 = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)

// NormalizePhone converts a phone number to E.164. Local Rwandan formats
// (07XXXXXXXX, 2507XXXXXXXX) are accepted because most farmers and agents
// write numbers that way.
func NormalizePhone(raw string) (string, bool) {
	var b strings.Builder
	for i, r := range strings.TrimSpace(raw) {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+' && i == 0:
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '(' || r == ')' || r == '.':
		default:
			return "", false
		}
	}
	p := b.String()
	switch {
	case strings.HasPrefix(p, "+"):
	case strings.HasPrefix(p, "00"):
		p = "+" + p[2:]
	case strings.HasPrefix(p, "250") && len(p) == 12:
		p = "+" + p
	case strings.HasPrefix(p, "0") && len(p) == 10:
		p = "+250" + p[1:]
	default:
		return "", false
	}
	return p, e164.MatchString(p)
}

func NormalizeEmail(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}
