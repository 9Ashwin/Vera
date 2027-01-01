package knowledge

import (
	"context"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/9Ashwin/vera/internal/config"
	internaldb "github.com/9Ashwin/vera/internal/db"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/ecommerce"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestProductKnowledgeDocumentsBuildCanonicalLocalePairs(t *testing.T) {
	t.Parallel()

	catalog := ecommerce.CanonicalCatalog()
	zhDocs := ProductKnowledgeDocuments("zh")
	enDocs := ProductKnowledgeDocuments("en")
	if len(zhDocs) != len(catalog) || len(enDocs) != len(catalog) {
		t.Fatalf("doc counts = %d zh / %d en, want %d each", len(zhDocs), len(enDocs), len(catalog))
	}

	zhBySKU := make(map[string]ProductKnowledgeDocument, len(zhDocs))
	enBySKU := make(map[string]ProductKnowledgeDocument, len(enDocs))
	seenSlugs := make(map[string]bool, len(zhDocs)+len(enDocs))
	for _, doc := range zhDocs {
		zhBySKU[doc.SKU] = doc
		if seenSlugs[doc.Slug] {
			t.Errorf("duplicate slug %q", doc.Slug)
		}
		seenSlugs[doc.Slug] = true
	}
	for _, doc := range enDocs {
		enBySKU[doc.SKU] = doc
		if seenSlugs[doc.Slug] {
			t.Errorf("duplicate slug %q", doc.Slug)
		}
		seenSlugs[doc.Slug] = true
	}

	zhHeadings := []string{"## 核心卖点", "## 适用场景与人群", "## 规格参数", "## 兼容性与使用注意", "## 与同类产品的差异与取舍", "## 质保与退换说明", "## 常见问题"}
	enHeadings := []string{"## Key Selling Points", "## Use Cases & Audience", "## Specifications & Catalog Facts", "## Compatibility & Usage Notes", "## Differences & Trade-offs", "## Warranty & Returns", "## FAQ"}

	for _, item := range catalog {
		zh, ok := zhBySKU[item.SKU]
		if !ok {
			t.Fatalf("missing zh doc for %s", item.SKU)
		}
		en, ok := enBySKU[item.SKU]
		if !ok {
			t.Fatalf("missing en doc for %s", item.SKU)
		}
		lowerSKU := strings.ToLower(item.SKU)
		if zh.Slug != "product-"+lowerSKU {
			t.Errorf("%s zh slug = %q", item.SKU, zh.Slug)
		}
		if en.Slug != "en-product-"+lowerSKU {
			t.Errorf("%s en slug = %q", item.SKU, en.Slug)
		}
		if zh.Category != ProductKnowledgeCategoryZH || en.Category != ProductKnowledgeCategoryEN {
			t.Errorf("%s categories = %q / %q", item.SKU, zh.Category, en.Category)
		}
		if zh.DocKind != DocKindDocument || en.DocKind != DocKindDocument {
			t.Errorf("%s doc kinds = %q / %q, want %q", item.SKU, zh.DocKind, en.DocKind, DocKindDocument)
		}
		if !strings.Contains(zh.Title, item.ItemName) || !strings.Contains(zh.Title, "（"+item.SKU+"）") {
			t.Errorf("%s zh title %q missing product name or SKU", item.SKU, zh.Title)
		}
		enName := productEditorialBySKU[item.SKU].enName
		if !strings.Contains(en.Title, enName) || !strings.Contains(en.Title, "("+item.SKU+")") {
			t.Errorf("%s en title %q missing english product name or SKU", item.SKU, en.Title)
		}

		for locale, doc := range map[string]ProductKnowledgeDocument{"zh": zh, "en": en} {
			if doc.OwnerName == "" {
				t.Errorf("%s %s owner name is empty", item.SKU, locale)
			}
			if len(doc.SimilarQuestions) < 2 {
				t.Errorf("%s %s similar questions = %v", item.SKU, locale, doc.SimilarQuestions)
			}
			if !containsExact(doc.LinkedTools, productKnowledgeLinkedTool) {
				t.Errorf("%s %s linked tools = %v, want %q", item.SKU, locale, doc.LinkedTools, productKnowledgeLinkedTool)
			}
			if !strings.Contains(doc.ApplicableScope, item.SKU) {
				t.Errorf("%s %s scope %q missing SKU", item.SKU, locale, doc.ApplicableScope)
			}
			for _, alias := range []string{item.SKU, skuCore(item.SKU), item.ItemName, item.Category} {
				if !containsFold(doc.EntityAliases, alias) {
					t.Errorf("%s %s aliases %v missing %q", item.SKU, locale, doc.EntityAliases, alias)
				}
			}
			facts := []string{
				item.Subtitle,
				item.Description,
				item.WarrantyPolicy,
				item.Warehouse,
				item.ItemName,
				fmt.Sprintf("¥%.2f", item.PriceCNY),
				fmt.Sprintf("%d", item.Available),
				productKnowledgeLinkedTool,
			}
			facts = append(facts, item.Specs...)
			for _, fact := range facts {
				if !strings.Contains(doc.Content, fact) {
					t.Errorf("%s %s content missing canonical fact %q", item.SKU, locale, fact)
				}
			}
		}

		for _, heading := range zhHeadings {
			if !strings.Contains(zh.Content, heading) {
				t.Errorf("%s zh content missing heading %q", item.SKU, heading)
			}
		}
		for _, heading := range enHeadings {
			if !strings.Contains(en.Content, heading) {
				t.Errorf("%s en content missing heading %q", item.SKU, heading)
			}
		}
		if zh.Content == en.Content {
			t.Errorf("%s zh and en content must differ", item.SKU)
		}
		if n := utf8.RuneCountInString(zh.Content); n < 300 || n > 850 {
			t.Errorf("%s zh content runes = %d, want 300-850", item.SKU, n)
		}
		if n := len(strings.Fields(en.Content)); n < 250 || n > 800 {
			t.Errorf("%s en content words = %d, want 250-800", item.SKU, n)
		}
	}
}

