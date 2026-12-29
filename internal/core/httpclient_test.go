package core

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsPublicIP(t *testing.T) {
	tests := []struct {
		name   string
		ip     string
		public bool
	}{
		// Public addresses.
		{"public v4", "8.8.8.8", true},
		{"public v4 cloudflare", "1.1.1.1", true},
		{"public v6", "2606:4700:4700::1111", true},
		{"public v4-mapped v6", "::ffff:8.8.8.8", true},
		{"public 6to4", "2002:0808:0808::", true}, // wraps 8.8.8.8

		// Unspecified.
		{"unspecified v4", "0.0.0.0", false},
		{"unspecified v6", "::", false},

		// Loopback.
		{"loopback v4", "127.0.0.1", false},
		{"loopback v4 range", "127.1.2.3", false},
		{"loopback v6", "::1", false},
		{"loopback v4-mapped", "::ffff:127.0.0.1", false},

		// Private (RFC 1918 / RFC 4193).
		{"private 10/8", "10.0.0.1", false},
		{"private 172.16/12", "172.16.5.4", false},
		{"private 192.168/16", "192.168.1.1", false},
		{"ula v6", "fd00::1", false},
		{"private v4-mapped", "::ffff:10.0.0.1", false},

		// Link-local, including the cloud metadata endpoint.
		{"link-local v4", "169.254.1.1", false},
		{"cloud metadata", "169.254.169.254", false},
		{"link-local v6", "fe80::1", false},

		// Carrier-grade NAT.
		{"cgnat", "100.64.0.1", false},

		// "This network".
		{"this-network", "0.1.2.3", false},

		// Documentation / benchmarking / reserved.
		{"test-net-1", "192.0.2.5", false},
		{"test-net-2", "198.51.100.5", false},
		{"test-net-3", "203.0.113.5", false},
		{"benchmarking", "198.18.0.5", false},
		{"ietf protocol", "192.0.0.1", false},
		{"reserved 240/4", "240.0.0.1", false},
		{"broadcast", "255.255.255.255", false},
		{"doc v6", "2001:db8::1", false},

		// Multicast.
		{"multicast v4", "224.0.0.1", false},
		{"multicast v6", "ff02::1", false},

		// Embedded private IPv4 inside IPv6 wrappers.
		{"6to4 of private", "2002:0a00:0001::", false},      // wraps 10.0.0.1
		{"nat64 of private", "64:ff9b::0a00:0001", false},   // wraps 10.0.0.1
		{"6to4 of loopback", "2002:7f00:0001::", false},     // wraps 127.0.0.1
		{"nat64 of metadata", "64:ff9b::a9fe:a9fe", false},  // wraps 169.254.169.254
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ip := net.ParseIP(tt.ip)
			require.NotNil(t, ip, "failed to parse test IP %q", tt.ip)
			assert.Equal(t, tt.public, isPublicIP(ip))
		})
	}
}

func TestIsPublicIPNil(t *testing.T) {
	assert.False(t, isPublicIP(nil))
}

// TestHTTPClientBlocksLoopback proves the guard actually refuses a connection
// to a loopback address, and that the opt-out re-enables it.
func TestHTTPClientBlocksLoopback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	// Guard enabled (default): the request to a loopback test server fails.
	SetAllowPrivateNetworkAccess(false)
	t.Cleanup(func() { SetAllowPrivateNetworkAccess(false) })

	_, err := newHTTPClient(5 * time.Second).Get(server.URL)
	require.Error(t, err, "request to loopback should be blocked by the SSRF guard")
	assert.Contains(t, err.Error(), "ssrf guard")

	// Opt-out: the same request succeeds when private access is allowed.
	SetAllowPrivateNetworkAccess(true)
	resp, err := newHTTPClient(5 * time.Second).Get(server.URL)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	assert.Equal(t, http.StatusOK, resp.StatusCode)
}
