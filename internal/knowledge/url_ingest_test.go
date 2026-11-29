package knowledge

import (
	"context"
	"net"
	"strings"
	"testing"
)

func TestValidatePublicIPAndURLSSRF(t *testing.T) {
	blockedIPs := []string{
		"127.0.0.1",
		"10.0.0.1",
		"172.16.0.1",
		"192.168.1.1",
		"169.254.169.254", // cloud metadata
		"100.64.0.1",      // CGNAT
		"::1",
		"fc00::1",
		"fe80::1",
	}
	for _, raw := range blockedIPs {
		if err := ValidatePublicIP(net.ParseIP(raw)); err == nil {
			t.Fatalf("expected SSRF guard to block IP %s", raw)
		}
	}

	if err := ValidatePublicIP(net.ParseIP("93.184.216.34")); err != nil {
		t.Fatalf("expected public IP to pass, got %v", err)
	}

	blockedURLs := []string{
		"file:///etc/passwd",
		"http://localhost:8088/healthz",
		"http://127.0.0.1:5433/",
		"http://169.254.169.254/latest/meta-data/",
		"http://service.internal/admin",
	}
	for _, u := range blockedURLs {
		if _, err := ValidatePublicURL(context.Background(), u); err == nil {
			t.Fatalf("expected SSRF guard to block URL %s", u)
		}
	}
}

func TestExtractReadableMarkdown(t *testing.T) {
	sample := `<!doctype html>
<html>
<head>
  <title>帮助中心 - 运费险说明</title>
  <style>.hidden { display: none; }</style>
</head>
<body>
  <nav>首页 | 登录 | 注册</nav>
  <main>
    <h1>退货运费险赔付规则</h1>
    <p>退货物流被商家签收后，保险公司将在 72 小时内自动理赔首重运费。</p>
    <ul>
      <li>首重最高补贴 12 元</li>
      <li>极速退款用户同样适用</li>
    </ul>
  </main>
  <script>alert("xss")</script>
  <footer>Copyright 2026</footer>
</body>
</html>`

	title, md := ExtractReadableMarkdown([]byte(sample), "https://help.example.com/shipping-insurance")
	if title != "帮助中心 - 运费险说明" {
		t.Fatalf("unexpected title: %q", title)
	}
	if !strings.Contains(md, "# 退货运费险赔付规则") || !strings.Contains(md, "- 首重最高补贴 12 元") {
		t.Fatalf("expected heading & list preserved in markdown, got:\n%s", md)
	}
	if strings.Contains(md, "alert(") || strings.Contains(md, "Copyright 2026") || strings.Contains(md, "首页 | 登录") {
		t.Fatalf("expected script/nav/footer stripped, got:\n%s", md)
	}
}