func TestProductKnowledgeDocumentsLocaleAndFallback(t *testing.T) {
	t.Parallel()

	if got := ProductKnowledgeCategory("EN"); got != ProductKnowledgeCategoryEN {
		t.Errorf("ProductKnowledgeCategory(EN) = %q", got)
	}
	if got := ProductKnowledgeCategory("en-US"); got != ProductKnowledgeCategoryEN {
		t.Errorf("ProductKnowledgeCategory(en-US) = %q", got)
	}
	if got := ProductKnowledgeCategory("zh-CN"); got != ProductKnowledgeCategoryZH {
		t.Errorf("ProductKnowledgeCategory(zh-CN) = %q", got)
	}
	if got := ProductKnowledgeCategory(""); got != ProductKnowledgeCategoryZH {
		t.Errorf("ProductKnowledgeCategory(empty) = %q", got)
	}
	if cats := ProductKnowledgeCategories(); !containsExact(cats, ProductKnowledgeCategoryZH) || !containsExact(cats, ProductKnowledgeCategoryEN) {
		t.Errorf("ProductKnowledgeCategories = %v", cats)
	}

	docs := buildProductKnowledgeDocuments("en", []ecommerce.CatalogItem{{
		SKU:            "SKU-DEMO-01",
		ItemName:       "演示商品",
		PriceCNY:       12.5,
		Available:      3,
		Warehouse:      "测试仓",
		Subtitle:       "演示副标题",
		Description:    "演示描述",
		Category:       "living",
		Specs:          []string{"规格 A"},
		WarrantyPolicy: "演示质保",
	}})
	if len(docs) != 1 {
		t.Fatalf("fallback doc count = %d, want 1", len(docs))
	}
	doc := docs[0]
	if doc.SKU != "SKU-DEMO-01" || doc.Slug != "en-product-sku-demo-01" {
		t.Errorf("fallback identity = %q / %q", doc.SKU, doc.Slug)
	}
	if !strings.Contains(doc.Title, "SKU-DEMO-01") || !strings.Contains(doc.Title, "Product Details") {
		t.Errorf("fallback en title = %q", doc.Title)
	}
	if doc.Category != ProductKnowledgeCategoryEN || doc.OwnerName != productKnowledgeOwnerEN {
		t.Errorf("fallback category/owner = %q / %q", doc.Category, doc.OwnerName)
	}
	for _, fact := range []string{"¥12.50", "测试仓", "演示描述", "演示副标题", "演示质保", "规格 A", "query_product_catalog"} {
		if !strings.Contains(doc.Content, fact) {
			t.Errorf("fallback content missing %q", fact)
		}
	}
	for _, alias := range []string{"SKU-DEMO-01", "SKU-DEMO-01", "演示商品", "living"} {
		if !containsFold(doc.EntityAliases, alias) {
			t.Errorf("fallback aliases %v missing %q", doc.EntityAliases, alias)
		}
	}
	if len(doc.SimilarQuestions) == 0 {
		t.Errorf("fallback similar questions empty")
	}
	if got := buildProductKnowledgeDocuments("zh", nil); len(got) != 0 {
		t.Errorf("nil catalog docs = %d, want 0", len(got))
	}
}

