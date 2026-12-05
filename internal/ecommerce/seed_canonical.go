package ecommerce

import "time"

// CanonicalStagnantNote is the single-source shipping note for delayed transit demo order ORD-20001.
const CanonicalStagnantNote = "包裹在上海分拣中心中转滞留，暂无明确预计送达时间"

// CanonicalCatalog returns the authoritative pre-sales product catalog shared by
// the in-memory mock service and Postgres-backed sample-commerce seed.
func CanonicalCatalog() []CatalogItem {
	return []CatalogItem{
		{
			SKU:            "SKU-ANC-PRO",
			ItemName:       "无线降噪耳机 Pro",
			PriceCNY:       199.00,
			Available:      42,
			Warehouse:      "华东主仓",
			Subtitle:       "42dB 混合主动降噪 · 48 小时续航",
			Description:    "采用轻量化阳极氧化铝头梁与亲肤蛋白皮耳罩，支持双设备无缝切换与低延迟通透模式，通勤与专注办公皆宜。",
			Category:       "audio",
			ImageURL:       "/products/sku-anc-pro.jpg",
			Specs:          []string{"42dB 混合降噪", "48h 综合续航", "蓝牙 5.4 双连", "USB-C 快充 10 分钟听 4h"},
			WarrantyPolicy: "支持 7 天无理由退货（未拆封/完好包装） · 1 年官方只换不修质保",
		},
		{
			SKU:            "SKU-WATCH-ULTRA",
			ItemName:       "旗舰智能手表 Ultra",
			PriceCNY:       1299.00,
			Available:      15,
			Warehouse:      "华东主仓",
			Subtitle:       "钛金属表壳 · 蓝宝石镜面 · 双频 GPS",
			Description:    "一体成型航空级钛金属机身搭配耐磨蓝宝石玻璃盖板，支持 100 米防水、全天候血氧与心率监测以及离线地图导航。",
			Category:       "audio",
			ImageURL:       "/products/sku-watch-ultra.jpg",
			Specs:          []string{"航空钛金属机身", "14 天长续航", "L1+L5 双频五星定位", "100m 专业防水"},
			WarrantyPolicy: "支持 7 天无理由退货 · 2 年官方延保与顺丰上门取件",
		},
		{
			SKU:            "SKU-KB-87",
			ItemName:       "机械键盘 87 键",
			PriceCNY:       359.00,
			Available:      28,
			Warehouse:      "华北仓",
			Subtitle:       "CNC 铝坨坨 · Gasket 结构 · 三模热插拔",
			Description:    "87 键紧凑配列搭配双色注塑 PBT 键帽，内置四层消音填充与出厂润轴线性轴体，有线/2.4G/蓝牙三模即插即用。",
			Category:       "desk",
			ImageURL:       "/products/sku-kb-87.jpg",
			Specs:          []string{"CNC 阳极铝机身", "全键热插拔", "有线 / 2.4G / 蓝牙 5.1", "4000mAh 大电池"},
			WarrantyPolicy: "支持 7 天无理由退货 · 1 年轴体与 PCB 官方质保",
		},
		{
			SKU:            "SKU-COFFEE-MINI",
			ItemName:       "便携咖啡机",
			PriceCNY:       289.00,
			Available:      9,
			Warehouse:      "华南仓",
			Subtitle:       "20 Bar 黄金萃取 · 无线冷热双萃",
			Description:    "手掌大小不锈钢内胆机身，兼容 Nespresso 胶囊与现磨咖啡粉，自带 USB-C 加热功能，露营与差旅也能萃出绵密油脂。",
			Category:       "living",
			ImageURL:       "/products/sku-coffee-mini.jpg",
			Specs:          []string{"20 Bar 高压萃取", "冷水 3 分钟加热", "胶囊/咖啡粉两用", "580g 轻量便携"},
			WarrantyPolicy: "支持 7 天无理由退货 · 1 年泵体只换不修",
		},
		{
			SKU:            "SKU-AROMA-BOX6",
			ItemName:       "限定香薰礼盒套装（6 件装）",
			PriceCNY:       399.00,
			Available:      6,
			Warehouse:      "华东主仓",
			Subtitle:       "冷杉 / 乌木 / 白茶等 6 款调香 · 磨砂玻璃瓶器",
			Description:    "精选雪松、白茶、黑琥珀等六款沙龙木质调香氛，天然大豆蜂蜡与无醇挥发液组合，附定制灰色亚麻礼盒与扩香藤条。",
			Category:       "living",
			ImageURL:       "/products/sku-aroma-box6.jpg",
			Specs:          []string{"6×50ml 独立瓶装", "天然植物精油基底", "单瓶扩香约 45 天", "含定制礼盒袋"},
			WarrantyPolicy: "未拆塑封支持 7 天无理由退货 · 运输破损 48h 极速补发",
		},
	}
}

