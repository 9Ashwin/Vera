// Package netguard enforces centralized outbound URL/IP SSRF policies,
// DNS-pinned dialing, redirect validation, and trusted-proxy client IP extraction.
package netguard

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	defaultDialTimeout  = 5 * time.Second
	defaultHTTPTimeout  = 15 * time.Second
	defaultMaxRedirects = 5
)

var (
	// ErrEmptyURL indicates an empty outbound target URL.
	ErrEmptyURL = errors.New("netguard: target URL is required")
	// ErrInvalidURL indicates a malformed or non-absolute outbound target URL.
	ErrInvalidURL = errors.New("netguard: target URL must be absolute")
	// ErrInvalidScheme indicates a disallowed URL scheme under the active Policy.
	ErrInvalidScheme = errors.New("netguard: URL scheme is not allowed")
	// ErrInvalidHost indicates a missing URL hostname.
	ErrInvalidHost = errors.New("netguard: URL hostname is required")
	// ErrDNSLookupFailed indicates DNS resolution failed or yielded zero addresses.
	ErrDNSLookupFailed = errors.New("netguard: unable to resolve target hostname")
	// ErrSSRFBlocked indicates a target host or resolved IP violates SSRF policy.
	ErrSSRFBlocked = errors.New("netguard: blocked target host or IP")
	// ErrTooManyRedirects indicates redirect count exceeded Policy.MaxRedirects.
	ErrTooManyRedirects = errors.New("netguard: too many redirects")
)

var cgnatPrefix = netip.MustParsePrefix("100.64.0.0/10")

// Policy configures outbound URL, IP, DNS, redirect, and dialing constraints.
type Policy struct {
	Schemes             []string
	AllowPrivate        bool
	AllowLocalHostnames bool
	ResolveDNS          bool
	MaxRedirects        int
	DialTimeout         time.Duration
	WrapError           func(code string, err error) error
}

// PublicHTTP allows http/https to public routable IPs with DNS pinning and redirect checks.
var PublicHTTP = Policy{
	Schemes:      []string{"http", "https"},
	ResolveDNS:   true,
	MaxRedirects: defaultMaxRedirects,
	DialTimeout:  defaultDialTimeout,
}

// PublicHTTPS allows https-only requests to public routable IPs with DNS pinning and redirect checks.
var PublicHTTPS = Policy{
	Schemes:      []string{"https"},
	ResolveDNS:   true,
	MaxRedirects: defaultMaxRedirects,
	DialTimeout:  defaultDialTimeout,
}

// PublicHTTPSNoDNS validates https-only URLs and literal IPs without performing synchronous DNS lookup.
var PublicHTTPSNoDNS = Policy{
	Schemes:      []string{"https"},
	ResolveDNS:   false,
	MaxRedirects: defaultMaxRedirects,
	DialTimeout:  defaultDialTimeout,
}

// PublicWS allows ws/wss connections to public routable IPs with DNS pinning.
var PublicWS = Policy{
	Schemes:     []string{"ws", "wss"},
	ResolveDNS:  true,
	DialTimeout: defaultDialTimeout,
}

// BlockMetadata returns an http/https Policy that always blocks cloud metadata,
// link-local, multicast, and unspecified addresses while optionally permitting
// private/loopback targets for development or local integration environments.
func BlockMetadata(allowPrivate bool) Policy {
	return Policy{
		Schemes:             []string{"http", "https"},
		AllowPrivate:        allowPrivate,
		AllowLocalHostnames: allowPrivate,
		ResolveDNS:          true,
		MaxRedirects:        defaultMaxRedirects,
		DialTimeout:         defaultDialTimeout,
	}
}

// ValidatePublicIP rejects loopback, private RFC1918, link-local (including 169.254.169.254),
// CGNAT, multicast, unspecified, and IPv6 ULA addresses.
func ValidatePublicIP(ip net.IP) error {
	return ValidateIP(ip, PublicHTTP)
}

// ValidateIP checks ip against policy, always rejecting link-local/metadata,
// multicast, and unspecified addresses regardless of AllowPrivate.
func ValidateIP(ip net.IP, policy Policy) error {
	if ip == nil {
		return fmt.Errorf("%w: empty IP address", ErrSSRFBlocked)
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return fmt.Errorf("%w: invalid IP address", ErrSSRFBlocked)
	}
	addr = addr.Unmap()

	if addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsInterfaceLocalMulticast() ||
		addr.IsUnspecified() {
		return fmt.Errorf("%w: blocked link-local or special-use IP address %s", ErrSSRFBlocked, addr.String())
	}

	if !policy.AllowPrivate {
		if addr.IsLoopback() || addr.IsPrivate() || cgnatPrefix.Contains(addr) {
			return fmt.Errorf("%w: blocked non-public IP address %s", ErrSSRFBlocked, addr.String())
		}
	}
	return nil
}

