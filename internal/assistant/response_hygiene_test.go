package assistant

import "testing"

func TestStripLeadingEnglishToolFiller(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name            string
		reply           string
		customerEnglish bool
		usedTools       bool
		want            string
	}{
		{
			name:            "strips single english pre-tool filler before chinese",
			reply:           "I'll look up your order first.已查到您的订单 ORD-10086，目前正在派送中。",
			customerEnglish: false,
			usedTools:       true,
			want:            "已查到您的订单 ORD-10086，目前正在派送中。",
		},
		{
			name:            "strips multi-sentence empathy plus check filler",
			reply:           "I'm sorry to hear about this. Let me check your order details.\n抱歉让您久等了，已核实物流出现异常。",
			customerEnglish: false,
			usedTools:       true,
			want:            "抱歉让您久等了，已核实物流出现异常。",
		},
		{
			name:            "strips unpunctuated ascii filler before chinese",
			reply:           "Let me look up your order right away已查到订单。",
			customerEnglish: false,
			usedTools:       true,
			want:            "已查到订单。",
		},
		{
			name:            "preserves english reply for english customer",
			reply:           "Let me check your order details. Your order ORD-10086 has been delivered.",
			customerEnglish: true,
			usedTools:       true,
			want:            "Let me check your order details. Your order ORD-10086 has been delivered.",
		},
		{
			name:            "preserves order id prefix not filler",
			reply:           "ORD-10086 订单目前处于已签收状态。",
			customerEnglish: false,
			usedTools:       true,
			want:            "ORD-10086 订单目前处于已签收状态。",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := stripLeadingEnglishToolFiller(tc.reply, tc.customerEnglish, tc.usedTools)
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestShouldAppendTerminalFollowup(t *testing.T) {
	t.Parallel()

	if !shouldAppendTerminalFollowup("", "handed_off") {
		t.Fatal("expected followup when reply is empty")
	}
	if shouldAppendTerminalFollowup("非常抱歉给您带来不便，已为您转接人工客服专员继续处理。", "handed_off") {
		t.Fatal("expected duplicate handoff followup to be suppressed")
	}
	if !shouldAppendTerminalFollowup("好的，我已经记录了您的反馈。", "handed_off") {
		t.Fatal("expected handoff followup when reply omitted transfer confirmation")
	}
	if shouldAppendTerminalFollowup("您的退款申请已生成，请在确认卡片上点击确认后即可处理。", "awaiting_approval") {
		t.Fatal("expected duplicate approval followup to be suppressed")
	}
	if shouldAppendTerminalFollowup("Your refund exceeds 500 CNY and is now pending specialist approval.", "awaiting_approval") {
		t.Fatal("expected english approval followup to be suppressed")
	}
	if !shouldAppendTerminalFollowup("好的，已收到您的需求。", "awaiting_approval") {
		t.Fatal("expected approval followup when reply did not mention confirmation/approval")
	}
}
