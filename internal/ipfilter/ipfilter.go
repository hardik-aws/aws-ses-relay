// Package ipfilter provides a net.Listener wrapper that rejects connections
// from source IPs not covered by an allow-list of CIDR ranges (bare IPs are
// treated as single-host ranges), before any application-level protocol bytes
// are exchanged.
package ipfilter

import (
	"fmt"
	"net"
	"strings"
)

// filteredListener wraps a net.Listener and only surfaces connections whose
// remote IP falls within one of the allowed networks.
type filteredListener struct {
	net.Listener
	allowed []*net.IPNet
}

// Accept returns the next allow-listed connection. Connections from disallowed
// IPs are closed and skipped, so they never reach the SMTP server.
func (l *filteredListener) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if l.isAllowed(conn) {
			return conn, nil
		}
		_ = conn.Close()
	}
}

// isAllowed reports whether the connection's remote IP is within any allowed
// network.
func (l *filteredListener) isAllowed(conn net.Conn) bool {
	host, _, err := net.SplitHostPort(conn.RemoteAddr().String())
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	for _, network := range l.allowed {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

// ParseAllowed parses a slice of entries, each either a bare IP (treated as a
// /32 or /128 single host) or a CIDR range, into networks. It returns an error
// on the first unparseable entry so callers can fail fast at startup.
func ParseAllowed(entries []string) ([]*net.IPNet, error) {
	var networks []*net.IPNet
	for _, raw := range entries {
		entry := strings.TrimSpace(raw)
		if entry == "" {
			continue
		}
		if strings.Contains(entry, "/") {
			_, network, err := net.ParseCIDR(entry)
			if err != nil {
				return nil, fmt.Errorf("invalid CIDR %q: %w", entry, err)
			}
			networks = append(networks, network)
			continue
		}
		ip := net.ParseIP(entry)
		if ip == nil {
			return nil, fmt.Errorf("invalid IP %q", entry)
		}
		bits := 32
		if ip.To4() == nil {
			bits = 128
		}
		networks = append(networks, &net.IPNet{
			IP:   ip,
			Mask: net.CIDRMask(bits, bits),
		})
	}
	return networks, nil
}

// Wrap returns a net.Listener that only accepts connections from the given
// allowed networks. An empty or nil networks slice disables filtering and
// returns the underlying listener unchanged.
func Wrap(inner net.Listener, networks []*net.IPNet) net.Listener {
	if len(networks) == 0 {
		return inner
	}
	return &filteredListener{Listener: inner, allowed: networks}
}
