package assistant

import "testing"

func TestShouldBufferOutboundBlockOnly(t *testing.T) {
	t.Parallel()

	if shouldBufferOutbound(TurnGuardPolicy{PIIMaskingEnabled: true}) {
		t.Fatal("PIIMaskingEnabled alone must use sliding-window streaming instead of full buffering")
	}
	if shouldBufferOutbound(TurnGuardPolicy{
		SensitiveWords: []SensitiveWordRule{{Word: "内测渠道", Action: SensitiveActionMask}, {Word: "观察词", Action: SensitiveActionReview}},
	}) {
		t.Fatal("mask/review sensitive word rules must not force full-response buffering")
	}
	if !shouldBufferOutbound(TurnGuardPolicy{
		SensitiveWords: []SensitiveWordRule{{Word: "违禁承诺", Action: SensitiveActionBlock}},
	}) {
		t.Fatal("block-action sensitive word rule must retain full-response buffering")
	}
}

func TestStreamingOutboundGuardMasksCrossChunkPIIAndWords(t *testing.T) {
	t.Parallel()

	policy := TurnGuardPolicy{
		PIIMaskingEnabled: true,
		SensitiveWords: []SensitiveWordRule{
			{Word: "内部暗号", Action: SensitiveActionMask},
		},
	}

	g := newStreamingOutboundGuard(policy, false)
	chunks := []string{
		"Let me check that for you.",
		"您好，已查到联系电话 13812",
		"345678，身份证 1101011990",
		"01011234，邮箱 alice.wa",
		"ng@example.com，以及内部",
		"暗号说明：订单 ORD-10086 正常派送中，欢迎随时联系我们。",
	}

	var emitted string
	for _, ch := range chunks {
		emitted += g.Write(ch)
	}
	emitted += g.Flush()

	if wantSub := "Let me check"; containsAnySubstring(emitted, []string{wantSub}) {
		t.Fatalf("expected leading English filler stripped, got %q", emitted)
	}
	for _, leak := range []string{"13812345678", "110101199001011234", "alice.wang@example.com", "内部暗号"} {
		if containsAnySubstring(emitted, []string{leak}) {
			t.Fatalf("expected %q to be masked in streamed output, got %q", leak, emitted)
		}
	}
	for _, want := range []string{"138****5678", "110***********1234", "a***@example.com", "***", "ORD-10086"} {
		if !containsAnySubstring(emitted, []string{want}) {
			t.Fatalf("expected %q in streamed output, got %q", want, emitted)
		}
	}
}
