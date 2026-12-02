package lang_test

import (
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/lang"
)

func TestCatalogAndLookup(t *testing.T) {
	all := lang.All()
	if len(all) < 20 {
		t.Fatalf("expected at least 20 languages, got %d", len(all))
	}
	seen := map[string]bool{}
	for _, l := range all {
		if len(l.Code) != 2 {
			t.Errorf("code %q is not 2 letters", l.Code)
		}
		if seen[l.Code] {
			t.Errorf("duplicate code %q", l.Code)
		}
		seen[l.Code] = true
		if l.NameEN == "" {
			t.Errorf("code %q has empty NameEN", l.Code)
		}
		got, ok := lang.ByCode(" " + l.Code + " ")
		if !ok || got != l {
			t.Errorf("ByCode(%q) = (%+v, %v), want %+v", l.Code, got, ok, l)
		}
	}
	if l, ok := lang.ByCode("DE"); !ok || l.Code != "de" || l.NameEN != "German" {
		t.Errorf("ByCode(DE) = (%+v, %v)", l, ok)
	}
	if _, ok := lang.ByCode("xx"); ok {
		t.Error("ByCode(xx) unexpectedly matched")
	}
	if got := lang.NameEN("hu"); got != "Hungarian" {
		t.Errorf("NameEN(hu) = %q", got)
	}
	if got := lang.NameEN("zz"); got != "zz" {
		t.Errorf("NameEN(zz) = %q", got)
	}
	if codes := lang.Codes(); len(codes) != len(all) || codes[0] != "en" || codes[1] != "hu" || codes[2] != "de" {
		t.Errorf("Codes() = %v", codes)
	}
}
