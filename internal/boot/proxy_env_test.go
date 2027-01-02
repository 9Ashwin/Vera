package boot

import (
	"errors"
	"slices"
	"testing"
)

func TestNormalizeProxyEnv(t *testing.T) {
	t.Run("rewrites loopback proxy vars inside container when host alias resolves", func(t *testing.T) {
		env := map[string]string{
			"HTTPS_PROXY": "http://127.0.0.1:7897",
			"http_proxy":  "http://localhost:7897",
			"ALL_PROXY":   "socks5://[::1]:1080",
			"HTTP_PROXY":  "http://proxy.internal:8080",
		}
		updated := normalizeProxyEnv(
			true,
			func(host string) error {
				if host != containerHostAlias {
					return errors.New("unexpected host")
				}
				return nil
			},
			func(k string) string { return env[k] },
			func(k, v string) error {
				env[k] = v
				return nil
			},
		)

		if got := env["HTTPS_PROXY"]; got != "http://host.docker.internal:7897" {
			t.Fatalf("HTTPS_PROXY = %q, want http://host.docker.internal:7897", got)
		}
		if got := env["http_proxy"]; got != "http://host.docker.internal:7897" {
			t.Fatalf("http_proxy = %q, want http://host.docker.internal:7897", got)
		}
		if got := env["ALL_PROXY"]; got != "socks5://host.docker.internal:1080" {
			t.Fatalf("ALL_PROXY = %q, want socks5://host.docker.internal:1080", got)
		}
		if got := env["HTTP_PROXY"]; got != "http://proxy.internal:8080" {
			t.Fatalf("non-loopback HTTP_PROXY unexpectedly mutated to %q", got)
		}
		for _, want := range []string{
			"HTTPS_PROXY=host.docker.internal:7897",
			"http_proxy=host.docker.internal:7897",
			"ALL_PROXY=host.docker.internal:1080",
		} {
			if !slices.Contains(updated, want) {
				t.Fatalf("updated = %v, missing %q", updated, want)
			}
		}
	})

	t.Run("no-op outside container", func(t *testing.T) {
		env := map[string]string{"HTTPS_PROXY": "http://127.0.0.1:7897"}
		updated := normalizeProxyEnv(
			false,
			func(string) error { return nil },
			func(k string) string { return env[k] },
			func(k, v string) error {
				env[k] = v
				return nil
			},
		)
		if len(updated) != 0 || env["HTTPS_PROXY"] != "http://127.0.0.1:7897" {
			t.Fatalf("expected no-op outside container, got updated=%v env=%v", updated, env)
		}
	})

	t.Run("no-op when host alias cannot resolve", func(t *testing.T) {
		env := map[string]string{"HTTPS_PROXY": "http://127.0.0.1:7897"}
		updated := normalizeProxyEnv(
			true,
			func(string) error { return errors.New("no such host") },
			func(k string) string { return env[k] },
			func(k, v string) error {
				env[k] = v
				return nil
			},
		)
		if len(updated) != 0 || env["HTTPS_PROXY"] != "http://127.0.0.1:7897" {
			t.Fatalf("expected no-op when host unresolvable, got updated=%v env=%v", updated, env)
		}
	})
}
