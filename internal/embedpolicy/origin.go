// Package embedpolicy normalizes browser Origin patterns and derives strict CSP frame-ancestors headers
// for multi-channel widget and iframe embedding.
package embedpolicy

import (
	"fmt"
	"net"
	"net/url"
	"strings"
)

// NormalizeOrigin parses and canonicalizes an HTTP(S) Origin string without path, query, fragment, or userinfo.
func NormalizeOrigin(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery ||
		strings.Contains(raw, "#") || strings.ContainsAny(u.Host, " \t\r\n'\";,*\\") {
		return "", fmt.Errorf("invalid origin pattern %q", raw)
	}
	host := strings.ToLower(u.Host)
	if (u.Scheme == "https" && u.Port() == "443") || (u.Scheme == "http" && u.Port() == "80") {
		host = strings.ToLower(u.Hostname())
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
	}
	return u.Scheme + "://" + host, nil
}

// NormalizePattern validates an exact Origin, a subdomain wildcard (*.example.com[:port]), or "*" (dev only).
func NormalizePattern(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "*" {
		return raw, nil
	}
	if strings.HasPrefix(raw, "*.") {
		rest := strings.TrimPrefix(raw, "*.")
		if rest == "" || strings.ContainsAny(rest, "*/?#\\ \t\r\n'\";,") {
			return "", fmt.Errorf("invalid origin pattern %q", raw)
		}
		origin, err := NormalizeOrigin("https://" + rest)
		if err != nil {
			return "", fmt.Errorf("invalid origin pattern %q", raw)
		}
		u, _ := url.Parse(origin)
		if net.ParseIP(u.Hostname()) != nil {
			return "", fmt.Errorf("wildcard IP origin is not allowed: %q", raw)
		}
		original, _ := url.Parse("https://" + rest)
		return "*." + strings.ToLower(original.Host), nil
	}
	return NormalizeOrigin(raw)
}

// Allows reports whether origin satisfies any pattern in patterns.
// Empty pattern lists fail closed (return false).
func Allows(origin string, patterns []string) bool {
	if len(patterns) == 0 {
		return false
	}
	normalized, err := NormalizeOrigin(origin)
	if err != nil {
		return false
	}
	u, _ := url.Parse(normalized)
	port := effectivePort(u)

	for _, raw := range patterns {
		pattern, err := NormalizePattern(raw)
		if err != nil {
			continue
		}
		if pattern == "*" || pattern == normalized {
			return true
		}
		if strings.HasPrefix(pattern, "*.") {
			wildcard, err := url.Parse("https://" + strings.TrimPrefix(pattern, "*."))
			if err != nil {
				continue
			}
			targetHost := strings.ToLower(u.Hostname())
			wildHost := strings.ToLower(wildcard.Hostname())
			if strings.HasSuffix(targetHost, "."+wildHost) &&
				(wildcard.Port() == "" || wildcard.Port() == port) {
				return true
			}
		}
	}
	return false
}

// FrameAncestors compiles patterns into a CSP frame-ancestors directive.
// Always permits 'self' for Desk same-origin live previews, and fails closed to "frame-ancestors 'none'"
// when no valid patterns are configured.
func FrameAncestors(patterns []string) string {
	sources := make([]string, 0, len(patterns))
	for _, raw := range patterns {
		pattern, err := NormalizePattern(raw)
		if err != nil {
			continue
		}
		if pattern == "*" {
			return "frame-ancestors *"
		}
		if strings.HasPrefix(pattern, "*.") {
			u, _ := url.Parse("https://" + strings.TrimPrefix(pattern, "*."))
			host := pattern
			if u.Port() == "" {
				host += ":*"
			}
			sources = append(sources, "http://"+host, "https://"+host)
		} else {
			sources = append(sources, pattern)
		}
	}
	if len(sources) == 0 {
		return "frame-ancestors 'none'"
	}
	return "frame-ancestors 'self' " + strings.Join(sources, " ")
}

func effectivePort(u *url.URL) string {
	if u == nil {
		return ""
	}
	if p := u.Port(); p != "" {
		return p
	}
	if u.Scheme == "https" {
		return "443"
	}
	if u.Scheme == "http" {
		return "80"
	}
	return ""
}
