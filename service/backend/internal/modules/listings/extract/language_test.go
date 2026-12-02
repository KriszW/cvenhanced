package extract_test

import (
	"slices"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
)

func TestDetectRequiredLanguages(t *testing.T) {
	for _, tc := range []struct {
		name  string
		title string
		desc  string
		want  []string
	}{
		{
			name:  "German and English in German prose",
			title: "Software Engineer – ERP & Integration",
			desc:  "- Fundierte Kenntnisse in modernen Programmiersprachen\n- Sehr gute Deutsch- und Englischkenntnisse",
			want:  []string{"de", "en"},
		},
		{
			name:  "German required, English optional in parens (cvonline)",
			title: "Teamlead Software Engineering",
			desc:  "- Sehr gute Deutschkenntnisse (Englischkenntnisse von Vorteil)",
			want:  []string{"de"},
		},
		{
			name:  "German C1 explicit",
			title: "Software Developer*in - Fokus CMS-Lösung",
			desc:  "Die Unternehmenskommunikation ist in deutscher Sprache, daher werden sehr gute Deutschkenntnisse in Wort und Schrift (mindestens Niveau B2, idealerweise C1) vorausgesetzt.",
			want:  []string{"de"},
		},
		{
			name:  "English required, German is a plus",
			title: "Senior Go Engineer",
			desc:  "Requirements:\n- Fluent in English, German is a plus.\n- Experience with Kubernetes and PostgreSQL.",
			want:  []string{"en"},
		},
		{
			name:  "English only with German negated",
			title: "Backend Engineer (Vienna)",
			desc:  "Our working language is English. No German required. We build distributed services in Go.",
			want:  []string{"en"},
		},
		{
			name:  "German prose without explicit Deutschkenntnisse line",
			title: "Senior Fullstack Developer",
			desc:  "Zu Deinen Aufgaben gehören die Entwicklung neuer Applikationen. Wir bieten dir ein flexibles Umfeld und spannende Projekte. Dein Profil: Erfahrung mit TypeScript.",
			want:  []string{"de"},
		},
		{
			name:  "German prose with English-only working language and kein Deutsch",
			title: "Backend Developer",
			desc:  "Zu Deinen Aufgaben gehören die Entwicklung neuer Services. Arbeitssprache ist Englisch, kein Deutsch erforderlich.",
			want:  []string{"en"},
		},
		{
			name:  "Hungarian prose with English requirement",
			title: "Backend Fejlesztő",
			desc:  "Feladatok: mikroszervizek fejlesztése Go nyelven. Elvárások: tárgyalóképes angol nyelvtudás. Amit kínálunk: rugalmas munkaidő.",
			want:  []string{"en", "hu"},
		},
		{
			name:  "Hungarian optional German skipped",
			title: "Go Fejlesztő",
			desc:  "Elvárások: aktív angol nyelvtudás. Német nyelvtudás előny. Feladatok és tapasztalat Go területén.",
			want:  []string{"en", "hu"},
		},
		{
			name:  "English prose with Magyar Telekom company name does not require Hungarian",
			title: "Cloud & AI Platform Engineer",
			desc:  "Magyar Telekom's Data Innovation Tribe is building a modern developer platform on Google Cloud Platform. You will work with Python, Bash, and AI language models.",
			want:  []string{"en"},
		},
		{
			name:  "German security clearance is not German language requirement",
			title: "Data Engineer",
			desc:  "Strong proficiency in modern programming languages such as Python, Rust, or Go.\nEligibility to obtain a German / NATO security clearance.\nPlease send us your CV in English.\nFind more English Speaking Jobs in Germany on Arbeitnow",
			want:  []string{"en"},
		},
		{
			name:  "Arbeitnow English boilerplate ignored on short empty description",
			title: "Software Engineer",
			desc:  "Find more English Speaking Jobs in Germany on Arbeitnow",
			want:  nil,
		},
		{
			name:  "Nofluffjobs Polish English minimum B2 preferably C1",
			title: "QA Engineer",
			desc:  "- English (B2 level at minimum, but preferably C1 or C2)\n- Experience with Playwright.",
			want:  []string{"en"},
		},
		{
			name:  "Polish posting requiring English B2",
			title: "Analityk Biznesowy IT",
			desc:  "Wymagania: Znajomość języka angielskiego na poziomie minimum B2. Oferujemy umowę B2B oraz pracę w zespole.",
			want:  []string{"en", "pl"},
		},
		{
			name:  "Devjobs.at English text requiring German and English B2",
			title: "Software Architect",
			desc:  "We are looking for an architect to design our core platform.\n- Good command of German and English (B2).",
			want:  []string{"de", "en"},
		},
		{
			name:  "Short German seed listing",
			title: "Java Entwickler",
			desc:  "Vor Ort in Wien: Java, Spring Boot und Kafka.",
			want:  []string{"de"},
		},
		{
			name:  "Programming languages only, tiny text",
			title: "Go Developer",
			desc:  "Go, Rust, C++",
			want:  nil,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := extract.DetectRequiredLanguages(tc.title, tc.desc)
			if !slices.Equal(got, tc.want) {
				t.Errorf("DetectRequiredLanguages = %v, want %v", got, tc.want)
			}
		})
	}
}
