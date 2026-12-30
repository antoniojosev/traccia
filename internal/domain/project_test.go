package domain

import "testing"

func TestProject_AcceptsOrigin(t *testing.T) {
	cases := []struct {
		domain, origin string
		want           bool
	}{
		{"example.com", "https://example.com", true},
		{"example.com", "https://www.example.com", true},
		{"example.com", "https://app.example.com:8443", true},
		{"https://WWW.Example.com/inicio", "https://example.com", true},
		{"uno.com, dos.app", "https://dos.app", true},
		{"example.com", "http://localhost:3000", false},
		{"example.com", "https://notexample.com", false},
		{"example.com", "https://example.com.evil.io", false},
		{"example.com", "null", false},
		{"example.com", "", true},          // not a browser
		{"", "https://anywhere.dev", true}, // check not configured
	}
	for _, c := range cases {
		if got := (Project{Domain: c.domain}).AcceptsOrigin(c.origin); got != c.want {
			t.Errorf("domain %q, origin %q: got %v, want %v", c.domain, c.origin, got, c.want)
		}
	}
}
