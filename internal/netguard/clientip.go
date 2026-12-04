package netguard

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// DefaultTrustedProxies lists loopback and standard RFC1918/ULA proxy networks.
var DefaultTrustedProxies = []netip.Prefix{
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("fc00::/7"),
}

// ClientIP extracts the client IP from r while resisting X-Forwarded-For spoofing.
// X-Forwarded-For is consulted only when r.RemoteAddr is inside trusted (or DefaultTrustedProxies
// when trusted is empty), walking right to left and returning the first untrusted IP.
func ClientIP(r *http.Request, trusted ...netip.Prefix) string {
	if r == nil {
		return ""
	}
	peer := strings.TrimSpace(r.RemoteAddr)
	if host, _, err := net.SplitHostPort(peer); err == nil {
		peer = host
	}
	peer = strings.Trim(peer, "[]")
	peerAddr, err := netip.ParseAddr(peer)
	if err != nil {
		return peer
	}
	peerAddr = peerAddr.Unmap()

	proxies := trusted
	if len(proxies) == 0 {
		proxies = DefaultTrustedProxies
	}
	if !isTrustedProxy(peerAddr, proxies) {
		return peerAddr.String()
	}

	xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For"))
	if xff == "" {
		return peerAddr.String()
	}

	parts := strings.Split(xff, ",")
	var leftmostValid string
	for i := len(parts) - 1; i >= 0; i-- {
		cand := strings.Trim(strings.TrimSpace(parts[i]), "[]")
		addr, parseErr := netip.ParseAddr(cand)
		if parseErr != nil {
			continue
		}
		addr = addr.Unmap()
		leftmostValid = addr.String()
		if !isTrustedProxy(addr, proxies) {
			return addr.String()
		}
	}
	if leftmostValid != "" {
		return leftmostValid
	}
	return peerAddr.String()
}

func isTrustedProxy(addr netip.Addr, proxies []netip.Prefix) bool {
	for _, p := range proxies {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}
