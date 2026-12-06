package adkruntime

import (
	"context"
	"errors"
	"testing"

	rootskills "github.com/9Ashwin/vera/skills"
	"google.golang.org/adk/v2/tool/skilltoolset/skill"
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

func TestFilteredSkillSource(t *testing.T) {
	ctx := context.Background()
	base := NewMergedSkillSource(MergedSkillSourceConfig{
		EmbeddedFS: rootskills.FS,
	})

	// Empty list passes base through untouched.
	unfiltered := NewFilteredSkillSource(base, nil)
	if unfiltered != base {
		t.Fatalf("expected empty allowlist to return base unchanged")
	}

	filtered := NewFilteredSkillSource(base, []string{" Return-Refund ", "invoice", "../evil"})
	fms, err := filtered.ListFrontmatters(ctx)
	if err != nil {
		t.Fatalf("ListFrontmatters failed: %v", err)
	}
	if len(fms) != 2 {
		t.Fatalf("expected 2 allowlisted skills, got %d (%+v)", len(fms), fms)
	}
	for _, fm := range fms {
		if fm.Name == "shipping-issue" {
			t.Fatalf("unexpected non-allowlisted skill shipping-issue in ListFrontmatters")
		}
	}

	if _, err := filtered.LoadInstructions(ctx, "return-refund"); err != nil {
		t.Fatalf("expected allowlisted return-refund instructions, got %v", err)
	}
	if _, err := filtered.LoadInstructions(ctx, "shipping-issue"); !errors.Is(err, skill.ErrSkillNotFound) {
		t.Fatalf("expected ErrSkillNotFound for disallowed shipping-issue, got %v", err)
	}
	if _, err := filtered.LoadFrontmatter(ctx, "shipping-issue"); !errors.Is(err, skill.ErrSkillNotFound) {
		t.Fatalf("expected ErrSkillNotFound on LoadFrontmatter for disallowed skill, got %v", err)
	}
	if _, err := filtered.ListResources(ctx, "shipping-issue", ""); !errors.Is(err, skill.ErrSkillNotFound) {
		t.Fatalf("expected ErrSkillNotFound on ListResources for disallowed skill, got %v", err)
	}
	if _, err := filtered.LoadResource(ctx, "shipping-issue", "policy.md"); !errors.Is(err, skill.ErrSkillNotFound) {
		t.Fatalf("expected ErrSkillNotFound on LoadResource for disallowed skill, got %v", err)
	}
}
