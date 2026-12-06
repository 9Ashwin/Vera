package i18n

import "testing"

func TestCatalogParity(t *testing.T) {
	for _, loc := range []Locale{LocaleZH, LocaleEN} {
		c := Get(loc)
		if c.Fallback.Shipping.Name == "" || len(c.Fallback.Shipping.Keywords) == 0 || len(c.Fallback.Shipping.Menus) == 0 {
			t.Fatalf("locale %s missing fallback.shipping fields", loc)
		}
		if c.Fallback.Returns.Name == "" || c.Fallback.Invoice.Name == "" {
			t.Fatalf("locale %s missing fallback.returns/invoice fields", loc)
		}
		if c.AgentProfile.DefaultConcierge.Name == "" || c.AgentProfile.AfterSales.Name == "" || c.AgentProfile.VIPConcierge.Name == "" {
			t.Fatalf("locale %s missing agent_profile templates", loc)
		}
		if c.Handoff.ProfileTriggerNextStep == "" || c.Handoff.MaxTurnsNextStep == "" {
			t.Fatalf("locale %s missing handoff next step templates", loc)
		}
	}
	if LocaleForWorkspace("global-flagship") != LocaleEN {
		t.Fatalf("expected global-flagship to resolve to en")
	}
	if LocaleForWorkspace("default") != LocaleZH {
		t.Fatalf("expected default to resolve to zh")
	}
}
