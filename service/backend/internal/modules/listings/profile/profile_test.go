package profile_test

import (
	"slices"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/profile"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
)

func TestNormalizeClassifies(t *testing.T) {
	got := profile.Normalize([]profile.Input{
		{Term: "golang"}, {Term: "  go   developer "}, {Term: "Golang"}, {Term: ""}, {Term: "backend developer"},
		{Term: "PostgreSQL"}, {Term: "Kotlin", Kind: "role"}, {Term: "Team Lead", Kind: "skill"}, {Term: "full stack developer"},
	})
	want := []store.Term{
		{Term: "golang", Kind: "skill"}, {Term: "go developer", Kind: "role"}, {Term: "backend developer", Kind: "role"},
		{Term: "PostgreSQL", Kind: "skill"}, {Term: "Kotlin", Kind: "role"}, {Term: "Team Lead", Kind: "skill"},
		{Term: "full stack developer", Kind: "role"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestForAdapters(t *testing.T) {
	got := profile.ForAdapters([]store.Term{{Term: "golang", Kind: "skill"}, {Term: "backend developer", Kind: "role"},
		{Term: "k8s", Kind: "skill"}, {Term: "Underwater Basket Weaving", Kind: "skill"}})
	want := sources.Profile{Roles: []string{"backend developer"}, Skills: []string{"Go", "Kubernetes", "Underwater Basket Weaving"}}
	if !slices.Equal(got.Roles, want.Roles) || !slices.Equal(got.Skills, want.Skills) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
