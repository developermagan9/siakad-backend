package password

import "testing"

func TestCheckPolicy(t *testing.T) {
	cases := []struct {
		pw, user string
		ok       bool
	}{
		{"Rahasia123", "budi", true},
		{"pendek1", "budi", false},        // too short
		{"tanpaangka", "budi", false},     // no digit
		{"12345678", "budi", false},       // no letter
		{"budi2026xx", "Budi", false},     // contains username (case-insensitive)
		{"Password123", "x", false},       // common
		{"Kata sandi 2026", "budi", true}, // spaces allowed
		{"ab1", "ab", false},
	}
	for _, c := range cases {
		if got := CheckPolicy(c.pw, c.user) == ""; got != c.ok {
			t.Errorf("CheckPolicy(%q, %q) ok=%v, want %v (%s)", c.pw, c.user, got, c.ok, CheckPolicy(c.pw, c.user))
		}
	}
}
