package plugin

import (
	"errors"
	"net/netip"
	"strconv"
	"strings"
)

// validateAddress checks a terminal address BEFORE any connection is made
// (ADR-0233: private subnet only). Only IP literals are accepted: a name
// would be resolved by the host at dial time and could point anywhere, and the
// manager-set address is the one address the setting-bound grant opens.
//
// Allowed: RFC 1918 and IPv6 unique-local addresses, and loopback (the
// simulator, a bridge on the till itself). Refused: public, link-local
// (including the 169.254.169.254 metadata address), unspecified, multicast,
// broadcast, documentation ranges, hostnames, schemes, paths, ports, brackets
// and zone ids.
func validateAddress(host string, port int) error {
	if port < 1 || port > 65535 {
		return errors.New("port out of range")
	}
	if host == "" || host != strings.TrimSpace(host) {
		return errors.New("empty or padded host")
	}
	if strings.ContainsAny(host, "[]%/\\@ ") {
		return errors.New("host must be a bare IP address")
	}
	a, err := netip.ParseAddr(host)
	if err != nil {
		return errors.New("host is not an IP address")
	}
	a = a.Unmap()
	switch {
	case a.IsPrivate(), a.IsLoopback():
		return nil
	}
	return errors.New("host is not a private or loopback address")
}

func parsePort(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 20007, true
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > 65535 {
		return n, false
	}
	return n, true
}
