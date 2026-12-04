package embedpolicy

import "testing"

func TestNormalizeAndAllows(t *testing.T) {
	if _, err := NormalizePattern("https://shop.example.com/"); err != nil {
		t.Fatalf("expected valid https origin, got err: %v", err)
	}
	if got, err := NormalizePattern("https://shop.example.com:443/"); err != nil || got != "https://shop.example.com" {
		t.Fatalf("expected default port stripped, got (%q, %v)", got, err)
	}
	if _, err := NormalizePattern("https://shop.example.com/path"); err == nil {
		t.Fatal("expected error for origin containing path")
	}
	if _, err := NormalizePattern("*.192.168.1.1"); err == nil {
		t.Fatal("expected error for IP wildcard pattern")
	}

	patterns := []string{"https://shop.example.com", "*.app.example.com", "http://127.0.0.1:5173"}
	if !Allows("https://shop.example.com:443", patterns) {
		t.Fatal("expected exact origin with default port to match")
	}
	if !Allows("https://admin.app.example.com", patterns) {
		t.Fatal("expected subdomain wildcard to match")
	}
	if Allows("https://app.example.com", patterns) {
		t.Fatal("subdomain wildcard *.app.example.com must not match apex app.example.com")
	}
	if !Allows("http://127.0.0.1:5173", patterns) {
		t.Fatal("expected explicit localhost origin with port to match")
	}
	if Allows("https://evil.example.com", patterns) {
		t.Fatal("unexpected match for unlisted origin")
	}
	if Allows("https://shop.example.com", nil) {
		t.Fatal("empty pattern list must fail closed")
	}
}

func TestFrameAncestors(t *testing.T) {
	if got := FrameAncestors(nil); got != "frame-ancestors 'none'" {
		t.Fatalf("expected fail-closed CSP for empty list, got %q", got)
	}
	if got := FrameAncestors([]string{"invalid-no-scheme"}); got != "frame-ancestors 'none'" {
		t.Fatalf("expected fail-closed CSP for wholly invalid list, got %q", got)
	}
	if got := FrameAncestors([]string{"*"}); got != "frame-ancestors *" {
		t.Fatalf("expected wildcard CSP, got %q", got)
	}
	got := FrameAncestors([]string{"https://shop.example.com", "*.partner.example.com"})
	want := "frame-ancestors 'self' https://shop.example.com http://*.partner.example.com:* https://*.partner.example.com:*"
	if got != want {
		t.Fatalf("FrameAncestors got %q, want %q", got, want)
	}
}
