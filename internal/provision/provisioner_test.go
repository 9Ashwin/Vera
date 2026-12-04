package provision

import (
	"testing"

	"github.com/9Ashwin/vera/internal/i18n"
	"github.com/google/uuid"
)

func TestProvisionerGuardsNilAndLocaleResolution(t *testing.T) {
	ctx := t.Context()

	var nilProv *Provisioner
	if err := nilProv.Provision(ctx, uuid.New(), Options{}); err != nil {
		t.Fatalf("nil provisioner returned unexpected error: %v", err)
	}

	emptyProv := New(Dependencies{})
	if err := emptyProv.Provision(ctx, uuid.Nil, Options{}); err != nil {
		t.Fatalf("nil workspace ID returned unexpected error: %v", err)
	}
	if err := emptyProv.Provision(ctx, uuid.New(), Options{Locale: "en"}); err != nil {
		t.Fatalf("empty dependency provisioner returned unexpected error: %v", err)
	}

	if got := resolveLocale("EN"); got != i18n.LocaleEN {
		t.Fatalf("resolveLocale(EN) = %q, want %q", got, i18n.LocaleEN)
	}
	if got := resolveLocale("zh"); got != i18n.LocaleZH {
		t.Fatalf("resolveLocale(zh) = %q, want %q", got, i18n.LocaleZH)
	}
	if got := resolveLocale(""); got != i18n.LocaleZH {
		t.Fatalf("resolveLocale(empty) = %q, want %q", got, i18n.LocaleZH)
	}
}
