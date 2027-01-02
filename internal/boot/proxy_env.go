package boot

import (
	"net"
	"net/url"
	"os"
	"strings"
)

const containerHostAlias = "host.docker.internal"

var proxyEnvVars = []string{
	"HTTP_PROXY",
	"HTTPS_PROXY",
	"ALL_PROXY",
	"http_proxy",
	"https_proxy",
	"all_proxy",
}

// NormalizeContainerProxyEnv rewrites loopback proxy URLs (127.0.0.1 / localhost / ::1)
// to host.docker.internal when Vera runs inside a container where the host alias resolves.
// Returns redacted "KEY=host:port" summaries of updated variables.
func NormalizeContainerProxyEnv() []string {
	return normalizeProxyEnv(
		runningInContainer(),
		func(host string) error {
			_, err := net.LookupHost(host)
			return err
		},
		os.Getenv,
		os.Setenv,
	)
}

func runningInContainer() bool {
	for _, marker := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(marker); err == nil {
			return true
		}
	}
	return false
}

func normalizeProxyEnv(
	inContainer bool,
	resolveHost func(string) error,
	getenv func(string) string,
	setenv func(string, string) error,
) []string {
	if !inContainer {
		return nil
	}
	if resolveHost(containerHostAlias) != nil {
		return nil
	}

	var updated []string
	for _, key := range proxyEnvVars {
		raw := strings.TrimSpace(getenv(key))
		if raw == "" {
			continue
		}
		parsed, err := url.Parse(raw)
		if err != nil || parsed.Host == "" {
			continue
		}
		if !isLoopbackHost(parsed.Hostname()) {
			continue
		}
		if port := parsed.Port(); port != "" {
			parsed.Host = net.JoinHostPort(containerHostAlias, port)
		} else {
			parsed.Host = containerHostAlias
		}
		if err := setenv(key, parsed.String()); err != nil {
			continue
		}
		updated = append(updated, key+"="+parsed.Host)
	}
	return updated
}

func isLoopbackHost(host string) bool {
	switch strings.ToLower(strings.TrimSpace(host)) {
	case "127.0.0.1", "localhost", "::1":
		return true
	default:
		return false
	}
}
