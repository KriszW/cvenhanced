package textsearch

import (
	"slices"
	"testing"
)

func TestFold(t *testing.T) {
	for in, want := range map[string]string{
		"Árvíztűrő  Tükörfúrógép": "arvizturo tukorfurogep",
		"  Vortex GT ":            "vortex gt",
		"ŐSZ\tés\nÜGY":            "osz es ugy",
		"":                        "",
		"Karbon-csíkok_2":         "karbon-csikok_2",
	} {
		if got := Fold(in); got != want {
			t.Errorf("Fold(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWords(t *testing.T) {
	if got := Words(" Láng  Raptor "); !slices.Equal(got, []string{"lang", "raptor"}) {
		t.Errorf("Words = %v", got)
	}
	if got := Words("   "); len(got) != 0 {
		t.Errorf("Words(blank) = %v", got)
	}
}

func TestLikePatternEscapesWildcards(t *testing.T) {
	if got := LikePattern(`50%_off\`); got != `%50\%\_off\\%` {
		t.Errorf("LikePattern = %q", got)
	}
}

func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{
		"Übermachen S4 Konkurrenz": "ubermachen-s4-konkurrenz",
		"Ryder-Graves Chubby":      "ryder-graves-chubby",
		"Velcati Stratonera GP-R":  "velcati-stratonera-gp-r",
		"  GTA SA ":                "gta-sa",
		"+10%":                     "10",
		"Bravon BULL 1500 Limited": "bravon-bull-1500-limited",
	} {
		if got := Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
}
