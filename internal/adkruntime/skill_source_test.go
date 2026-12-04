package adkruntime

import (
	"context"
	"testing"

	rootskills "github.com/9Ashwin/vera/skills"
)

func TestOverlaySkillSource_PrecedencePassThroughAndSecurity(t *testing.T) {
	ctx := context.Background()
	base := NewMergedSkillSource(MergedSkillSourceConfig{
		EmbeddedFS: rootskills.FS,
	})

	patchedReturnRefund := `---
name: return-refund
description: Patched SOP requiring order check before refund.
---

# Patched Return SOP
1. Always call query_order first.`

	overlay := NewOverlaySkillSource(base, map[string]SkillRecord{
		"return-refund": {
			Slug:    "return-refund",
			Content: patchedReturnRefund,
			Enabled: true,
		},
		"../bad-traversal": {
			Slug:    "../bad-traversal",
			Content: "malicious",
			Enabled: true,
		},
	})

	fms, err := overlay.ListFrontmatters(ctx)
	if err != nil {
		t.Fatalf("ListFrontmatters failed: %v", err)
	}
	var foundReturn, foundShipping bool
	for _, fm := range fms {
		if fm.Name == "../bad-traversal" {
			t.Fatalf("invalid slug ../bad-traversal leaked into frontmatters")
		}
		if fm.Name == "return-refund" {
			foundReturn = true
			if fm.Description != "Patched SOP requiring order check before refund." {
				t.Fatalf("expected overridden description, got %q", fm.Description)
			}
		}
		if fm.Name == "shipping-issue" {
			foundShipping = true
		}
	}
	if !foundReturn || !foundShipping {
		t.Fatalf("expected return-refund (%v) and base shipping-issue (%v)", foundReturn, foundShipping)
	}

	instr, err := overlay.LoadInstructions(ctx, "return-refund")
	if err != nil || instr == "" {
		t.Fatalf("LoadInstructions(return-refund) failed: err=%v instr=%q", err, instr)
	}
	if instr != "# Patched Return SOP\n1. Always call query_order first." {
		t.Fatalf("unexpected overridden instructions: %q", instr)
	}

	baseShipping, err := overlay.LoadInstructions(ctx, "shipping-issue")
	if err != nil || baseShipping == "" {
		t.Fatalf("expected base shipping-issue pass-through, got err=%v", err)
	}

	if _, err := overlay.LoadResource(ctx, "return-refund", "scripts/evil.sh"); err == nil {
		t.Fatalf("expected executable script resource to be rejected")
	}
}
