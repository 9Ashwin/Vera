package knowledge

import (
	"fmt"
	"strings"

	"github.com/9Ashwin/vera/internal/ecommerce"
)

func renderProductKnowledgeZH(item ecommerce.CatalogItem, copy productLocaleCopy) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "# %s（%s）商品详情\n", item.ItemName, item.SKU)
	writeProductBulletSection(&sb, "核心卖点", copy.sellingPoints)
	writeProductBulletSection(&sb, "适用场景与人群", copy.scenarios)
	sb.WriteString("\n## 规格参数\n")
	fmt.Fprintf(&sb, "- SKU：%s\n", item.SKU)
	fmt.Fprintf(&sb, "- 副标题：%s\n", item.Subtitle)
	fmt.Fprintf(&sb, "- 简介：%s\n", item.Description)
	fmt.Fprintf(&sb, "- 规格：%s\n", strings.Join(cleanStringSlice(item.Specs), "；"))
	fmt.Fprintf(&sb, "- 参考价：¥%.2f（实时以 query_product_catalog 为准）\n", item.PriceCNY)
	fmt.Fprintf(&sb, "- 参考库存：%d 件（实时以 query_product_catalog 为准）\n", item.Available)
	fmt.Fprintf(&sb, "- 发货仓：%s（实际发货仓以订单为准）\n", item.Warehouse)
	writeProductBulletSection(&sb, "兼容性与使用注意", copy.compatibility)
	writeProductBulletSection(&sb, "与同类产品的差异与取舍", copy.tradeoffs)
	sb.WriteString("\n## 质保与退换说明\n")
	fmt.Fprintf(&sb, "- 目录质保政策：%s\n", item.WarrantyPolicy)
	sb.WriteString("- 通用售后：签收 7 天内完好可退换；质量问题运费商家承担；超 500 元退款需审批。\n")
	sb.WriteString("\n## 常见问题\n")
	for _, qa := range copy.faq {
		fmt.Fprintf(&sb, "### Q: %s\nA: %s\n\n", qa.question, qa.answer)
	}
	return strings.TrimSpace(sb.String())
}

func renderProductKnowledgeEN(item ecommerce.CatalogItem, enName string, copy productLocaleCopy) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "# %s (%s) Product Details\n", enName, item.SKU)
	writeProductBulletSection(&sb, "Key Selling Points", copy.sellingPoints)
	writeProductBulletSection(&sb, "Use Cases & Audience", copy.scenarios)
	sb.WriteString("\n## Specifications & Catalog Facts\n")
	fmt.Fprintf(&sb, "- Product name (en): %s\n", enName)
	fmt.Fprintf(&sb, "- Catalog name (zh-CN): %s\n", item.ItemName)
	fmt.Fprintf(&sb, "- SKU: %s\n", item.SKU)
	fmt.Fprintf(&sb, "- Category: %s\n", item.Category)
	fmt.Fprintf(&sb, "- Catalog subtitle: %s\n", item.Subtitle)
	fmt.Fprintf(&sb, "- Catalog description: %s\n", item.Description)
	fmt.Fprintf(&sb, "- Catalog specs: %s\n", strings.Join(cleanStringSlice(item.Specs), "; "))
	fmt.Fprintf(&sb, "- Reference price: ¥%.2f (verify live price with query_product_catalog)\n", item.PriceCNY)
	fmt.Fprintf(&sb, "- Reference stock: %d units (verify live stock and availability with query_product_catalog)\n", item.Available)
	fmt.Fprintf(&sb, "- Warehouse: %s (actual dispatch warehouse and lead time follow the order)\n", item.Warehouse)
	writeProductBulletSection(&sb, "Compatibility & Usage Notes", copy.compatibility)
	writeProductBulletSection(&sb, "Differences & Trade-offs", copy.tradeoffs)
	sb.WriteString("\n## Warranty & Returns\n")
	fmt.Fprintf(&sb, "- Catalog warranty policy: %s\n", item.WarrantyPolicy)
	sb.WriteString("- General after-sales rule: 7-day no-reason return from delivery when the item is intact and resalable; merchant covers round-trip shipping for quality issues; refunds above ¥500 require human specialist approval. Current store policies prevail.\n")
	sb.WriteString("- Always verify live price, stock and listing status with query_product_catalog before ordering or recommending.\n")
	sb.WriteString("\n## FAQ\n")
	for _, qa := range copy.faq {
		fmt.Fprintf(&sb, "### Q: %s\nA: %s\n\n", qa.question, qa.answer)
	}
	return strings.TrimSpace(sb.String())
}