func TestFilterProductHitsBySKU(t *testing.T) {
	t.Parallel()

	ancDoc, kbDoc, coffeeDoc, aromaDoc, watchDoc := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	ancC1, ancC2, ancC3 := uuid.New(), uuid.New(), uuid.New()
	kbC1, coffeeC1, aromaC1, watchC1 := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	ancHit := SearchHit{
		ChunkID: ancC1,
		DocID:   ancDoc,
		Title:   "无线降噪耳机 Pro（SKU-ANC-PRO）商品详情",
		Slug:    "product-sku-anc-pro",
		Content: "Aliases: SKU-ANC-PRO, ANC-PRO, 无线降噪耳机 Pro\n核心卖点 42dB 混合降噪 48 小时续航",
		Score:   9.5,
	}
	hits := []SearchHit{
		ancHit,
		{
			ChunkID: kbC1,
			DocID:   kbDoc,
			Title:   "机械键盘 87 键",
			Slug:    "product-sku-kb-87",
			Content: "Aliases: SKU-KB-87, KB-87, 机械键盘 87 键\n三模热插拔",
			Score:   9.0,
		},
		{
			ChunkID: coffeeC1,
			DocID:   coffeeDoc,
			Title:   "便携咖啡机商品详情",
			Slug:    "product-gift",
			Content: "Aliases: SKU-COFFEE-MINI, COFFEE-MINI, 便携咖啡机\n20 Bar 高压萃取",
			Score:   8.8,
		},
		{
			ChunkID: aromaC1,
			DocID:   aromaDoc,
			Title:   "限定礼盒",
			Slug:    "product-gift",
			Content: "Aliases: SKU-AROMA-BOX6, AROMA-BOX6, 限定香薰礼盒套装（6 件装）\n6×50ml",
			Score:   8.5,
		},
		{
			ChunkID: ancC2,
			DocID:   ancDoc,
			Title:   "无线降噪耳机 Pro（SKU-ANC-PRO）商品详情",
			Slug:    "product-sku-anc-pro",
			Content: "Aliases: SKU-ANC-PRO, ANC-PRO, 无线降噪耳机 Pro\n续航 48 小时",
			Score:   9.2,
		},
		{
			ChunkID: ancC3,
			DocID:   ancDoc,
			Title:   "无线降噪耳机 Pro（SKU-ANC-PRO）商品详情",
			Slug:    "product-sku-anc-pro",
			Content: "Aliases: SKU-ANC-PRO, ANC-PRO, 无线降噪耳机 Pro\n质保与退换",
			Score:   9.1,
		},
		ancHit,
		{
			ChunkID: watchC1,
			DocID:   watchDoc,
			Title:   "商品详情",
			Slug:    "watch-detail",
			Content: "旗舰智能手表 Ultra 钛金属表壳 100 米防水",
			Score:   8.0,
		},
	}

	t.Run("matches sku without prefix case-insensitively and caps per sku", func(t *testing.T) {
		got := filterProductHitsBySKU(hits, []string{"anc-pro"}, 2, 4)
		if len(got) != 2 {
			t.Fatalf("got %d hits, want 2: %+v", len(got), got)
		}
		for _, h := range got {
			if h.SKU != "SKU-ANC-PRO" {
				t.Errorf("hit sku = %q, want SKU-ANC-PRO", h.SKU)
			}
		}
		if got[0].ChunkID != ancC1 || got[1].ChunkID != ancC2 {
			t.Errorf("chunk order = %v / %v, want %v / %v", got[0].ChunkID, got[1].ChunkID, ancC1, ancC2)
		}
		if got[0].Title != ancHit.Title || got[0].Slug != ancHit.Slug || got[0].Content != ancHit.Content || got[0].Score != ancHit.Score {
			t.Errorf("projected hit fields mismatch: %+v", got[0])
		}
		if got[0].DocID != ancDoc {
			t.Errorf("doc id = %v, want %v", got[0].DocID, ancDoc)
		}
	})

	t.Run("matches slug content aliases and product name", func(t *testing.T) {
		cases := []struct {
			name      string
			skus      []string
			wantSKU   string
			wantChunk uuid.UUID
		}{
			{"slug match without sku in title", []string{"KB-87"}, "SKU-KB-87", kbC1},
			{"content alias match full sku", []string{"SKU-COFFEE-MINI"}, "SKU-COFFEE-MINI", coffeeC1},
			{"content alias match without prefix and spaces", []string{" aroma-box6 "}, "SKU-AROMA-BOX6", aromaC1},
			{"product name match", []string{"SKU-WATCH-ULTRA"}, "SKU-WATCH-ULTRA", watchC1},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				got := filterProductHitsBySKU(hits, tc.skus, 2, 4)
				if len(got) != 1 {
					t.Fatalf("got %d hits, want 1: %+v", len(got), got)
				}
				if got[0].SKU != tc.wantSKU || got[0].ChunkID != tc.wantChunk {
					t.Errorf("got sku/chunk = %q / %v, want %q / %v", got[0].SKU, got[0].ChunkID, tc.wantSKU, tc.wantChunk)
				}
			})
		}
	})

	t.Run("deduplicates repeated chunk ids", func(t *testing.T) {
		got := filterProductHitsBySKU(hits, []string{"SKU-ANC-PRO"}, 5, 8)
		if len(got) != 3 {
			t.Fatalf("got %d hits, want 3 unique chunks: %+v", len(got), got)
		}
		seen := map[uuid.UUID]bool{}
		for _, h := range got {
			if seen[h.ChunkID] {
				t.Errorf("duplicate chunk id %v", h.ChunkID)
			}
			seen[h.ChunkID] = true
		}
	})

	t.Run("deduplicates hits without chunk ids", func(t *testing.T) {
		zeroChunkHits := []SearchHit{
			{DocID: ancDoc, Title: "无线降噪耳机 Pro（SKU-ANC-PRO）", Slug: "product-sku-anc-pro", Content: "Aliases: SKU-ANC-PRO\n降噪续航", Score: 9.0},
			{DocID: ancDoc, Title: "无线降噪耳机 Pro（SKU-ANC-PRO）", Slug: "product-sku-anc-pro", Content: "Aliases: SKU-ANC-PRO\n降噪续航", Score: 8.0},
		}
		got := filterProductHitsBySKU(zeroChunkHits, []string{"SKU-ANC-PRO"}, 2, 4)
		if len(got) != 1 {
			t.Fatalf("got %d hits, want 1 after dedupe", len(got))
		}
	})

	t.Run("caps total results at max hits with hard ceiling eight", func(t *testing.T) {
		var many []SearchHit
		for i := range 5 {
			many = append(many, SearchHit{
				ChunkID: uuid.New(),
				DocID:   ancDoc,
				Title:   "无线降噪耳机 Pro（SKU-ANC-PRO）商品详情",
				Slug:    "product-sku-anc-pro",
				Content: fmt.Sprintf("Aliases: SKU-ANC-PRO\n段落 %d", i),
				Score:   float64(10 - i),
			})
		}
		for i := range 5 {
			many = append(many, SearchHit{
				ChunkID: uuid.New(),
				DocID:   kbDoc,
				Title:   "机械键盘 87 键（SKU-KB-87）商品详情",
				Slug:    "product-sku-kb-87",
				Content: fmt.Sprintf("Aliases: SKU-KB-87\n段落 %d", i),
				Score:   float64(9 - i),
			})
		}
		skus := []string{"SKU-ANC-PRO", "SKU-KB-87"}
		got := filterProductHitsBySKU(many, skus, 2, 10)
		if len(got) != 4 {
			t.Fatalf("got %d hits, want 4 (2 per sku)", len(got))
		}
		counts := map[string]int{}
		for _, h := range got {
			counts[h.SKU]++
		}
		if counts["SKU-ANC-PRO"] != 2 || counts["SKU-KB-87"] != 2 {
			t.Errorf("per-sku counts = %v, want 2 each", counts)
		}
		capped := filterProductHitsBySKU(many, skus, 2, 3)
		if len(capped) != 3 {
			t.Fatalf("got %d hits with maxHits=3, want 3", len(capped))
		}
		ceiling := filterProductHitsBySKU(many, skus, 5, 99)
		if len(ceiling) != maxProductKnowledgeTopK {
			t.Fatalf("got %d hits with maxHits=99, want hard ceiling %d", len(ceiling), maxProductKnowledgeTopK)
		}
	})

	t.Run("matches unknown sku tokens", func(t *testing.T) {
		customHits := []SearchHit{{
			ChunkID: uuid.New(),
			DocID:   uuid.New(),
			Title:   "自定义商品",
			Slug:    "custom-product",
			Content: "Aliases: SKU-CUSTOM-77, CUSTOM-77\n自定义说明",
			Score:   7.0,
		}}
		got := filterProductHitsBySKU(customHits, []string{"custom-77"}, 2, 4)
		if len(got) != 1 || got[0].SKU != "CUSTOM-77" {
			t.Fatalf("got %+v, want one CUSTOM-77 hit", got)
		}
		gotFull := filterProductHitsBySKU(customHits, []string{"sku-custom-77"}, 2, 4)
		if len(gotFull) != 1 || gotFull[0].SKU != "SKU-CUSTOM-77" {
			t.Fatalf("got %+v, want one SKU-CUSTOM-77 hit", gotFull)
		}
	})

	t.Run("returns empty non-nil slices for no candidates or no match", func(t *testing.T) {
		noCandidates := filterProductHitsBySKU(hits, nil, 2, 4)
		if noCandidates == nil || len(noCandidates) != 0 {
			t.Errorf("no candidates = %#v, want non-nil empty", noCandidates)
		}
		noHits := filterProductHitsBySKU(nil, []string{"SKU-ANC-PRO"}, 2, 4)
		if noHits == nil || len(noHits) != 0 {
			t.Errorf("no hits = %#v, want non-nil empty", noHits)
		}
		noMatch := filterProductHitsBySKU(hits, []string{"SKU-UNKNOWN-999"}, 2, 4)
		if noMatch == nil || len(noMatch) != 0 {
			t.Errorf("no match = %#v, want non-nil empty", noMatch)
		}
	})
}

