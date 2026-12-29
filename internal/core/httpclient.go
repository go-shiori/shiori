package core

import (
	"fmt"
	"net"
	"net/http"
	"syscall"
	"time"
)

// allowPrivateNetworkAccess controls whether the downloader may connect to
// private, loopback, link-local and other non-public addresses. It defaults
// to false so that the SSRF guard is active unless an administrator opts out,
// and is configured once during startup via SetAllowPrivateNetworkAccess.
var allowPrivateNetworkAccess = false

// SetAllowPrivateNetworkAccess configures whether downloading bookmarks and
// their images may reach non-public addresses. When false (the default) the
// HTTP client refuses connections to such addresses, preventing server-side
// request forgery (SSRF) through user-supplied bookmark URLs.
//
// It must be called during startup, before any bookmark is downloaded.
func SetAllowPrivateNetworkAccess(allow bool) {
	allowPrivateNetworkAccess = allow
}

// extraNonPublicV4 holds IPv4 ranges that are not public but that the net.IP
// helper methods used in isPublicIP do not already report as non-public.
var extraNonPublicV4 = mustParseCIDRs(
	"0.0.0.0/8",       // "This network" (RFC 1122)
	"100.64.0.0/10",   // Carrier-grade NAT (RFC 6598)
	"192.0.0.0/24",    // IETF protocol assignments (RFC 6890)
	"192.0.2.0/24",    // Documentation, TEST-NET-1 (RFC 5737)
	"198.18.0.0/15",   // Benchmarking (RFC 2544)
	"198.51.100.0/24", // Documentation, TEST-NET-2 (RFC 5737)
	"203.0.113.0/24",  // Documentation, TEST-NET-3 (RFC 5737)
	"240.0.0.0/4",     // Reserved, includes the broadcast address (RFC 1112)
)

// extraNonPublicV6 holds IPv6 ranges that are not public but that the net.IP
// helper methods used in isPublicIP do not already report as non-public.
var extraNonPublicV6 = mustParseCIDRs(
	"100::/64",      // Discard-only (RFC 6666)
	"2001:db8::/32", // Documentation (RFC 3849)
)

// embeddedIPv4V6 lists IPv6 ranges that embed an IPv4 address, with the byte
// offset of that address, so the embedded address can be validated too (e.g.
// a 6to4 or NAT64 wrapper of a private IPv4 must itself be rejected).
var embeddedIPv4V6 = []struct {
	network *net.IPNet
	offset  int
}{
	{mustParseCIDR("2002::/16"), 2},     // 6to4 (RFC 3056)
	{mustParseCIDR("64:ff9b::/96"), 12}, // NAT64 (RFC 6052)
}

// isPublicIP reports whether ip is a routable public address that the
// downloader is permitted to connect to.
func isPublicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}

	if ip.IsUnspecified() ||
		ip.IsLoopback() ||
		ip.IsPrivate() || // RFC 1918 (IPv4) and RFC 4193 unique-local (IPv6)
		ip.IsLinkLocalUnicast() || // 169.254.0.0/16 (incl. cloud metadata) and fe80::/10
		ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() ||
		ip.IsMulticast() {
		return false
	}

	for _, n := range extraNonPublicV4 {
		if n.Contains(ip) {
			return false
		}
	}
	for _, n := range extraNonPublicV6 {
		if n.Contains(ip) {
			return false
		}
	}

	// For genuine IPv6 addresses that embed an IPv4 address, validate the
	// embedded address too. IPv4-mapped addresses (::ffff:a.b.c.d) are
	// already handled above because net.IP normalises them to IPv4.
	if b := ip.To16(); b != nil && ip.To4() == nil {
		for _, e := range embeddedIPv4V6 {
			if e.network.Contains(ip) && !isPublicIP(net.IP(b[e.offset:e.offset+4])) {
				return false
			}
		}
	}

	return true
}

// newHTTPClient builds the HTTP client used to download bookmarks and their
// images. Unless private network access is explicitly allowed, a dial-time
// control hook refuses connections whose resolved address is not public.
// Because the check runs against the concrete IP that is about to be dialed,
// it also covers redirects and defeats DNS rebinding, where a hostname first
// resolves to a public address and then to an internal one.
func newHTTPClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{
		Timeout:   30 * time.Second,
		KeepAlive: 30 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			if allowPrivateNetworkAccess {
				return nil
			}

			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return fmt.Errorf("ssrf guard: cannot parse address %q: %w", address, err)
			}

			ip := net.ParseIP(host)
			if ip == nil {
				return fmt.Errorf("ssrf guard: cannot parse IP %q", host)
			}

			if !isPublicIP(ip) {
				return fmt.Errorf("ssrf guard: refusing to connect to non-public address %s", ip)
			}

			return nil
		},
	}

	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}

	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
	}
}

func mustParseCIDR(s string) *net.IPNet {
	_, network, err := net.ParseCIDR(s)
	if err != nil {
		panic(fmt.Sprintf("core: invalid CIDR %q: %v", s, err))
	}
	return network
}

func mustParseCIDRs(ss ...string) []*net.IPNet {
	networks := make([]*net.IPNet, 0, len(ss))
	for _, s := range ss {
		networks = append(networks, mustParseCIDR(s))
	}
	return networks
}
