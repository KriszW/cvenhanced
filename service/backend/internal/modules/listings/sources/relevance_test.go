package sources

import "testing"

func TestIsITJob(t *testing.T) {
	tests := []struct {
		title string
		tags  []string
		want  bool
	}{
		// IT jobs by their title.
		{"Software-Entwickler (m/w/d)", nil, true},
		{"IT-Systemadministrator (m/w/d)", nil, true},
		{"Softwareentwicklerin Backend (m/w/d)", nil, true},
		{"Senior Go Entwickler (m/w/d)", nil, true},
		{"Applikations-Entwickler Java 100%", nil, true},
		{"Fachinformatiker für Anwendungsentwicklung (m/w/d)", nil, true},
		{"Wirtschaftsinformatiker (m/w/d) ERP", nil, true},
		{"Datenbankadministrator (m/w/d)", nil, true},
		{"Netzwerkadministrator:in", nil, true},
		{"Administrateur systèmes et réseaux f/h", nil, true},
		{"Senior Backend Engineer (Kotlin) - Cards", nil, true},
		{"Senior/Staff Platform Engineer (m/f/x)", nil, true},
		{"DevOps/ML Engineer (m/f/d)", nil, true},
		{"Senior Data Engineer (w/m/d)", nil, true},
		{"Staff Data Scientist", nil, true},
		{"QA Engineer (NL)", nil, true},
		{"Testautomatisierer (m/w/d)", nil, true},
		{"Applikations-Tester – eBanking & Mobile Applications 60%", nil, true},
		{"AI Architect", nil, true},
		{"Lead Solution Architect", nil, true},
		{"Forward Deployed Engineer", nil, true},
		{"Senior Systems & Network Engineer (80–100%)", nil, true},
		{"Werkstudent IT-Support (m/w/d)", nil, true},
		{"Stage AI Developer", nil, true},
		{"Senior Frontend Developer React/TypeScript (m/w/d)", nil, true},
		{"Backend fejlesztő (Go)", nil, true},
		{"Rendszergazda", nil, true},
		{"Kubernetes Specialist", nil, true}, // a technology of the dictionary
		// IT jobs by their tag.
		{"Lead Architect – Digital Assets & Tokenization", []string{"Software Development"}, true},
		{"Head of Product", []string{"Product & Technology"}, true},
		{"Fachkraft (m/w/d)", []string{"IT"}, true},

		// Not IT jobs.
		{"Sales Engineer", nil, false},
		{"Senior Solutions Engineer - DACH", []string{"Sales Engineering"}, false},
		{"Elektroniker für Energie- und Gebäudetechnik (m/w/d)", nil, false},
		{"Kfz-Mechatroniker:in / Kfz-Mechaniker:in (m/w/d) – Campervan-Flotte Stuttgart", []string{"Maintenance & Repair"}, false},
		{"Senior Avionics System Engineer", []string{"Engineering"}, false},
		{"Product Certification Engineer, Fuel Cell Systems", []string{"Engineering Services"}, false},
		{"Ingénieur en automatisme H/F", []string{"Ingénierie"}, false},
		{"Business Developer Junior Romandie – Healthtech", []string{"Business Development"}, false},
		{"Personalentwickler (m/w/d)", nil, false},
		{"Üzletfejlesztő", nil, false},
		{"Teamleiter Jahresabschluss / Steuerberater (m/w/d)", []string{"Remote"}, false},
		{"Team Lead Customer Support (f/m/d)", nil, false},
		{"Corporate Development Manager", nil, false},
		{"Senior Analyst Financial and Regulatory Information / Asset Management", nil, false},
		{"Chef de projet Senior (Luxe/ Retail)", nil, false},
		{"Salesforce Account Executive", nil, false},
		{"Pathologist (AI & Digital Pathology)", []string{"Medical"}, false},
		{"Architekt (m/w/d) Hochbau", nil, false},
		{"Make it happen: Store Manager", nil, false}, // "it", the pronoun
	}
	for _, tt := range tests {
		if got := IsITJob(tt.title, tt.tags); got != tt.want {
			t.Errorf("IsITJob(%q, %q) = %v, want %v", tt.title, tt.tags, got, tt.want)
		}
	}
}
