package datamask

import (
	"testing"

	"github.com/9Ashwin/vera/internal/redact"
)

func TestMaskPII(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "cjk_adjacent_mobile",
			in:   "请联系手机号13812345678或微信沟通",
			want: "请联系手机号138****5678或微信沟通",
		},
		{
			name: "id_card_and_bank_card",
			in:   "身份证110101199001011234，银行卡6222021234567890123",
			want: "身份证110***********1234，银行卡6222***********0123",
		},
		{
			name: "grouped_bank_card",
			in:   "卡号 6222 0212 3456 7890",
			want: "卡号 6222********7890",
		},
		{
			name: "landline_and_email",
			in:   "座机 010-82345678 邮箱 alice.buyer@example.com",
			want: "座机 010-****5678 邮箱 a***@example.com",
		},
		{
			name: "coords_and_ipv4",
			in:   "loc 31.230416, 121.473701 from 10.20.30.40 (loopback 127.0.0.1, ver v1.2.3.4)",
			want: "loc [MASKED_COORD] from 10.20.***.*** (loopback 127.0.0.1, ver v1.2.3.4)",
		},
		{
			name: "order_and_tracking_preserved",
			in:   "订单ORD-20260401001 物流单号SF1234567890 已发出",
			want: "订单ORD-20260401001 物流单号SF1234567890 已发出",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := MaskPII(tc.in)
			if got != tc.want {
				t.Fatalf("MaskPII(%q) = %q, want %q", tc.in, got, tc.want)
			}
			// Must be idempotent when called twice.
			if again := MaskPII(got); again != got {
				t.Fatalf("MaskPII is not idempotent: %q -> %q", got, again)
			}
		})
	}
}

func TestMaskAndMaskMap(t *testing.T) {
	t.Cleanup(func() { redact.Default().Clear() })
	redact.SetSecrets("sk-live-secret-token-9999")

	in := map[string]any{
		"note": "key=sk-live-secret-token-9999 phone=13900001234",
		"nested": map[string]any{
			"email": "bob@example.com",
			"count": 3,
		},
		"tags": []string{"ORD-10086", "10.0.1.5"},
	}

	got := MaskMap(in)
	if got["note"] != "key=[REDACTED] phone=139****1234" {
		t.Fatalf("note = %v", got["note"])
	}
	nested, ok := got["nested"].(map[string]any)
	if !ok || nested["email"] != "b***@example.com" || nested["count"] != 3 {
		t.Fatalf("nested = %#v", got["nested"])
	}
	tags, ok := got["tags"].([]string)
	if !ok || len(tags) != 2 || tags[0] != "ORD-10086" || tags[1] != "10.0.***.***" {
		t.Fatalf("tags = %#v", got["tags"])
	}
}