func writeProductBulletSection(sb *strings.Builder, heading string, bullets []string) {
	if len(bullets) == 0 {
		return
	}
	fmt.Fprintf(sb, "\n## %s\n", heading)
	for _, bullet := range bullets {
		if trimmed := strings.TrimSpace(bullet); trimmed != "" {
			fmt.Fprintf(sb, "- %s\n", trimmed)
		}
	}
}

type productKnowledgeQA struct {
	question string
	answer   string
}

type productLocaleCopy struct {
	sellingPoints    []string
	scenarios        []string
	compatibility    []string
	tradeoffs        []string
	faq              []productKnowledgeQA
	similarQuestions []string
}

type productEditorial struct {
	enName  string
	aliases []string
	zh      productLocaleCopy
	en      productLocaleCopy
}

func fallbackProductEditorial(item ecommerce.CatalogItem) productEditorial {
	zhSelling := []string{}
	if strings.TrimSpace(item.Subtitle) != "" {
		zhSelling = append(zhSelling, item.Subtitle)
	}
	if strings.TrimSpace(item.Description) != "" {
		zhSelling = append(zhSelling, item.Description)
	}
	if len(zhSelling) == 0 {
		zhSelling = append(zhSelling, "具体卖点请以商品目录与实时库存信息为准。")
	}
	return productEditorial{
		enName:  item.ItemName,
		aliases: []string{item.ItemName},
		zh: productLocaleCopy{
			sellingPoints:    zhSelling,
			scenarios:        []string{"适用于日常选购与售前咨询，请结合商品规格确认是否符合使用场景。"},
			compatibility:    []string{"请按商品说明与规格使用；价格、库存与上下架状态以 query_product_catalog 实时查询为准。"},
			tradeoffs:        []string{"可与目录中其他在售商品对比规格、价格与库存后选择。"},
			faq:              []productKnowledgeQA{{question: "价格和库存以什么为准？", answer: "以 query_product_catalog 实时查询结果为准。"}},
			similarQuestions: []string{fmt.Sprintf("%s 有什么卖点？", item.ItemName), fmt.Sprintf("%s 的规格和质保是什么？", item.ItemName)},
		},
		en: productLocaleCopy{
			sellingPoints:    []string{"See the live product catalog for current highlights and specifications."},
			scenarios:        []string{"For general pre-sales questions; confirm the specifications match your use case."},
			compatibility:    []string{"Use according to the product manual and specs; verify price, stock and availability with query_product_catalog."},
			tradeoffs:        []string{"Compare specifications, price and stock against other in-stock catalog items."},
			faq:              []productKnowledgeQA{{question: "Where do price and stock come from?", answer: "Live values returned by query_product_catalog."}},
			similarQuestions: []string{fmt.Sprintf("What are the key features of %s?", item.ItemName), fmt.Sprintf("What are the specs and warranty of %s?", item.ItemName)},
		},
	}
}

