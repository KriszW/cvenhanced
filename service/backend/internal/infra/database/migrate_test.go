package database

import (
	"slices"
	"testing"
)

func TestOrderedRunsPlatformThenSharedThenTools(t *testing.T) {
	got := ordered([]MigrationSource{
		{Name: "orders"}, {Name: "catalogue", Shared: true}, {Name: "billing"}, {Name: "notifications", Shared: true},
	})
	var names []string
	for _, s := range got {
		names = append(names, s.Name)
	}
	want := []string{PlatformName, "catalogue", "notifications", "billing", "orders"}
	if !slices.Equal(names, want) {
		t.Errorf("order = %v, want %v", names, want)
	}
}
