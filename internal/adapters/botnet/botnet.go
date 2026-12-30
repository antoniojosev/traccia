// Package botnet recognizes automated traffic by where it comes from, for
// crawlers and screenshot services that present an ordinary browser's user
// agent.
package botnet

import (
	"fmt"
	"net/netip"
	"strings"
)

// google is the range Googlebot crawls from. It renders JavaScript, and part
// of the time identifies itself as plain Chrome.
const google = "66.249.64.0/19"

type Detector struct {
	networks []netip.Prefix
}

// New builds a detector from Google's crawl range plus extra, a
// comma-separated list of CIDR networks.
func New(extra string) (*Detector, error) {
	d := &Detector{}
	for _, raw := range strings.Split(google+","+extra, ",") {
		if raw = strings.TrimSpace(raw); raw == "" {
			continue
		}
		network, err := netip.ParsePrefix(raw)
		if err != nil {
			return nil, fmt.Errorf("invalid network %q: %w", raw, err)
		}
		d.networks = append(d.networks, network.Masked())
	}
	return d, nil
}

func (d *Detector) IsBot(ip string) bool {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	for _, network := range d.networks {
		if network.Contains(addr) {
			return true
		}
	}
	return false
}