var productEditorialBySKU = map[string]productEditorial{
	"SKU-ANC-PRO": {
		enName:  "Wireless Noise-Canceling Headphones Pro",
		aliases: []string{"无线降噪耳机 Pro", "降噪耳机 Pro", "蓝牙降噪耳机", "头戴式降噪耳机", "ANC 耳机", "Wireless Noise-Canceling Headphones Pro", "ANC headphones", "noise canceling headphones", "over-ear headphones"},
		zh: productLocaleCopy{
			sellingPoints: []string{"42dB 混合主动降噪，通勤办公更安静。", "48 小时续航，快充 10 分钟听 4 小时。", "蓝牙 5.4 双设备连接与低延迟通透模式。", "轻量铝头梁配蛋白皮耳罩，久戴舒适。"},
			scenarios:     []string{"适合通勤差旅、办公学习等场景；推荐给重视降噪、续航与双设备的用户。"},
			compatibility: []string{"蓝牙 5.4 双设备连接、USB-C 充电；降噪/通透按场景切换。", "蛋白皮耳罩用干软布清洁，避免刮擦暴晒。"},
			tradeoffs:     []string{"参考价 ¥199.00，入门价位兼顾 42dB 降噪、48h 续航与双设备。", "头戴隔音续航更强但体积较大，重视轻便可对比其他款。"},
			faq: []productKnowledgeQA{
				{question: "能同时连手机和电脑吗？", answer: "支持，蓝牙 5.4 双设备可切换。"},
				{question: "续航和快充如何？", answer: "48 小时续航，快充 10 分钟听 4 小时。"},
				{question: "降噪与质保是什么？", answer: "42dB 降噪；7 天无理由退货与 1 年只换不修。"},
			},
			similarQuestions: []string{"无线降噪耳机 Pro 有什么卖点？", "SKU-ANC-PRO 降噪深度和续航怎么样？", "降噪耳机 Pro 支持双设备连接吗？", "无线降噪耳机 Pro 的质保和退换规则是什么？"},
		},
		en: productLocaleCopy{
			sellingPoints: []string{"42dB hybrid active noise cancellation cuts commute, travel and open-office noise.", "Up to 48 hours of combined battery life; USB-C fast charge adds 4 hours of listening in 10 minutes.", "Bluetooth 5.4 dual-device connection pairs a phone and a computer for quick switching.", "Lightweight anodized aluminum headband with skin-friendly protein leather earcups.", "Low-latency transparency mode keeps announcements and conversations clear without removing the headphones."},
			scenarios:     []string{"Daily commuting, rail and flight travel, focused office work, study and online meetings.", "Best for buyers who value noise-cancellation depth, long battery life, dual-device switching and over-ear comfort."},
			compatibility: []string{"Bluetooth 5.4 wireless connection with dual-device support; charges over USB-C.", "Switch between ANC and transparency modes by scenario; follow the bundled manual for button controls.", "Clean protein leather earcups with a soft dry cloth; avoid sharp objects and prolonged direct sunlight."},
			tradeoffs:     []string{"Catalog reference price ¥199.00 delivers 42dB ANC, 48-hour battery and dual-device pairing at an entry price.", "The over-ear design isolates sound and runs longer but is bulkier than in-ear models; compare other in-stock styles for ultra-light or sweat-proof workouts."},
			faq: []productKnowledgeQA{
				{question: "Can it connect to a phone and a laptop at the same time?", answer: "Yes, Bluetooth 5.4 dual-device connection supports switching between two paired devices."},
				{question: "What are the battery and fast-charge figures?", answer: "48 hours combined battery life; a 10-minute USB-C charge provides 4 hours of listening."},
				{question: "What are the ANC depth and warranty terms?", answer: "42dB hybrid ANC; 7-day no-reason return (unopened/intact packaging) and 1-year official replacement-only warranty."},
			},
			similarQuestions: []string{"What are the key features of the Wireless Noise-Canceling Headphones Pro?", "How good are the ANC and battery life of SKU-ANC-PRO?", "Do the ANC headphones Pro support dual-device connection?", "What is the warranty and return policy for the Wireless Noise-Canceling Headphones Pro?"},
		},
	},
	"SKU-WATCH-ULTRA": {
		enName:  "Flagship Smartwatch Ultra",
		aliases: []string{"旗舰智能手表 Ultra", "智能手表 Ultra", "智能手表", "运动手表", "钛金属手表", "Flagship Smartwatch Ultra", "smartwatch Ultra", "sports smartwatch", "titanium smartwatch", "GPS watch"},
		zh: productLocaleCopy{
			sellingPoints: []string{"航空钛金属机身配蓝宝石镜面，质感耐用。", "100 米专业防水，支持血氧与心率监测。", "L1+L5 双频五星定位与离线地图导航。", "14 天长续航。"},
			scenarios:     []string{"适合跑步骑行、登山游泳与日常健康监测；面向重视材质、GPS 与续航的用户。"},
			compatibility: []string{"支持 100m 防水，避免热水、桑拿与腐蚀液体，以说明书为准。", "离线地图需提前下载；健康数据仅供参考，不替代医疗诊断。"},
			tradeoffs:     []string{"参考价 ¥1299.00 定位旗舰，以预算换取钛金属、蓝宝石与双频 GPS。", "基础计步可对比其他在售款；追求材质与户外定位更适合本款。"},
			faq: []productKnowledgeQA{
				{question: "支持哪些运动与健康监测？", answer: "血氧心率监测、100m 防水与 L1+L5 双频定位。"},
				{question: "续航多久？", answer: "14 天。"},
				{question: "退款和质保怎么算？", answer: "7 天无理由退货、2 年延保及顺丰上门；超 500 元退款需审批。"},
			},
			similarQuestions: []string{"旗舰智能手表 Ultra 有哪些卖点？", "SKU-WATCH-ULTRA 防水和续航怎么样？", "智能手表 Ultra 支持离线地图和双频 GPS 吗？", "旗舰智能手表 Ultra 的质保和退款规则是什么？"},
		},
		en: productLocaleCopy{
			sellingPoints: []string{"One-piece aerospace-grade titanium body with a scratch-resistant sapphire glass lens.", "100m professional water resistance plus all-day blood oxygen and heart-rate monitoring.", "L1+L5 dual-band five-star positioning with offline map navigation.", "14-day battery life reduces charging frequency."},
			scenarios:     []string{"Running, cycling, hiking, swimming, travel, commuting and everyday health tracking.", "Best for buyers who value titanium and sapphire materials, dual-band GPS, water resistance and long battery life."},
			compatibility: []string{"Rated 100m professional water resistance; still avoid hot showers, saunas and corrosive liquids, and follow the manual.", "Dual-band GPS and offline maps suit outdoor routes; download offline maps before heading out.", "Blood oxygen and heart-rate data are for everyday wellness reference and are not medical diagnoses."},
			tradeoffs:     []string{"Catalog reference price ¥1299.00 positions it as a flagship: pay more for titanium, sapphire glass, dual-band GPS and 14-day battery life.", "For basic step tracking or a lighter entry experience, compare other in-stock styles; this model targets material quality and outdoor positioning."},
			faq: []productKnowledgeQA{
				{question: "Which sports and health features are supported?", answer: "All-day blood oxygen and heart-rate monitoring, 100m professional water resistance and L1+L5 dual-band five-star positioning."},
				{question: "What is the battery life?", answer: "Up to 14 days."},
				{question: "How do refunds and warranty work for this high-price item?", answer: "Catalog reference price ¥1299.00; 7-day no-reason return plus 2-year official extended warranty with SF Express pickup; refunds above ¥500 require human specialist approval."},
			},
			similarQuestions: []string{"What are the key features of the Flagship Smartwatch Ultra?", "How do water resistance and battery life look on SKU-WATCH-ULTRA?", "Does the Smartwatch Ultra support offline maps and dual-band GPS?", "What are the warranty and refund rules for the Flagship Smartwatch Ultra?"},
		},
	},
	"SKU-KB-87": {
		enName:  "87-Key Mechanical Keyboard",
		aliases: []string{"机械键盘 87 键", "87 键机械键盘", "机械键盘", "客制化键盘", "三模机械键盘", "铝坨坨键盘", "87-Key Mechanical Keyboard", "mechanical keyboard", "87-key keyboard", "hot-swappable keyboard", "tri-mode keyboard"},
		zh: productLocaleCopy{
			sellingPoints: []string{"CNC 阳极铝机身与 Gasket 结构，四层消音手感扎实。", "出厂润轴线性轴体与双色注塑 PBT 键帽。", "全键热插拔；有线/2.4G/蓝牙 5.1 三模，4000mAh 电池。", "87 键紧凑配列，为鼠标留出桌面空间。"},
			scenarios:     []string{"适合办公、编程与游戏；87 键无数字区，高频录入可考虑 104 键。"},
			compatibility: []string{"三模可切换多设备；换轴请断电并选兼容轴座轴体。", "铝机身较塑料键盘重，外带需权衡。"},
			tradeoffs:     []string{"CNC 铝机身、Gasket、三模与热插拔兼顾质感。", "铝机身质感好但更重；87 键省空间但无数字区。"},
			faq: []productKnowledgeQA{
				{question: "支持哪些连接？", answer: "有线/2.4G/蓝牙 5.1 三模，4000mAh 电池。"},
				{question: "能自己换轴吗？", answer: "支持全键热插拔，断电更换兼容轴即可。"},
				{question: "键帽和质保？", answer: "双色 PBT 键帽；7 天无理由退货与 1 年质保。"},
			},
			similarQuestions: []string{"机械键盘 87 键有什么卖点？", "SKU-KB-87 支持三模和热插拔吗？", "87 键机械键盘的手感和消音结构怎么样？", "机械键盘 87 键的质保和退换规则是什么？"},
		},
		en: productLocaleCopy{
			sellingPoints: []string{"CNC anodized aluminum body with gasket mount and four layers of sound-dampening filling for a solid, clean typing sound.", "Factory-lubed linear switches and double-shot PBT keycaps work out of the box and resist shine.", "Full-key hot-swap lets you install compatible switches.", "Wired, 2.4G and Bluetooth 5.1 tri-mode connectivity with a built-in 4000mAh battery.", "Compact 87-key layout saves desk space for mouse movement."},
			scenarios:     []string{"Desktop office work, coding, study and gaming; ideal for compact-layout, aluminum-build and switch-customization fans.", "The 87-key layout has no dedicated numeric keypad; confirm whether you need a full-size layout for heavy number entry."},
			compatibility: []string{"Supports wired, 2.4G and Bluetooth 5.1 tri-mode connections for switching across devices.", "Power off before hot-swapping switches and use compatible switch-pin specs; follow the manual for the exact procedure.", "The aluminum body is heavier than plastic keyboards; consider weight if you carry it daily."},
			tradeoffs:     []string{"Catalog reference price ¥359.00 combines CNC aluminum, gasket mount, tri-mode connectivity and full-key hot-swap.", "Compared with plastic-case keyboards, the aluminum body feels more solid but weighs more; 87 keys saves desk space but omits the numeric keypad."},
			faq: []productKnowledgeQA{
				{question: "Which connection modes are supported?", answer: "Wired, 2.4G and Bluetooth 5.1 tri-mode with a built-in 4000mAh battery."},
				{question: "Can I swap the switches myself?", answer: "Yes, full-key hot-swap supports compatible switches after powering off."},
				{question: "What keycaps and warranty are included?", answer: "Double-shot PBT keycaps; 7-day no-reason return and 1-year official switch and PCB warranty."},
			},
			similarQuestions: []string{"What are the key features of the 87-Key Mechanical Keyboard?", "Does SKU-KB-87 support tri-mode and hot-swap?", "How are the typing feel and sound dampening of the 87-key keyboard?", "What are the warranty and return rules for the 87-Key Mechanical Keyboard?"},
		},
	},
	"SKU-COFFEE-MINI": {
		enName:  "Portable Coffee Maker",
		aliases: []string{"便携咖啡机", "迷你咖啡机", "胶囊咖啡机", "户外咖啡机", "无线咖啡机", "咖啡机", "Portable Coffee Maker", "portable espresso maker", "capsule coffee maker", "travel coffee maker", "outdoor coffee maker"},
		zh: productLocaleCopy{
			sellingPoints: []string{"20 Bar 高压萃取，露营差旅也有绵密油脂。", "冷热双萃，冷水 3 分钟加热；兼容 Nespresso 胶囊与现磨咖啡粉。", "580g 轻量便携，不锈钢内胆与 USB-C 加热。"},
			scenarios:     []string{"适合露营、差旅与居家小空间的一人份咖啡；库存较少，购买前查 query_product_catalog。"},
			compatibility: []string{"胶囊需匹配 Nespresso；咖啡粉按说明填装压实。", "加热需 USB-C 供电，注意防烫；用后清洗内胆与出液口。"},
			tradeoffs:     []string{"参考价 ¥289.00，便携、两用萃取与 USB-C 加热。", "面向单人小份量；多人连续萃取建议台式机。"},
			faq: []productKnowledgeQA{
				{question: "支持哪些咖啡？", answer: "Nespresso 胶囊与现磨咖啡粉。"},
				{question: "没有插座能用吗？", answer: "支持冷热双萃，加热需 USB-C。"},
				{question: "萃取压力和质保？", answer: "20 Bar 萃取；7 天无理由退货、1 年泵体只换不修。"},
			},
			similarQuestions: []string{"便携咖啡机有什么卖点？", "SKU-COFFEE-MINI 支持胶囊和咖啡粉吗？", "咖啡机户外没电怎么加热？", "便携咖啡机的库存和质保怎么查？"},
		},
		en: productLocaleCopy{
			sellingPoints: []string{"20 Bar high-pressure extraction produces rich crema even while camping or traveling.", "Wireless hot and cold extraction: cold water heats in 3 minutes with no wall outlet needed for hot coffee.", "Works with Nespresso capsules and ground coffee for flexible brewing.", "580g lightweight body with a palm-sized stainless-steel inner chamber and USB-C heating."},
			scenarios:     []string{"Camping, RV trips, travel, office and small home spaces; ideal for single-serving espresso lovers.", "Catalog reference stock is 9 units and changes in real time; check query_product_catalog before purchase."},
			compatibility: []string{"Compatible with Nespresso capsules and ground coffee; follow the manual to load and tamp ground coffee, and use Nespresso-spec capsules.", "USB-C power is required for heating; prepare a suitable power source outdoors and mind hot surfaces.", "Clean the inner chamber and outlet after use to prevent coffee-oil residue from affecting flavor."},
			tradeoffs:     []string{"Catalog reference price ¥289.00 focuses on portability, capsule/ground dual use and USB-C heating for mobile use.", "The portable body is designed for single or personal servings; for large batches or many cups in a row, a home countertop machine fits better."},
			faq: []productKnowledgeQA{
				{question: "Which coffee formats are supported?", answer: "Nespresso capsules and ground coffee."},
				{question: "Can it work without a wall outlet?", answer: "Wireless hot and cold extraction with 3-minute cold-water heating; heating uses USB-C power."},
				{question: "What extraction pressure and warranty are offered?", answer: "20 Bar high-pressure extraction; 7-day no-reason return and 1-year pump replacement-only warranty."},
			},
			similarQuestions: []string{"What are the key features of the Portable Coffee Maker?", "Does SKU-COFFEE-MINI support capsules and ground coffee?", "How do I heat the coffee maker outdoors without power?", "Where can I check stock and warranty for the Portable Coffee Maker?"},
		},
	},
	"SKU-AROMA-BOX6": {
		enName:  "Limited Aromatherapy Gift Set (6-Piece)",
		aliases: []string{"限定香薰礼盒套装（6 件装）", "香薰礼盒套装", "香薰礼盒", "香薰套装", "限定礼盒", "6件装香薰", "Limited Aromatherapy Gift Set (6-Piece)", "aromatherapy gift set", "fragrance gift set", "scented gift box", "6-piece aroma set"},
		zh: productLocaleCopy{
			sellingPoints: []string{"冷杉/乌木/白茶等 6 款木质调香氛。", "6×50ml 独立瓶装，天然植物精油与无醇挥发液。", "磨砂玻璃瓶、灰色礼盒与藤条。", "单瓶扩香约 45 天。"},
			scenarios:     []string{"适合送礼与居家香氛；想尝 6 款木质调香型，购买前查 query_product_catalog。"},
			compatibility: []string{"不同香型分空间分时使用，藤条可翻转调浓度。", "远离儿童宠物与明火高温；敏感、孕婴家庭先确认成分并通风。"},
			tradeoffs:     []string{"参考价 ¥399.00，限定礼盒主打多香型体验与送礼包装。", "固定香型或大容量自用选单瓶；礼盒适合尝鲜送礼。"},
			faq: []productKnowledgeQA{
				{question: "包含哪些香型和规格？", answer: "冷杉、乌木、白茶等 6 款 6×50ml，含定制礼盒与袋。"},
				{question: "单瓶能用多久？", answer: "约 45 天，受通风和翻藤条影响。"},
				{question: "拆封后还能无理由退吗？", answer: "未拆塑封支持；运输破损 48 小时内补发。"},
			},
			similarQuestions: []string{"限定香薰礼盒套装有什么卖点？", "SKU-AROMA-BOX6 包含哪些香型和规格？", "香薰礼盒适合送礼吗？", "香薰礼盒拆封后的退换规则是什么？"},
		},
		en: productLocaleCopy{
			sellingPoints: []string{"Six woody salon-style fragrances including fir, ebony, white tea, cedar and black amber in one set.", "6×50ml individual bottles with a natural plant essential-oil base, natural soy wax and alcohol-free diffuser liquid.", "Frosted glass bottles with a custom gray linen gift box, diffuser reeds and a custom gift bag.", "About 45 days of diffusion per bottle for long-term use."},
			scenarios:     []string{"Birthdays, holidays, housewarmings and anniversaries, plus living room, bedroom and entryway scent styling.", "For woody-fragrance lovers who want to try several scents; live stock is limited, so check query_product_catalog before purchase."},
			compatibility: []string{"Use different scents in separate spaces or at different times to avoid mixing; flip the reeds as needed to adjust intensity.", "Keep away from children, pets, open flame, heat and direct sunlight; fragrance or essential-oil-sensitive users, pregnant users and households with infants should check ingredients and ventilate.", "The set contains frosted glass bottles; handle gently to avoid knocks and breakage."},
			tradeoffs:     []string{"Catalog reference price ¥399.00; the limited 6-piece gift set emphasizes multi-scent discovery and gift packaging, with 50ml bottles for sampling.", "For one favorite scent or larger refills, a single bottle is more direct; the gift set is best for trying six scents and gifting."},
			faq: []productKnowledgeQA{
				{question: "Which scents and sizes are included?", answer: "Six fragrances including fir, ebony, white tea, cedar and black amber, 6×50ml individual bottles with a custom gray linen gift box and gift bag."},
				{question: "How long does each bottle last?", answer: "About 45 days per bottle; actual duration depends on ventilation and how often the reeds are flipped."},
				{question: "Can it be returned within 7 days after unboxing?", answer: "Unopened heat-sealed packaging is eligible for 7-day no-reason return; report transit damage within 48 hours for expedited replacement."},
			},
			similarQuestions: []string{"What are the key features of the Limited Aromatherapy Gift Set?", "Which scents and sizes are included in SKU-AROMA-BOX6?", "Is the aromatherapy gift set good for gifting?", "What are the return rules after opening the fragrance gift set?"},
		},
	},
}
