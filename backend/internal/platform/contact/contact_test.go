package contact

import "testing"

func TestNormalizePhone(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"0788 123 456", "+250788123456", true},
		{"250788123456", "+250788123456", true},
		{"+250 788-123-456", "+250788123456", true},
		{"00250788123456", "+250788123456", true},
		{"+254712345678", "+254712345678", true},
		{"788123456", "", false},
		{"07881234ab", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		got, ok := NormalizePhone(c.in)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("NormalizePhone(%q) = %q,%v; want %q,%v", c.in, got, ok, c.want, c.ok)
		}
	}
}
