package extract

import (
	"reflect"
	"testing"
)

func TestTechMentions(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []Mention
	}{
		{"counted, in order of first appearance", "Go services with PostgreSQL. Skills: Go, Kubernetes, postgres",
			[]Mention{{"Go", 2}, {"PostgreSQL", 2}, {"Kubernetes", 1}}},
		{"aliases count for their technology", "golang, Golang and go-lang", []Mention{{"Go", 3}}},
		{"no implied technologies", "ASP.NET Core", []Mention{{"ASP.NET", 1}}},
		{"ambiguous names need context", "Let's go to the office", nil},
		{"empty", "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := TechMentions(tt.text); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("TechMentions(%q) = %v, want %v", tt.text, got, tt.want)
			}
		})
	}
}