// CanonicalDemoOrders returns the single-source Chinese demo orders shared by
// the in-memory mock service and sample-commerce database initialization.
func CanonicalDemoOrders(now time.Time) []Order {
	return []Order{
		{
			OrderID:         "ORD-10086",
			BuyerExternalID: "buyer-alice",
			SKU:             "SKU-ANC-PRO",
			ItemName:        "无线降噪耳机 Pro",
			AmountCNY:       199.00,
			Status:          "delivered",
			DeliveredAt:     now.Add(-72 * time.Hour),
			Carrier:         "顺丰速运",
			TrackingNo:      "SF100860001",
			ShippingAddress: "上海市浦东新区张江高科园区 88 号",
			ShippingNote:    "已由本人签收（3天前）",
		},
		{
			OrderID:         "ORD-10087",
			BuyerExternalID: "buyer-alice",
			SKU:             "SKU-WATCH-ULTRA",
			ItemName:        "旗舰智能手表 Ultra",
			AmountCNY:       1299.00,
			Status:          "delivered",
			DeliveredAt:     now.Add(-48 * time.Hour),
			Carrier:         "顺丰速运",
			TrackingNo:      "SF100870002",
			ShippingAddress: "上海市浦东新区张江高科园区 88 号",
			ShippingNote:    "已由前台代签（2天前）",
		},
		{
			OrderID:         "ORD-20001",
			BuyerExternalID: "buyer-bob",
			SKU:             "SKU-KB-87",
			ItemName:        "机械键盘 87 键",
			AmountCNY:       359.00,
			Status:          "in_transit",
			Carrier:         "京东物流",
			TrackingNo:      "JD200010009",
			ShippingAddress: "北京市朝阳区望京 SOHO T2",
			ShippingNote:    CanonicalStagnantNote,
		},
		{
			OrderID:         "ORD-30001",
			BuyerExternalID: "buyer-alice",
			SKU:             "SKU-COFFEE-MINI",
			ItemName:        "便携咖啡机",
			AmountCNY:       289.00,
			Status:          "delivered",
			DeliveredAt:     now.Add(-12 * 24 * time.Hour),
			Carrier:         "中通快递",
			TrackingNo:      "ZT300010005",
			ShippingAddress: "上海市浦东新区张江高科园区 88 号",
			ShippingNote:    "已签收 12 天（超出 7 天无理由退货期）",
		},
		{
			OrderID:         "ORD-40001",
			BuyerExternalID: "buyer-chen",
			SKU:             "SKU-AROMA-BOX6",
			ItemName:        "限定香薰礼盒套装（6 件装）",
			AmountCNY:       399.00,
			Status:          "delivered",
			DeliveredAt:     now.Add(-24 * time.Hour),
			Carrier:         "顺丰速运",
			TrackingNo:      "SF400010088",
			ShippingAddress: "杭州市余杭区未来科技城 16 号",
			ShippingNote:    "已由本人签收（1天前）",
		},
	}
}
