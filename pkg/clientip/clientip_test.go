package clientip

import (
	"net/http/httptest"
	"testing"
)

func TestFromRequestOnlyTrustsConfiguredProxies(t *testing.T) {
	r, err := New([]string{"10.0.0.0/8", "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		remote, xff, want string
	}{
		{"203.0.113.9:5000", "1.2.3.4", "203.0.113.9"},             // untrusted peer: header ignored
		{"10.1.2.3:5000", "198.51.100.7", "198.51.100.7"},          // trusted proxy
		{"10.1.2.3:5000", "1.2.3.4, 198.51.100.7", "198.51.100.7"}, // spoofed left-most hop ignored
		{"10.1.2.3:5000", "198.51.100.7, 10.9.9.9", "198.51.100.7"},
		{"127.0.0.1:5000", "", "127.0.0.1"},
		{"[::ffff:203.0.113.9]:5000", "", "203.0.113.9"},
	}
	for _, c := range cases {
		req := httptest.NewRequest("GET", "/", nil)
		req.RemoteAddr = c.remote
		if c.xff != "" {
			req.Header.Set("X-Forwarded-For", c.xff)
		}
		if got := r.FromRequest(req); got != c.want {
			t.Errorf("remote=%s xff=%q: got %s, want %s", c.remote, c.xff, got, c.want)
		}
	}
	if _, err := New([]string{"bukan-ip"}); err == nil {
		t.Fatal("expected error for invalid CIDR")
	}
}
