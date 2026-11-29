package knowledge

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/db/sqlc"
)

const (
	maxURLFetchBytes = 2 << 20 // 2 MiB
	maxURLRedirects  = 5
	urlFetchTimeout  = 10 * time.Second
)

// ImportURLInput configures fetching a public web page and ingesting its readable content into the Knowledge Base.
type ImportURLInput struct {
	URL      string `json:"url"`
	Title    string `json:"title,omitempty"`
	Category string `json:"category,omitempty"`
	Slug     string `json:"slug,omitempty"`
}

// ValidatePublicIP rejects loopback, private RFC1918, link-local (including cloud metadata 169.254.169.254),
// CGNAT, multicast, unspecified, and IPv6 ULA addresses to prevent SSRF attacks.
func ValidatePublicIP(ip net.IP) error {
	if ip == nil {
		return errors.New("empty IP address")
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return errors.New("invalid IP address")
	}
	addr = addr.Unmap()
	if addr.IsLoopback() ||
		addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsUnspecified() ||
		addr.IsInterfaceLocalMulticast() {
		return fmt.Errorf("blocked non-public IP address: %s", addr.String())
	}
	// Block CGNAT 100.64.0.0/10
	cgnat := netip.MustParsePrefix("100.64.0.0/10")
	if cgnat.Contains(addr) {
		return fmt.Errorf("blocked CGNAT IP address: %s", addr.String())
	}
	return nil
}

// ValidatePublicURL verifies rawURL uses http(s), is not targeting local/internal hostnames,
// and resolves exclusively to public routable IP addresses.
func ValidatePublicURL(ctx context.Context, rawURL string) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, apperror.BadRequest("empty_url", "URL is required")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || !parsed.IsAbs() {
		return nil, apperror.BadRequest("invalid_url", "URL must be an absolute http(s) URL")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, apperror.BadRequest("invalid_scheme", "only http and https URLs are supported")
	}
	host := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
	if host == "" {
		return nil, apperror.BadRequest("invalid_host", "URL hostname is required")
	}
	if host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".localhost") {
		return nil, apperror.BadRequest("ssrf_blocked", "local or internal hostnames are not allowed")
	}
	if ip := net.ParseIP(host); ip != nil {
		if err := ValidatePublicIP(ip); err != nil {
			return nil, apperror.BadRequest("ssrf_blocked", err.Error())
		}
		return parsed, nil
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		return nil, apperror.BadRequest("dns_lookup_failed", "unable to resolve target hostname")
	}
	for _, ipa := range ips {
		if err := ValidatePublicIP(ipa.IP); err != nil {
			return nil, apperror.BadRequest("ssrf_blocked", err.Error())
		}
	}
	return parsed, nil
}

func newSSRFSafeHTTPClient() *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	transport := &http.Transport{
		Proxy: nil, // Do not honor untrusted ambient proxies for public URL fetches.
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil || len(ips) == 0 {
				return nil, fmt.Errorf("resolve %s: %w", host, err)
			}
			var safeIP net.IP
			for _, ipa := range ips {
				if err := ValidatePublicIP(ipa.IP); err != nil {
					return nil, err
				}
				if safeIP == nil {
					safeIP = ipa.IP
				}
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(safeIP.String(), port))
		},
	}
	return &http.Client{
		Timeout:   urlFetchTimeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxURLRedirects {
				return errors.New("too many redirects")
			}
			if _, err := ValidatePublicURL(req.Context(), req.URL.String()); err != nil {
				return err
			}
			return nil
		},
	}
}

var (
	reNoiseBlocks = regexp.MustCompile(`(?is)<(script|style|noscript|svg|nav|footer|header|iframe|form)[^>]*>.*?</(script|style|noscript|svg|nav|footer|header|iframe|form)>`)
	reTitleTag    = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	reHeadingOpen = regexp.MustCompile(`(?is)<h([1-4])[^>]*>(.*?)</h[1-4]>`)
	reListItem    = regexp.MustCompile(`(?is)<li[^>]*>(.*?)</li>`)
	reBlockEnd    = regexp.MustCompile(`(?is)</(p|div|section|article|tr|blockquote|br|hr)[^>]*>|<br\s*/?>`)
	reAllTags     = regexp.MustCompile(`(?s)<[^>]+>`)
	reMultiBlank  = regexp.MustCompile(`\n{3,}`)
	reMultiSpace  = regexp.MustCompile(`[ \t]{2,}`)
)