// ValidateURL parses rawURL and verifies scheme, hostname, and resolved IPs against policy.
func ValidateURL(ctx context.Context, rawURL string, policy Policy) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, ErrEmptyURL
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || !parsed.IsAbs() {
		return nil, fmt.Errorf("%w: URL must be absolute", ErrInvalidURL)
	}

	schemes := policy.Schemes
	if len(schemes) == 0 {
		schemes = PublicHTTP.Schemes
	}
	scheme := strings.ToLower(parsed.Scheme)
	if !slices.Contains(schemes, scheme) {
		return nil, fmt.Errorf("%w: scheme %q not in %v", ErrInvalidScheme, scheme, schemes)
	}

	host := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
	if host == "" {
		return nil, ErrInvalidHost
	}
	if !policy.AllowLocalHostnames && isLocalHostname(host) {
		return nil, fmt.Errorf("%w: local or internal hostnames are not allowed", ErrSSRFBlocked)
	}

	if ip := net.ParseIP(host); ip != nil {
		if err := ValidateIP(ip, policy); err != nil {
			return nil, err
		}
		return parsed, nil
	}

	if policy.ResolveDNS {
		ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil || len(ips) == 0 {
			return nil, fmt.Errorf("%w: %s", ErrDNSLookupFailed, host)
		}
		for _, ipa := range ips {
			if err := ValidateIP(ipa.IP, policy); err != nil {
				return nil, err
			}
		}
	}
	return parsed, nil
}

// NewDialContext returns a DialContext function that validates all resolved IPs against
// policy at dial time and pins the connection to the validated address to prevent DNS rebinding.
func NewDialContext(policy Policy) func(ctx context.Context, network, addr string) (net.Conn, error) {
	dialer := &net.Dialer{
		Timeout: cmp.Or(policy.DialTimeout, defaultDialTimeout),
	}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		lowerHost := strings.ToLower(strings.TrimSpace(host))
		if !policy.AllowLocalHostnames && isLocalHostname(lowerHost) {
			return nil, wrapPolicyErr(policy, "ssrf_blocked", fmt.Errorf("%w: local or internal hostnames are not allowed", ErrSSRFBlocked))
		}

		if ip := net.ParseIP(lowerHost); ip != nil {
			if err := ValidateIP(ip, policy); err != nil {
				return nil, wrapPolicyErr(policy, "ssrf_blocked", err)
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		}

		ips, err := net.DefaultResolver.LookupIPAddr(ctx, lowerHost)
		if err != nil || len(ips) == 0 {
			return nil, fmt.Errorf("%w: resolve %s: %w", ErrDNSLookupFailed, host, err)
		}
		var safeIP net.IP
		for _, ipa := range ips {
			if err := ValidateIP(ipa.IP, policy); err != nil {
				return nil, wrapPolicyErr(policy, "ssrf_blocked", err)
			}
			if safeIP == nil {
				safeIP = ipa.IP
			}
		}
		return dialer.DialContext(ctx, network, net.JoinHostPort(safeIP.String(), port))
	}
}

// NewHTTPClient builds an *http.Client that disables ambient HTTP proxies, enforces policy
// at dial time against DNS rebinding, and re-validates every HTTP redirect hop.
func NewHTTPClient(policy Policy, timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = defaultHTTPTimeout
	}
	maxRedirects := cmp.Or(policy.MaxRedirects, defaultMaxRedirects)
	// Redirect URLs should validate scheme/host/IPs even if the caller allowed ResolveDNS=false initially.
	redirectPolicy := policy
	redirectPolicy.ResolveDNS = true

	transport := &http.Transport{
		Proxy:       nil,
		DialContext: NewDialContext(redirectPolicy),
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return wrapPolicyErr(policy, "too_many_redirects", ErrTooManyRedirects)
			}
			if _, err := ValidateURL(req.Context(), req.URL.String(), redirectPolicy); err != nil {
				return wrapPolicyErr(policy, "ssrf_blocked", err)
			}
			return nil
		},
	}
}

func isLocalHostname(host string) bool {
	return host == "localhost" ||
		strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") ||
		strings.HasSuffix(host, ".localhost")
}

func wrapPolicyErr(policy Policy, code string, err error) error {
	if policy.WrapError != nil {
		return policy.WrapError(code, err)
	}
	return err
}
