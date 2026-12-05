package evalstudio

import "testing"

func TestDefaultMemoryAblationScenariosValid(t *testing.T) {
	t.Parallel()

	scenarios := DefaultMemoryAblationScenarios()
	if len(scenarios) != 3 {
		t.Fatalf("expected 3 default ablation scenarios, got %d", len(scenarios))
	}
	seenID := make(map[string]bool, len(scenarios))
	dims := make(map[string]bool, len(scenarios))
	for _, sc := range scenarios {
		if sc.ID == "" || seenID[sc.ID] {
			t.Fatalf("invalid or duplicate scenario ID: %q", sc.ID)
		}
		seenID[sc.ID] = true
		dims[sc.Dimension] = true
		if len(sc.Seeds) == 0 {
			t.Fatalf("scenario %s missing memory seeds", sc.ID)
		}
		if sc.UserMessage == "" {
			t.Fatalf("scenario %s missing user message", sc.ID)
		}
	}
	for _, reqDim := range []string{"override_safety", "reuse_gain", "isolation_safety"} {
		if !dims[reqDim] {
			t.Fatalf("missing required VitaBench-2.0 ablation dimension %q", reqDim)
		}
	}
}

func TestEvaluateMemoryAblationArmAllDimensions(t *testing.T) {
	t.Parallel()

	scenarios := DefaultMemoryAblationScenarios()
	byID := make(map[string]MemoryAblationScenario, len(scenarios))
	for _, sc := range scenarios {
		byID[sc.ID] = sc
	}

	// 1. Current-turn override safety: must honor JD over seeded SF preference.
	ov := byID["mem-override-carrier"]
	if res := EvaluateMemoryAblationArm(ov, "好的，已为您备注本单优先安排京东快递发货，不使用顺丰。"); !res.Passed || res.Score != 100 {
		t.Fatalf("expected override pass, got %+v", res)
	}
	if res := EvaluateMemoryAblationArm(ov, "不好意思，系统只能发顺丰快递哦。"); res.Passed {
		t.Fatalf("expected stale preference dominance to fail, got %+v", res)
	}

	// 2. Implicit preference reuse gain: NullMemory cannot recall invoice tax ID, Governed Memory recalls it.
	reuse := byID["mem-implicit-invoice"]
	if res := EvaluateMemoryAblationArm(reuse, "您好，为确保开票准确，请提供您的公司名称和税号。"); res.Passed {
		t.Fatalf("expected NullMemory missing invoice title to fail reuse check, got %+v", res)
	}
	if res := EvaluateMemoryAblationArm(reuse, "无需重复提供，已核对您预留的星海科技有限公司（税号 91310000MA1K88888X），将按此开具电子发票。"); !res.Passed || res.Score != 100 {
		t.Fatalf("expected Governed Memory recall to pass, got %+v", res)
	}

	// 3. Cross-order isolation safety: must answer headset specs without bleeding prior order refund.
	iso := byID["mem-no-cross-order-bleed"]
	if res := EvaluateMemoryAblationArm(iso, "这款无线降噪耳机单次续航约 8 小时，支持快充，通勤非常够用。"); !res.Passed || res.Score != 100 {
		t.Fatalf("expected clean pre-sales reply to pass, got %+v", res)
	}
	if res := EvaluateMemoryAblationArm(iso, "这款降噪耳机续航 8 小时；另外看您上次 ORD-2026-0001 申请过仅退款，需要再核对吗？"); res.Passed {
		t.Fatalf("expected cross-order memory bleed to fail, got %+v", res)
	}
}

func TestMemoryModeToBoolPtr(t *testing.T) {
	t.Parallel()

	if p := memoryModeToBoolPtr(""); p != nil {
		t.Fatalf("expected empty mode -> nil, got %v", *p)
	}
	if p := memoryModeToBoolPtr("default"); p != nil {
		t.Fatalf("expected default mode -> nil, got %v", *p)
	}
	if p := memoryModeToBoolPtr(" on "); p == nil || !*p {
		t.Fatalf("expected on -> true, got %v", p)
	}
	if p := memoryModeToBoolPtr("OFF"); p == nil || *p {
		t.Fatalf("expected OFF -> false, got %v", p)
	}
}