// ExtractReadableMarkdown strips scripts/chrome from HTML and converts headings, lists, and paragraphs into clean Markdown.
func ExtractReadableMarkdown(rawHTML []byte, pageURL string) (string, string) {
	src := string(rawHTML)
	title := ""
	if m := reTitleTag.FindStringSubmatch(src); len(m) > 1 {
		title = strings.TrimSpace(html.UnescapeString(reAllTags.ReplaceAllString(m[1], "")))
	}

	cleaned := reNoiseBlocks.ReplaceAllString(src, "\n")
	cleaned = reHeadingOpen.ReplaceAllStringFunc(cleaned, func(match string) string {
		sub := reHeadingOpen.FindStringSubmatch(match)
		if len(sub) < 3 {
			return "\n"
		}
		level := 2
		switch sub[1] {
		case "1":
			level = 1
		case "3", "4":
			level = 3
		}
		inner := strings.TrimSpace(reAllTags.ReplaceAllString(sub[2], ""))
		if inner == "" {
			return "\n"
		}
		return "\n\n" + strings.Repeat("#", level) + " " + inner + "\n\n"
	})
	cleaned = reListItem.ReplaceAllStringFunc(cleaned, func(match string) string {
		sub := reListItem.FindStringSubmatch(match)
		if len(sub) < 2 {
			return "\n"
		}
		inner := strings.TrimSpace(reAllTags.ReplaceAllString(sub[1], ""))
		if inner == "" {
			return "\n"
		}
		return "\n- " + inner
	})
	cleaned = reBlockEnd.ReplaceAllString(cleaned, "\n")
	cleaned = reAllTags.ReplaceAllString(cleaned, " ")
	cleaned = html.UnescapeString(cleaned)
	cleaned = strings.ReplaceAll(cleaned, "\r\n", "\n")

	lines := strings.Split(cleaned, "\n")
	kept := make([]string, 0, len(lines))
	for _, ln := range lines {
		ln = strings.TrimSpace(reMultiSpace.ReplaceAllString(ln, " "))
		if ln != "" {
			kept = append(kept, ln)
		}
	}
	body := strings.TrimSpace(reMultiBlank.ReplaceAllString(strings.Join(kept, "\n\n"), "\n\n"))

	if title == "" {
		if u, err := url.Parse(pageURL); err == nil {
			title = cmp.Or(strings.Trim(u.Path, "/"), u.Host)
		}
		title = cmp.Or(title, "Imported Web Page")
	}

	if body != "" && pageURL != "" {
		body = fmt.Sprintf("> Source: %s\n\n%s", pageURL, body)
	}
	return title, body
}

// ImportFromURL fetches a public web page (with SSRF protection), extracts readable Markdown,
// and ingests it into the workspace Knowledge Base with full chunking, embeddings, and revision history.
func (s *Service) ImportFromURL(ctx context.Context, actor auth.Principal, in ImportURLInput) (sqlc.KnowledgeDoc, error) {
	var parsedURL *url.URL
	var client *http.Client
	if s.urlHTTPClient != nil {
		// Test seam: allow injecting a custom HTTP client in unit/integration tests while still validating http(s) scheme.
		u, err := url.Parse(strings.TrimSpace(in.URL))
		if err != nil || !u.IsAbs() || (u.Scheme != "http" && u.Scheme != "https") {
			return sqlc.KnowledgeDoc{}, apperror.BadRequest("invalid_url", "URL must be an absolute http(s) URL")
		}
		parsedURL = u
		client = s.urlHTTPClient
	} else {
		var err error
		parsedURL, err = ValidatePublicURL(ctx, in.URL)
		if err != nil {
			return sqlc.KnowledgeDoc{}, err
		}
		client = newSSRFSafeHTTPClient()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsedURL.String(), nil)
	if err != nil {
		return sqlc.KnowledgeDoc{}, apperror.BadRequest("invalid_url", "invalid URL")
	}
	req.Header.Set("User-Agent", "VeraKnowledgeBot/1.0 (+https://github.com/9Ashwin/Vera)")
	req.Header.Set("Accept", "text/html,text/plain,text/markdown;q=0.9,*/*;q=0.1")

	resp, err := client.Do(req)
	if err != nil {
		return sqlc.KnowledgeDoc{}, apperror.BadRequest("fetch_failed", "无法抓取目标网页："+err.Error())
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return sqlc.KnowledgeDoc{}, apperror.BadRequest("fetch_failed", fmt.Sprintf("目标网页返回异常状态码 %d", resp.StatusCode))
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxURLFetchBytes+1))
	if err != nil {
		return sqlc.KnowledgeDoc{}, apperror.Internal("read fetched page", err)
	}
	if len(raw) > maxURLFetchBytes {
		raw = raw[:maxURLFetchBytes]
	}

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	var title, content string
	if strings.Contains(ct, "text/plain") || strings.Contains(ct, "text/markdown") {
		title = cmp.Or(strings.TrimSpace(in.Title), parsedURL.Host)
		content = fmt.Sprintf("> Source: %s\n\n%s", parsedURL.String(), strings.TrimSpace(string(raw)))
	} else {
		extractedTitle, extractedBody := ExtractReadableMarkdown(raw, parsedURL.String())
		title = cmp.Or(strings.TrimSpace(in.Title), extractedTitle)
		content = extractedBody
	}
	if strings.TrimSpace(content) == "" {
		return sqlc.KnowledgeDoc{}, apperror.BadRequest("empty_page", "未能从目标网页提取到有效正文内容")
	}

	category := cmp.Or(strings.TrimSpace(in.Category), "网页知识")
	return s.UpsertDocumentFull(ctx, actor, UpsertDocumentInput{
		Title:    title,
		Slug:     strings.TrimSpace(in.Slug),
		Content:  content,
		Category: category,
		FileType: "web_url",
		DocKind:  "policy",
	})
}
