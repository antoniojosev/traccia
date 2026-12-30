package domain

import (
	"errors"
	"net/url"
	"strings"
	"time"
)

var ErrProjectNotFound = errors.New("traccia: project not found")

// Project is a tenant: one entry per app/site that sends events to Traccia.
type Project struct {
	ID   string
	Name string
	// Domain is where the site lives: one host, or several separated by
	// commas. Subdomains are included. Empty accepts events from anywhere.
	Domain     string
	APIKeyHash string
	CreatedAt  time.Time
}

// OwnsHost reports whether host is one of the project's domains or a
// subdomain of one. A project without a domain owns nothing.
func (p Project) OwnsHost(host string) bool {
	host = NormalizeHost(host)
	if host == "" {
		return false
	}
	for _, d := range strings.Split(p.Domain, ",") {
		d = NormalizeHost(d)
		if d != "" && (host == d || strings.HasSuffix(host, "."+d)) {
			return true
		}
	}
	return false
}

// AcceptsOrigin decides whether a browser at this Origin header may record
// events. No Origin means it isn't a browser (server-side events), and a
// project without a domain hasn't asked for the check. This keeps local and
// preview builds out of the numbers; it is not authentication, since anyone
// can forge the header outside a browser.
func (p Project) AcceptsOrigin(origin string) bool {
	if origin == "" || strings.Trim(p.Domain, ", ") == "" {
		return true
	}
	return p.OwnsHost(origin)
}

// NormalizeHost extracts a bare lowercase host, without "www.", from either
// a URL or a host someone typed by hand. Unparseable input yields "".
func NormalizeHost(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if raw == "" || raw == "null" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(u.Hostname(), "www.")
}
