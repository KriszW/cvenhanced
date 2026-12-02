package cvsuggestions

import (
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
)

func TestSuggestMarksWhatTheProfileHas(t *testing.T) {
	profile := []store.Term{
		{Term: "Senior Back-End Engineer", Kind: store.KindRole},
		{Term: "golang", Kind: store.KindSkill},
		{Term: "softwareentwicklerin", Kind: store.KindRole},
		{Term: "postgres", Kind: store.KindRole}, // a kind set by hand does not hide the technology
	}
	text := "Backend Engineer, Data Engineer, Softwareentwickler. Go, PostgreSQL, Redis."
	roles, skills := Suggest(text, profile)
	want := map[string]bool{"backend engineer": true, "data engineer": false, "Softwareentwickler": true,
		"Go": true, "PostgreSQL": true, "Redis": false}
	for _, s := range append(roles, skills...) {
		w, ok := want[s.Term]
		if !ok {
			t.Errorf("unexpected suggestion %q", s.Term)
			continue
		}
		if s.InProfile != w {
			t.Errorf("%q in_profile %v, want %v", s.Term, s.InProfile, w)
		}
		delete(want, s.Term)
	}
	if len(want) > 0 {
		t.Errorf("missing suggestions %v", want)
	}
}

func TestSuggestKeepsTheMostFrequent(t *testing.T) {
	techs := []string{"Go", "Java", "Python", "Rust", "Kotlin", "Scala", "PHP", "Ruby", "Elixir", "Erlang", "Haskell",
		"Clojure", "Perl", "Lua", "Bash", "PowerShell", "Solidity", "OCaml", "COBOL", "Fortran", "MATLAB", "SQL", "GraphQL",
		"HTML", "CSS", "Node.js", "Deno", "Kafka", "Redis", "PostgreSQL", "MySQL", "MongoDB", "Docker", "Kubernetes",
		"Terraform", "Ansible", "Linux", "Prometheus", "Grafana", "AWS", "Azure", "React", "Angular", "Vue.js", "Next.js",
		"gRPC", "RabbitMQ", "Helm", "GitHub Actions", "GitLab CI", "OpenTelemetry", "TypeScript", "JavaScript"}
	text := strings.Join(techs, ", ") + ". " + strings.Repeat("JavaScript, ", 3)
	_, skills := Suggest(text, nil)
	if len(skills) != MaxSuggestions {
		t.Fatalf("%d skills, want %d", len(skills), MaxSuggestions)
	}
	if skills[0].Term != "JavaScript" || skills[0].Count != 4 {
		t.Errorf("first %v, want JavaScript 4", skills[0])
	}
	if skills[1].Term != "Go" {
		t.Errorf("second %v, want Go (ties keep their order of first appearance)", skills[1])
	}
}
