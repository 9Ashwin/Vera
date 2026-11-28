package knowledge

import (
	"math"
	"strings"
	"testing"
)

func TestParseUploadedFileCSVFAQ(t *testing.T) {
	raw := []byte("问题,答案\n运费险怎么赔付,退货签收后保险公司自动赔付首重最高 12 元。\n如何补开发票,收货后 24 小时内自助申请电子普票。")
	doc, err := ParseUploadedFile("faq.csv", raw)
	if err != nil {
		t.Fatalf("ParseUploadedFile csv: %v", err)
	}
	if doc.FileType != "csv" {
		t.Fatalf("expected csv, got %s", doc.FileType)
	}
	if !strings.Contains(doc.Content, "## 运费险怎么赔付") || !strings.Contains(doc.Content, "最高 12 元") {
		t.Fatalf("unexpected markdown output: %s", doc.Content)
	}
}

func TestLocalSemanticVectorBridgesSynonyms(t *testing.T) {
	q := localSemanticVector("包裹摔坏了还少了一个配件怎么办").Slice()
	damagedDoc := localSemanticVector("商品破损与少件理赔规则：签收后48小时内保留面单照片免费补发").Slice()
	invoiceDoc := localSemanticVector("电子发票与增值税专用发票开具规则：提供企业税号").Slice()

	simDamaged := cosine(q, damagedDoc)
	simInvoice := cosine(q, invoiceDoc)
	if simDamaged <= simInvoice || simDamaged < 0.35 {
		t.Fatalf("expected damaged doc similarity (%.3f) > invoice doc (%.3f) and >= 0.35", simDamaged, simInvoice)
	}
}

func cosine(a, b []float32) float64 {
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}