func TestNormalizeProductKnowledgeTopK(t *testing.T) {
	t.Parallel()

	cases := []struct{ in, want int }{{-1, defaultProductKnowledgeTopK}, {0, defaultProductKnowledgeTopK}, {1, 1}, {4, 4}, {8, 8}, {9, maxProductKnowledgeTopK}, {100, maxProductKnowledgeTopK}}
	for _, tc := range cases {
		if got := normalizeProductKnowledgeTopK(tc.in); got != tc.want {
			t.Errorf("normalizeProductKnowledgeTopK(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}
	if defaultProductKnowledgeTopK < 3 || defaultProductKnowledgeTopK > 6 {
		t.Errorf("default topK = %d, want 3-6", defaultProductKnowledgeTopK)
	}
	if maxProductKnowledgeTopK != 8 {
		t.Errorf("max topK = %d, want 8", maxProductKnowledgeTopK)
	}
}

func TestSearchProductDetailsEmptyInputs(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	svc := NewService(nil, nil, nil)
	cases := []struct {
		name  string
		ws    uuid.UUID
		query string
		skus  []string
	}{
		{name: "blank query", ws: uuid.New(), query: "   ", skus: []string{"SKU-ANC-PRO"}},
		{name: "no candidate sku", ws: uuid.New(), query: "降噪耳机", skus: nil},
		{name: "blank candidate sku", ws: uuid.New(), query: "降噪耳机", skus: []string{" ", ""}},
		{name: "nil workspace", ws: uuid.Nil, query: "降噪耳机", skus: []string{"SKU-ANC-PRO"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hits, err := svc.SearchProductDetails(ctx, tc.ws, tc.query, tc.skus, 4)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if hits == nil || len(hits) != 0 {
				t.Fatalf("hits = %#v, want non-nil empty slice", hits)
			}
		})
	}

	var nilSvc *Service
	hits, err := nilSvc.SearchProductDetails(ctx, uuid.New(), "降噪耳机", []string{"SKU-ANC-PRO"}, 4)
	if err != nil {
		t.Fatalf("nil service unexpected error: %v", err)
	}
	if hits == nil || len(hits) != 0 {
		t.Fatalf("nil service hits = %#v, want non-nil empty slice", hits)
	}
}

var (
	productKnowledgeDBMigrateOnce sync.Once
	productKnowledgeDBMigrateErr  error
)

func TestProductKnowledgeSeedAndSearchPostgres(t *testing.T) {
	ctx := t.Context()
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	pgAddr := net.JoinHostPort(cfg.DBHost, strconv.Itoa(cfg.DBPort))
	conn, dialErr := net.DialTimeout("tcp", pgAddr, 500*time.Millisecond)
	if dialErr != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("CI requires PostgreSQL at %s: %v", pgAddr, dialErr)
		}
		t.Skipf("PostgreSQL unavailable at %s: %v", pgAddr, dialErr)
	}
	_ = conn.Close()

	productKnowledgeDBMigrateOnce.Do(func() {
		productKnowledgeDBMigrateErr = internaldb.Migrate(cfg.DatabaseURL())
	})
	if productKnowledgeDBMigrateErr != nil {
		t.Fatalf("internaldb.Migrate: %v", productKnowledgeDBMigrateErr)
	}

	pool, err := pgxpool.New(ctx, cfg.DatabaseURL())
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	defer pool.Close()

	queries := sqlc.New(pool)
	newWorkspace := func(t *testing.T, tag string) sqlc.Workspace {
		t.Helper()
		ws, err := queries.UpsertWorkspace(ctx, sqlc.UpsertWorkspaceParams{
			Slug: "product-knowledge-" + tag + "-" + uuid.NewString()[:8],
			Name: "Product Knowledge Test Workspace",
		})
		if err != nil {
			t.Fatalf("UpsertWorkspace: %v", err)
		}
		t.Cleanup(func() {
			_, _ = pool.Exec(context.Background(), "DELETE FROM product_knowledge_chunks WHERE workspace_id = $1", ws.ID)
			_, _ = pool.Exec(context.Background(), "DELETE FROM workspaces WHERE id = $1", ws.ID)
		})
		return ws
	}
	listChunks := func(t *testing.T, wsID uuid.UUID) []sqlc.ListProductKnowledgeChunksByWorkspaceRow {
		t.Helper()
		rows, err := queries.ListProductKnowledgeChunksByWorkspace(ctx, pgtype.UUID{Bytes: wsID, Valid: true})
		if err != nil {
			t.Fatalf("ListProductKnowledgeChunksByWorkspace: %v", err)
		}
		return rows
	}
	assertNoGenericDocs := func(t *testing.T, wsID uuid.UUID, wsArg pgtype.UUID) {
		t.Helper()
		docs, err := queries.ListKnowledgeDocsByWorkspace(ctx, wsArg)
		if err != nil {
			t.Fatalf("ListKnowledgeDocsByWorkspace: %v", err)
		}
		if len(docs) != 0 {
			t.Fatalf("product seed must not write generic knowledge_docs, got %d", len(docs))
		}
		var genericChunks int
		if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM knowledge_chunks WHERE workspace_id = $1", wsArg).Scan(&genericChunks); err != nil {
			t.Fatalf("count knowledge_chunks: %v", err)
		}
		if genericChunks != 0 {
			t.Fatalf("product seed must not write generic knowledge_chunks, got %d", genericChunks)
		}
	}
	chunkCountsForLocale := func(locale string) (int, map[string]int) {
		total := 0
		perSKU := map[string]int{}
		for _, doc := range ProductKnowledgeDocuments(locale) {
			n := len(buildIndexChunks(doc.Title, doc.Content, doc.DocKind, doc.SimilarQuestions, doc.EntityAliases, doc.ApplicableScope))
			total += n
			perSKU[doc.SKU] = n
		}
		return total, perSKU
	}
	assertSeededRows := func(t *testing.T, rows []sqlc.ListProductKnowledgeChunksByWorkspaceRow, wantTotal int, wantPerSKU map[string]int) {
		t.Helper()
		if len(rows) != wantTotal {
			t.Fatalf("product chunks = %d, want %d", len(rows), wantTotal)
		}
		gotPerSKU := map[string]int{}
		seenIndex := map[string]bool{}
		for _, row := range rows {
			gotPerSKU[row.Sku]++
			key := fmt.Sprintf("%s#%d", row.Sku, row.ChunkIndex)
			if seenIndex[key] {
				t.Errorf("duplicate chunk index %s", key)
			}
			seenIndex[key] = true
			if row.Title == "" || row.Slug == "" || row.Content == "" {
				t.Errorf("chunk %s missing title/slug/content", key)
			}
		}
		for sku, want := range wantPerSKU {
			if gotPerSKU[sku] != want {
				t.Errorf("sku %s chunks = %d, want %d", sku, gotPerSKU[sku], want)
			}
		}
	}
	assertRowsEqual := func(t *testing.T, before, after []sqlc.ListProductKnowledgeChunksByWorkspaceRow) {
		t.Helper()
		if len(before) != len(after) {
			t.Fatalf("chunk count changed on repeat seed: %d -> %d", len(before), len(after))
		}
		for i := range before {
			if before[i].ID != after[i].ID || before[i].Sku != after[i].Sku ||
				before[i].ChunkIndex != after[i].ChunkIndex || before[i].Content != after[i].Content ||
				before[i].Title != after[i].Title || before[i].Slug != after[i].Slug {
				t.Fatalf("chunk %d changed on repeat seed: %+v -> %+v", i, before[i], after[i])
			}
		}
	}
	assertHitsForSKU := func(t *testing.T, hits []ProductKnowledgeHit, wantSKU string) {
		t.Helper()
		if len(hits) == 0 {
			t.Fatalf("expected product detail hits for %s", wantSKU)
		}
		if len(hits) > productKnowledgePerSKULimit {
			t.Errorf("hits = %d, want <= %d per sku", len(hits), productKnowledgePerSKULimit)
		}
		for _, hit := range hits {
			if hit.SKU != wantSKU {
				t.Errorf("hit sku = %q, want %q", hit.SKU, wantSKU)
			}
			if hit.Title == "" || hit.Slug == "" || hit.Content == "" || hit.DocID == uuid.Nil || hit.ChunkID == uuid.Nil {
				t.Errorf("hit missing fields: %+v", hit)
			}
		}
	}
	assertHitsOnlyForAllowedSKU := func(t *testing.T, hits []ProductKnowledgeHit, allowedSKU string) {
		t.Helper()
		for _, hit := range hits {
			if hit.SKU != allowedSKU {
				t.Errorf("candidate filtering leaked sku %q, only %q allowed", hit.SKU, allowedSKU)
			}
		}
	}

	// Chinese locale workspace.
	zhWS := newWorkspace(t, "zh")
	zhID := uuid.UUID(zhWS.ID.Bytes)
	svc := NewService(pool, queries, nil)
	wantZhTotal, wantZhPerSKU := chunkCountsForLocale("zh")
	if wantZhTotal == 0 {
		t.Fatal("expected non-zero zh chunk count")
	}
	if err := svc.SeedProductKnowledge(ctx, zhID, "zh"); err != nil {
		t.Fatalf("SeedProductKnowledge zh: %v", err)
	}
	zhRows := listChunks(t, zhID)
	assertSeededRows(t, zhRows, wantZhTotal, wantZhPerSKU)
	assertNoGenericDocs(t, zhID, zhWS.ID)

	if err := svc.SeedProductKnowledge(ctx, zhID, "zh"); err != nil {
		t.Fatalf("SeedProductKnowledge zh repeat: %v", err)
	}
	assertRowsEqual(t, zhRows, listChunks(t, zhID))

	zhHits, err := svc.SearchProductDetails(ctx, zhID, "无线降噪耳机 Pro", []string{"anc-pro"}, 3)
	if err != nil {
		t.Fatalf("SearchProductDetails zh: %v", err)
	}
	assertHitsForSKU(t, zhHits, "SKU-ANC-PRO")

	kbHits, err := svc.SearchProductDetails(ctx, zhID, "机械键盘 87 键 三模热插拔", []string{"SKU-KB-87"}, 4)
	if err != nil {
		t.Fatalf("SearchProductDetails zh kb: %v", err)
	}
	assertHitsForSKU(t, kbHits, "SKU-KB-87")

	nonCandidateHits, err := svc.SearchProductDetails(ctx, zhID, "无线降噪耳机 Pro", []string{"SKU-KB-87"}, 4)
	if err != nil {
		t.Fatalf("SearchProductDetails zh candidate filter: %v", err)
	}
	assertHitsOnlyForAllowedSKU(t, nonCandidateHits, "SKU-KB-87")

	emptyHits, err := svc.SearchProductDetails(ctx, zhID, "降噪", nil, 4)
	if err != nil {
		t.Fatalf("SearchProductDetails no candidates: %v", err)
	}
	if emptyHits == nil || len(emptyHits) != 0 {
		t.Errorf("no candidates hits = %#v, want non-nil empty", emptyHits)
	}

	// English locale workspace.
	enWS := newWorkspace(t, "en")
	enID := uuid.UUID(enWS.ID.Bytes)
	wantEnTotal, wantEnPerSKU := chunkCountsForLocale("en")
	if err := svc.SeedProductKnowledge(ctx, enID, "en"); err != nil {
		t.Fatalf("SeedProductKnowledge en: %v", err)
	}
	enRows := listChunks(t, enID)
	assertSeededRows(t, enRows, wantEnTotal, wantEnPerSKU)
	assertNoGenericDocs(t, enID, enWS.ID)

	if err := svc.SeedProductKnowledge(ctx, enID, "en"); err != nil {
		t.Fatalf("SeedProductKnowledge en repeat: %v", err)
	}
	assertRowsEqual(t, enRows, listChunks(t, enID))

	enHits, err := svc.SearchProductDetails(ctx, enID, "Wireless Noise-Canceling Headphones Pro", []string{"SKU-ANC-PRO"}, 3)
	if err != nil {
		t.Fatalf("SearchProductDetails en: %v", err)
	}
	assertHitsForSKU(t, enHits, "SKU-ANC-PRO")

	enKBHits, err := svc.SearchProductDetails(ctx, enID, "mechanical keyboard hot-swap tri-mode", []string{"KB-87"}, 4)
	if err != nil {
		t.Fatalf("SearchProductDetails en kb: %v", err)
	}
	assertHitsForSKU(t, enKBHits, "SKU-KB-87")

	enFiltered, err := svc.SearchProductDetails(ctx, enID, "Wireless Noise-Canceling Headphones Pro", []string{"SKU-KB-87"}, 4)
	if err != nil {
		t.Fatalf("SearchProductDetails en candidate filter: %v", err)
	}
	assertHitsOnlyForAllowedSKU(t, enFiltered, "SKU-KB-87")
}

func containsExact(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

func containsFold(items []string, want string) bool {
	for _, item := range items {
		if strings.EqualFold(strings.TrimSpace(item), strings.TrimSpace(want)) {
			return true
		}
	}
	return false
}
