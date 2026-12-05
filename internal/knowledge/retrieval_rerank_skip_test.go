package knowledge

import "testing"

func TestShouldSkipExternalRerank(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		query string
		want  bool
	}{
		{
			name:  "Turn 1 ambiguous short return request skips rerank",
			query: "你好，我前几天买的东西不想要了，帮我退了吧。",
			want:  true,
		},
		{
			name:  "Turn 2 explicit order ID short refund request skips rerank",
			query: "请帮我给订单 ORD-10086（无线降噪耳机 Pro）办理退货退款",
			want:  true,
		},
		{
			name:  "Turn 2 explicit order ID short check skips rerank",
			query: "帮我查一下 GLB-20041 订单状态",
			want:  true,
		},
		{
			name:  "Turn 3 payout days and return shipping fee keeps rerank",
			query: "好的，确认后大概几天能到账？非质量问题寄回去运费怎么算？",
			want:  false,
		},
		{
			name:  "Invoice inquiry keeps rerank",
			query: "订单 ORD-10087 怎么开增值税专用发票？",
			want:  false,
		},
		{
			name:  "Damaged item claim keeps rerank",
			query: "ORD-10086 收到包裹破损少件怎么办",
			want:  false,
		},
		{
			name:  "Warranty question keeps rerank",
			query: "便携咖啡机 ORD-30001 泵体漏水质保怎么处理",
			want:  false,
		},
		{
			name:  "Long multi-constraint VitaBench prompt keeps rerank",
			query: "我要给订单 ORD-10086（无线降噪耳机 Pro）和 ORD-10087 办理售后，请逐条列出金额、物流状态、7天期限判定和预计到账说明，不要遗漏任何一条",
			want:  false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldSkipExternalRerank(tc.query); got != tc.want {
				t.Fatalf("shouldSkipExternalRerank(%q) = %v, want %v", tc.query, got, tc.want)
			}
		})
	}
}
