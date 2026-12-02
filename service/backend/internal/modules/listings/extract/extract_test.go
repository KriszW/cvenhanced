package extract_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
)

func TestDictionaryLoads(t *testing.T) {
	techs := extract.Technologies()
	if len(techs) < 150 {
		t.Errorf("%d technologies, want about 150", len(techs))
	}
	categories := map[string]int{}
	for _, tech := range techs {
		categories[tech.Category]++
	}
	for _, c := range []string{"language", "backend", "frontend", "mobile", "data", "database", "devops", "cloud"} {
		if categories[c] == 0 {
			t.Errorf("no technology of category %s", c)
		}
	}
}

func TestTechStack(t *testing.T) {
	tests := []struct {
		name        string
		tags        []string
		title, desc string
		want        []string // must be found
		not         []string // must not be found
	}{
		{"golang tag", []string{"golang", "backend"}, "Backend Engineer", "", []string{"Go"}, nil},
		{"go tag", []string{"go"}, "Engineer", "", []string{"Go"}, nil},
		{"Go developer title", nil, "Senior Go Developer", "", []string{"Go"}, nil},
		{"Go Engineer title", nil, "Go Engineer (Remote)", "", []string{"Go"}, nil},
		{"(Go) in title", nil, "Backend Engineer (Go)", "", []string{"Go"}, nil},
		{"Go/Golang", nil, "Software Engineer", "Our stack: Go/Golang, PostgreSQL and Kafka.", []string{"Go", "PostgreSQL", "Kafka"}, nil},
		{"Go in a list", nil, "", "Experience with Python, Go and Rust.", []string{"Python", "Go", "Rust"}, nil},
		{"written in Go", nil, "", "Our services are written in Go and run on Kubernetes.", []string{"Go", "Kubernetes"}, nil},
		{"go-live", nil, "", "You will own the go-live of new features.", nil, []string{"Go"}},
		{"Go-live capitalised", nil, "", "Go-live is planned for March.", nil, []string{"Go"}},
		{"go to market", nil, "", "Help us go to market faster. Go to market strategy matters.", nil, []string{"Go"}},
		{"on the go", nil, "", "Work on the go with our mobile app.", nil, []string{"Go"}},
		{"Go ahead", nil, "", "Go ahead and apply!", nil, []string{"Go"}},
		{"Java not JavaScript", nil, "Java Developer", "", []string{"Java"}, []string{"JavaScript"}},
		{"JavaScript not Java", nil, "JavaScript Developer", "", []string{"JavaScript"}, []string{"Java"}},
		{"both Java and JavaScript", nil, "", "Java, JavaScript and TypeScript.", []string{"Java", "JavaScript", "TypeScript"}, nil},
		{"C, C++ and C#", nil, "", "Skills: C/C++, C# and .NET Core.", []string{"C", "C++", "C#", ".NET"}, nil},
		{"C# alone", nil, "C# Developer", "", []string{"C#"}, []string{"C", "C++"}},
		{"Series C is not C", nil, "", "We raised our Series C last year.", nil, []string{"C"}},
		{"C-level is not C", nil, "", "You report to C-level executives.", nil, []string{"C"}},
		{"C programming", nil, "Embedded Engineer", "Strong C programming skills.", []string{"C"}, nil},
		{"Objective-C", nil, "", "iOS with Objective-C.", []string{"Objective-C", "iOS"}, []string{"C"}},
		{"ASP.NET implies .NET", nil, "", "ASP.NET Core APIs.", []string{"ASP.NET", ".NET"}, nil},
		{"dotnet", []string{"dotnet"}, "", "", []string{".NET"}, nil},
		{"Node.js", nil, "", "Node.js and Express.js backend.", []string{"Node.js", "Express"}, nil},
		{"nodejs tag", []string{"nodejs"}, "", "", []string{"Node.js"}, nil},
		{"Vue.js", nil, "Frontend Developer (Vue.js)", "", []string{"Vue.js"}, nil},
		{"React", nil, "React Developer", "", []string{"React"}, nil},
		{"react the verb", nil, "", "You react quickly to incidents. React to changes calmly.", nil, []string{"React"}},
		{"React Native not React", nil, "React Native Engineer", "", []string{"React Native"}, []string{"React"}},
		{"Next.js implies React", nil, "", "Next.js frontend", []string{"Next.js", "React"}, nil},
		{"R only as a tag", nil, "", "R&D team. Plan R.", nil, []string{"R"}},
		{"R tag", []string{"R"}, "Data Scientist", "", []string{"R"}, nil},
		{"SQL dialects", nil, "", "PostgreSQL, MySQL, T-SQL and SQLite; some NoSQL.", []string{"PostgreSQL", "MySQL", "SQL Server", "SQLite", "NoSQL"}, nil},
		{"Postgres", nil, "", "We use Postgres.", []string{"PostgreSQL"}, []string{"SQL"}},
		{"cloud", nil, "", "AWS, GCP or Microsoft Azure.", []string{"AWS", "GCP", "Azure"}, nil},
		{"google cloud", nil, "", "Google Cloud Platform and BigQuery", []string{"GCP", "BigQuery"}, nil},
		{"k8s", nil, "", "k8s, Docker, Terraform, Helm", []string{"Kubernetes", "Docker", "Terraform", "Helm"}, nil},
		{"Kafka", []string{"kafka"}, "", "", []string{"Kafka"}, nil},
		{"TypeScript TS", nil, "", "TS/JS on the frontend", []string{"TypeScript", "JavaScript"}, nil},
		{"rest of the team", nil, "", "Join the rest of the team.", nil, []string{"REST"}},
		{"REST API", nil, "", "Design REST APIs and gRPC services.", []string{"REST", "gRPC"}, nil},
		{"Spring Boot", nil, "Java Developer (Spring Boot)", "", []string{"Java", "Spring"}, nil},
		{"spring season", nil, "", "Start in spring 2027. Spring is lovely.", nil, []string{"Spring"}},
		{"Hungarian description", nil, "Szenior Go fejlesztő", "Elvárások: Go, PostgreSQL, Docker ismerete.", []string{"Go", "PostgreSQL", "Docker"}, nil},
		{"German description", nil, "Backend Entwickler (m/w/d) Go", "Kenntnisse in Go und Kubernetes, Erfahrung mit AWS.", []string{"Go", "Kubernetes", "AWS"}, nil},
		{"Go Entwickler", nil, "Go Entwickler (m/w/d)", "", []string{"Go"}, nil},
		{"Ruby on Rails", nil, "", "Ruby on Rails monolith", []string{"Ruby on Rails", "Ruby"}, nil},
		{"Ruby the name", nil, "", "Ruby, our recruiter, will call you.", nil, []string{"Ruby"}},
		{"guard rails", nil, "", "We build guard rails for teams.", nil, []string{"Ruby on Rails"}},
		{"Node. at sentence end", nil, "", "Our backend is Node.", nil, nil},
		{"version suffix", nil, "", "Python 3, Java 17 and Vue 3.", []string{"Python", "Java", "Vue.js"}, nil},
		{"Swift and Kotlin", nil, "Mobile Engineer", "Swift, Kotlin, Flutter.", []string{"Swift", "Kotlin", "Flutter", "Dart"}, nil},
		{"terraform tag case", []string{"Terraform"}, "", "", []string{"Terraform"}, nil},
		{"unknown tags ignored", []string{"sales", "marketing", "senior"}, "Sales Manager", "", nil, []string{"Go"}},
		// From the audit of 2026-11-28 (AUDIT.md): words that are not the technology.
		{"Chef de projet", nil, "Chef de projet Senior (Luxe/ Retail)", "Apporter un soutien au Chef de Projet Site.", nil, []string{"Chef"}},
		{"in-house chef", nil, "", "Daily, freshly prepared lunches by our in-house chef. Meals by our in-house Chef.", nil, []string{"Chef"}},
		{"Chef in a list", nil, "", "Configuration management with Ansible, Chef or Puppet.", []string{"Ansible", "Chef", "Puppet"}, nil},
		{"vault of data", nil, "", "Access to an incredible vault of data. Our Vault is open.", nil, []string{"Vault"}},
		{"HashiCorp Vault", nil, "", "Secrets in HashiCorp Vault. Git, Docker, Helm, Vault, Datadog.", []string{"Vault", "Helm", "Datadog"}, nil},
		{"Unity Catalog", nil, "Data Platform Engineer", "Delta Lake és a Unity Catalog használata, Databricks.", []string{"Databricks"}, []string{"Unity"}},
		{"Unity the engine", nil, "Unity Software Engineer", "Experience with Unity on professional projects.", []string{"Unity"}, nil},
		{"Flink the company", nil, "", "400+ customers, including Personio, Enpal, Flink, and Blacklane.", nil, []string{"Flink"}},
		{"Flink in a stack", nil, "", "DataProc, PySpark, Flink, Mongo. Apache Flink streaming.", []string{"Flink", "Spark"}, nil},
		{"point de vue", nil, "", "Votre point de vue unique; sans perdre de vue la qualité.", nil, []string{"Vue.js"}},
		{"Vue in a sentence", nil, "", "UI frameworks like React or Vue. TypeScript and Vue.", []string{"Vue.js", "React", "TypeScript"}, nil},
		{"breed scala", nil, "", "Een breed scala aan klanten.", nil, []string{"Scala"}},
		{"tableau de suivi", nil, "", "Préparation du tableau de suivi de service.", nil, []string{"Tableau"}},
		{"Go preferred", nil, "", "Strong software engineering fundamentals (Go preferred).", []string{"Go"}, nil},
		{"Delphi and Pascal", nil, "", "Experienced in Delphi/Pascal/C#/.NET and GitLab.", []string{"Delphi", "Pascal", "C#", "GitLab"}, nil},
		{"Pascal the name", nil, "", "Pascal, our CTO, will meet you.", nil, []string{"Pascal"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extract.TechStack(tt.tags, tt.title, tt.desc)
			for _, w := range tt.want {
				if !slices.Contains(got, w) {
					t.Errorf("missing %s in %v", w, got)
				}
			}
			for _, n := range tt.not {
				if slices.Contains(got, n) {
					t.Errorf("found %s in %v", n, got)
				}
			}
		})
	}
}

func TestTechStackOrderAndDedupe(t *testing.T) {
	got := extract.TechStack([]string{"golang", "Go"}, "Go Developer", "Go, Docker, Go")
	if strings.Join(got, ",") != "Go,Docker" {
		t.Errorf("got %v, want [Go Docker]", got)
	}
}

func TestSkillName(t *testing.T) {
	for term, want := range map[string]string{"golang": "Go", "Go": "Go", "k8s": "Kubernetes", " PostgreSQL ": "PostgreSQL",
		"react": "React", "node.js": "Node.js"} {
		if got, ok := extract.SkillName(term); !ok || got != want {
			t.Errorf("SkillName(%q) = %q, %v; want %q", term, got, ok, want)
		}
	}
	for _, term := range []string{"backend developer", "go developer", "software engineer", "full stack developer"} {
		if got, ok := extract.SkillName(term); ok {
			t.Errorf("SkillName(%q) = %q: a role, not a skill", term, got)
		}
	}
}

func TestDetectWorkMode(t *testing.T) {
	tests := []struct {
		name                         string
		source                       extract.WorkMode
		title, location, description string
		want                         extract.WorkMode
	}{
		{"source wins", extract.Onsite, "Remote Engineer", "", "", extract.Onsite},
		{"remote title", "", "Senior Go Engineer (Remote)", "", "", extract.Remote},
		{"fully remote", "", "Engineer", "", "This is a fully remote role.", extract.Remote},
		{"100% remote", "", "Engineer", "", "100% remote within Europe", extract.Remote},
		{"work from home", "", "Engineer", "", "Work from home, flexible hours.", extract.Remote},
		{"hybrid", "", "Engineer", "Budapest (hybrid)", "", extract.Hybrid},
		{"hybrid beats remote", "", "Engineer", "", "Hybrid: 2 days in the office, 3 days remote.", extract.Hybrid},
		{"on-site", "", "Engineer", "", "This role is on-site in Vienna.", extract.Onsite},
		{"in office", "", "Engineer", "", "You will work in office five days a week.", extract.Onsite},
		{"on-site perks", "", "Engineer", "", "Perks: on-site yoga and an on-site gym.", extract.WorkModeUnknown},
		{"on-site title", "", "Engineer (On-site)", "", "", extract.Onsite},
		{"no remote", "", "Engineer", "", "No remote work possible.", extract.Onsite},
		{"HU távmunka", "", "Go fejlesztő", "", "100% távmunka lehetséges.", extract.Remote},
		{"HU home office", "", "Fejlesztő", "", "Teljes home office.", extract.Remote},
		{"HU részben távmunka", "", "Fejlesztő", "", "Részben távmunka, heti két nap irodában.", extract.Hybrid},
		{"HU hibrid", "", "Fejlesztő", "Budapest, hibrid", "", extract.Hybrid},
		{"HU heti home office", "", "Fejlesztő", "", "Heti 2 nap home office.", extract.Hybrid},
		{"HU irodai", "", "Fejlesztő", "", "Irodai munkavégzés Budapesten.", extract.Onsite},
		{"HU helyszíni", "", "Fejlesztő", "", "Helyszíni munkavégzés.", extract.Onsite},
		{"DE remote", "", "Entwickler", "", "Remote aus ganz Deutschland.", extract.Remote},
		{"DE Homeoffice", "", "Entwickler", "", "100% Homeoffice.", extract.Remote},
		{"DE hybrid", "", "Entwickler", "", "Hybrides Arbeiten: 2 Tage Homeoffice.", extract.Hybrid}, //nolint:misspell // German
		{"DE vor Ort", "", "Entwickler", "", "Arbeit vor Ort in Wien.", extract.Onsite},
		{"DE im Büro", "", "Entwickler", "", "Arbeiten im Büro in Graz.", extract.Onsite},
		{"title beats description", "", "Remote Go Engineer", "", "Our office is on-site friendly.", extract.Remote},
		{"nothing", "", "Engineer", "Berlin", "Great team.", extract.WorkModeUnknown},
		{"remoteness is not remote", "", "Engineer", "", "Remoteness of the area.", extract.WorkModeUnknown},
		// From the audit of 2026-11-28 (AUDIT.md).
		{"anchor days", "", "Director", "London", "In-office culture: three anchor days, Mondays, Tuesdays and Thursdays.", extract.Hybrid},
		{"hybrid cloud", "", "DevOps Architect", "Budapest", "Multi-cloud and hybrid-cloud architectures, hybrid connectivity.", extract.WorkModeUnknown},
		{"hybrid products, remote-first", "", "Engineer", "", "Secure our cloud-native and hybrid products. We're remote-first.", extract.Remote},
		{"option to work from home", "", "Developer", "Vienna", "Flexible working hours and the option to work from home.", extract.Hybrid},
		{"remote working possibility", "", "Engineer", "Budapest", "Remote working possibility (available within Hungary).", extract.Hybrid},
		{"remote monitoring product", "", "Engineer", "Paris", "Our Car Traffic Remote Monitoring product.", extract.WorkModeUnknown},
		{"Dutch hybride", "", "Projectmanager", "Veenendaal", "Hybride werken, vanuit huis of op kantoor.", extract.Hybrid},
		{"several LinkedIn tags", "", "Engineer", "", "#LI-Remote #LI-Hybrid #LI-Onsite", extract.WorkModeUnknown},
		{"one LinkedIn tag", "", "Engineer", "", "#LI-Remote", extract.Remote},
	}
	for _, tt := range tests {
		if got := extract.DetectWorkMode(tt.source, tt.title, tt.location, tt.description); got != tt.want {
			t.Errorf("%s: got %s, want %s", tt.name, got, tt.want)
		}
	}
}

func TestDetectSeniority(t *testing.T) {
	tests := []struct {
		title string
		want  extract.Seniority
	}{
		{"Senior Go Engineer", extract.Senior},
		{"Sr. Backend Developer", extract.Senior},
		{"Junior Frontend Developer", extract.Junior},
		{"Jr Data Analyst", extract.Junior},
		{"Mid-level Software Engineer", extract.Mid},
		{"Medior Java fejlesztő", extract.Mid},
		{"Staff Engineer", extract.Lead},
		{"Senior Staff Engineer", extract.Lead},
		{"Principal Engineer", extract.Lead},
		{"Tech Lead (Go)", extract.Lead},
		{"Software Engineering Intern", extract.Intern},
		{"Werkstudent Softwareentwicklung (m/w/d)", extract.Intern},
		{"Gyakornok szoftverfejlesztő", extract.Intern},
		{"Szenior Go fejlesztő", extract.Senior},
		{"Pályakezdő fejlesztő", extract.Junior},
		{"Lead Generation Specialist", extract.SeniorityUnknown},
		{"Software Engineer", extract.SeniorityUnknown},
		{"Associate Software Engineer – Web Scraping", extract.Junior},
		{"Associate Director, Financial Services", extract.Lead},
	}
	for _, tt := range tests {
		if got := extract.DetectSeniority("", tt.title); got != tt.want {
			t.Errorf("%q: got %s, want %s", tt.title, got, tt.want)
		}
	}
	if got := extract.DetectSeniority(extract.Junior, "Senior Engineer"); got != extract.Junior {
		t.Errorf("the source's value lost: %s", got)
	}
}

func TestEmploymentType(t *testing.T) {
	tests := []struct {
		source             string
		title, description string
		want               extract.EmploymentType
	}{
		{"full_time", "", "", extract.FullTime},
		{"Full-time", "", "", extract.FullTime},
		{"FULL_TIME", "", "", extract.FullTime},
		{"contractor", "", "", extract.Contract},
		{"freelance", "", "", extract.Contract},
		{"part_time", "", "", extract.PartTime},
		{"internship", "", "", extract.Internship},
		{"", "Go Developer (B2B)", "", extract.B2B},
		{"", "Backend Engineer | 25 000–30 000 PLN net (B2B)", "", extract.B2B},
		{"", "Business Developer", "Sell our B2B SaaS to enterprises.", extract.EmploymentUnknown},
		{"", "Engineer", "We offer a B2B contract or full-time employment.", extract.B2B},
		{"", "Contract Go Developer", "", extract.Contract},
		{"", "Entwickler (Teilzeit)", "", extract.PartTime},
		{"", "Engineer", "Vollzeit, unbefristet.", extract.FullTime},
		{"", "Engineer", "Teljes munkaidős állás.", extract.FullTime},
		{"", "Engineer", "Részmunkaidős pozíció.", extract.PartTime},
		{"", "Engineer", "Full-time position with a permanent contract.", extract.FullTime},
		{"", "Engineer", "Great team.", extract.EmploymentUnknown},
		{"", "Director of Software Engineering", "Manage budget, headcount, and vendor/contractor relationships.", extract.EmploymentUnknown},
		{"", "Engineer", "You will work as a contractor for 6 months.", extract.Contract},
	}
	for _, tt := range tests {
		got := extract.DetectEmploymentType(extract.ParseEmploymentType(tt.source), tt.title, tt.description)
		if got != tt.want {
			t.Errorf("%q %q %q: got %s, want %s", tt.source, tt.title, tt.description, got, tt.want)
		}
	}
}

func i64(v int64) *int64 { return &v }

func TestParseSalary(t *testing.T) {
	tests := []struct {
		text     string
		min, max *int64
		currency string
		period   string
	}{
		{"€60k–80k", i64(6_000_000), i64(8_000_000), "EUR", "year"},
		{"60.000 - 80.000 EUR brutto/Jahr", i64(6_000_000), i64(8_000_000), "EUR", "year"},
		{"800 000 – 1 200 000 Ft/hó", i64(80_000_000), i64(120_000_000), "HUF", "month"},
		{"800 000 - 1 200 000 HUF bruttó", i64(80_000_000), i64(120_000_000), "HUF", "month"},
		{"bruttó 900e Ft", i64(90_000_000), i64(90_000_000), "HUF", "month"},
		{"25 000–30 000 PLN net (B2B)", i64(2_500_000), i64(3_000_000), "PLN", "month"},
		{"$120,000 - $150,000", i64(12_000_000), i64(15_000_000), "USD", "year"},
		{"$50 - $70 per hour", i64(5_000), i64(7_000), "USD", "hour"},
		{"€500/day", i64(50_000), i64(50_000), "EUR", "day"},
		{"up to €90k", nil, i64(9_000_000), "EUR", "year"},
		{"ab 55.000 € jährlich", i64(5_500_000), nil, "EUR", "year"},
		{"£45,000 - £55,000 per annum", i64(4_500_000), i64(5_500_000), "GBP", "year"},
		{"CHF 120'000 - 140'000", i64(12_000_000), i64(14_000_000), "CHF", "year"},
		{"4.500 - 5.500 EUR / Monat", i64(450_000), i64(550_000), "EUR", "month"},
		{"1,2–1,5M Ft/év", i64(120_000_000), i64(150_000_000), "HUF", "year"},
		{"€25.50/h", i64(2_550), i64(2_550), "EUR", "hour"},
	}
	for _, tt := range tests {
		s, ok := extract.ParseSalary(tt.text)
		if !ok {
			t.Errorf("%q: not parsed", tt.text)
			continue
		}
		if !eq(s.Min, tt.min) || !eq(s.Max, tt.max) || s.Currency != tt.currency || s.Period != tt.period {
			t.Errorf("%q: got %s..%s %s/%s, want %s..%s %s/%s", tt.text, show(s.Min), show(s.Max), s.Currency, s.Period,
				show(tt.min), show(tt.max), tt.currency, tt.period)
		}
	}
	for _, text := range []string{"Competitive", "", "60k-80k", "DOE"} {
		if s, ok := extract.ParseSalary(text); ok {
			t.Errorf("%q parsed as %+v", text, s)
		}
	}
}

func eq(a, b *int64) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

// Salaries stated in descriptions, from the audit of 2026-11-28 (AUDIT.md).
func TestSalaryInText(t *testing.T) {
	tests := []struct {
		text     string
		min, max *int64
		currency string
		period   string
	}{
		{"Benefits\n💵 Base salary: $110k–$130k USD, depending on knowledge, skills, experience.", i64(11_000_000), i64(13_000_000), "USD", "year"},
		{"💰 A yearly salary between €65k – €100k base salary\n📈 70/30 uncapped OTE → Total OTE €93k – €142k", i64(6_500_000), i64(10_000_000), "EUR", "year"},
		{"Gehalt: 1.500 Euro pro Monat (brutto) bei 20 Stunden / Woche", i64(150_000), i64(150_000), "EUR", "month"},
		{"Praktikum in Vollzeit (40 Std./Woche)\nGehalt: 1900 €/Monat (Pflichtpraktikum) oder 2425 €/Monat", i64(190_000), i64(190_000), "EUR", "month"},
		{"workingHUF 15.5M – HUF 21M compensation rangeOffers equity", i64(1_550_000_000), i64(2_100_000_000), "HUF", "year"},
		{"Bachelor's degree required.\n$110,000-$135,000\nWe are an equal opportunity employer.", i64(11_000_000), i64(13_500_000), "USD", "year"},
		{"Base Salary Range\n$265,000—$320,000 USD\nBring Your Whole Self", i64(26_500_000), i64(32_000_000), "USD", "year"},
		{"- Work with mentors to set goals\n$75,000 to $85,000 OTE\nIn accordance with Colorado's Equal Pay Act", i64(7_500_000), i64(8_500_000), "USD", "year"},
		{"6-month internship with a gross monthly salary of EUR 2,500 on a full-time basis.", i64(250_000), i64(250_000), "EUR", "month"},
		{"Stawka (ustalana indywidualnie): 175 - 195 PLN netto + VAT / h", i64(17_500), i64(19_500), "PLN", "hour"},
	}
	for _, tt := range tests {
		s, ok := extract.SalaryInText(tt.text)
		if !ok {
			t.Errorf("%q: not found", tt.text)
			continue
		}
		if !eq(s.Min, tt.min) || !eq(s.Max, tt.max) || s.Currency != tt.currency || s.Period != tt.period {
			t.Errorf("%q: got %s..%s %s/%s, want %s..%s %s/%s", tt.text, show(s.Min), show(s.Max), s.Currency, s.Period,
				show(tt.min), show(tt.max), tt.currency, tt.period)
		}
	}
	for _, text := range []string{
		"A dedicated annual L&D budget of €2000 for your individual development.",
		"Following the close of a $200M Series B, valuing the company at $1.4 billion.",
		"$500 stipend for remote office setup in first year + $400 each following year",
		"Éves bruttó 420.000 Ft-os cafeteriával és vállalati országbérlettel várunk.",
		"EUR 65,- netto vitaliteitsbudget voor iedereen.",
		"Professional Development Reimbursement of $2,500 each year",
		"Competitive salary and equity packages, including a 401k plan.",
		"We raised €30 million last year and serve 400 customers.",
	} {
		if s, ok := extract.SalaryInText(text); ok {
			t.Errorf("%q read as a salary: %+v", text, s)
		}
	}
}

func TestWordInText(t *testing.T) {
	for _, tt := range []struct {
		name, text string
		want       bool
	}{
		{"Chef", "Chef de projet", true},
		{"Unity", "the Unity Catalog", true},
		{"CSS", `<p class="css-k4eprn">`, true},
		{"Vue.js", "point de vue", true},
		{"Kotlin", "A Java team.", false},
		{"Go", "go to market", false}, // two-letter aliases are left out: "go" is everywhere
	} {
		if got := extract.WordInText(tt.name, tt.text); got != tt.want {
			t.Errorf("WordInText(%q, %q) = %v", tt.name, tt.text, got)
		}
	}
}

func show(v *int64) string {
	if v == nil {
		return "-"
	}
	return strconv.FormatInt(*v, 10)
}

func TestSalaryFromAmounts(t *testing.T) {
	s, ok := extract.SalaryFromAmounts(120000, 90000, "usd", "")
	if !ok || *s.Min != 9_000_000 || *s.Max != 12_000_000 || s.Currency != "USD" || s.Period != "year" {
		t.Errorf("got %+v", s)
	}
	if _, ok := extract.SalaryFromAmounts(0, 0, "USD", ""); ok {
		t.Error("zero amounts gave a salary")
	}
}

func TestCompanyKey(t *testing.T) {
	groups := [][]string{
		{"Acme Kft.", "ACME kft", "Acme"},
		{"Acme GmbH & Co. KG", "Acme GmbH", "acme"},
		{"Acme, Inc.", "Acme Inc", "The Acme LLC"},
		{"Példa Zrt.", "Pelda Zrt", "PÉLDA"},
		{"Firma sp. z o.o.", "Firma Sp. z o. o.", "FIRMA S.A."},
		{"Firma s.r.o.", "firma"},
		{"Acme Ltd", "Acme Limited", "ACME Ltd."},
	}
	for _, g := range groups {
		want := extract.CompanyKey(g[0])
		if want == "" {
			t.Errorf("%q gives an empty key", g[0])
		}
		for _, name := range g[1:] {
			if got := extract.CompanyKey(name); got != want {
				t.Errorf("CompanyKey(%q) = %q, want %q (as %q)", name, got, want, g[0])
			}
		}
	}
	if extract.CompanyKey("Acme Bt.") == extract.CompanyKey("Acmex") {
		t.Error("different companies share a key")
	}
}

func TestTitleKey(t *testing.T) {
	groups := [][]string{
		{"Senior Go Engineer", "Senior Go Engineer (m/w/d)", "senior go engineer (f/m/x)", "Senior Go Engineer (all genders)",
			"Senior Go Engineer - Remote", "Senior Go Engineer (Remote)", "SENIOR GO ENGINEER (w/m/d)"},
		{"Backend Entwickler", "Backend-Entwickler (m/w/divers)", "Backend Entwickler (gn)"},
	}
	for _, g := range groups {
		want := extract.TitleKey(g[0])
		for _, title := range g[1:] {
			if got := extract.TitleKey(title); got != want {
				t.Errorf("TitleKey(%q) = %q, want %q", title, got, want)
			}
		}
	}
	if got := extract.CleanTitle("Go Developer (m/w/d)"); got != "Go Developer" {
		t.Errorf("CleanTitle = %q", got)
	}
	if extract.TitleKey("Senior Go Engineer") == extract.TitleKey("Senior Java Engineer") {
		t.Error("different titles share a key")
	}
}

func TestText(t *testing.T) {
	in := `<h3>About</h3><p>We build <strong>things</strong>&nbsp;&amp; more.</p><ul><li>Go</li><li>SQL</li></ul><script>x()</script><p></p><p>Bye</p>`
	want := "About\nWe build things & more.\n- Go\n- SQL\nBye"
	if got := extract.Text(in, true); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
	long := strings.Repeat("é", extract.MaxDescriptionRunes+10)
	if got := extract.Text(long, false); len([]rune(got)) != extract.MaxDescriptionRunes {
		t.Errorf("not capped: %d runes", len([]rune(got)))
	}
	if got := extract.OneLine("  Acme &amp; Co\n "); got != "Acme & Co" {
		t.Errorf("OneLine = %q", got)
	}
	// Escaped once more by the source: no tags (nor their class names) are left.
	escaped := `&lt;p class="css-k4eprn"&gt;Office-first&amp;nbsp;setup&lt;/p&gt;&lt;ul&gt;&lt;li&gt;Go&lt;/li&gt;&lt;/ul&gt;`
	if got := extract.Text(escaped, true); got != "Office-first setup\n- Go" {
		t.Errorf("escaped HTML: got %q", got)
	}
}

func TestParseJobPosting(t *testing.T) {
	page := []byte(`<html><head><script type="application/ld+json">{"@context":"https://schema.org","@graph":[{"@type":"Organization","name":"X"},
	{"@type":"JobPosting","title":"Go Developer (m/w/d)","description":"<p>Go and AWS</p>","datePosted":"2026-11-27T08:00:00+01:00",
	"employmentType":["FULL_TIME"],"hiringOrganization":{"@type":"Organization","name":"Acme GmbH"},
	"jobLocation":[{"@type":"Place","address":{"addressLocality":"Wien","addressCountry":"AT"}}],
	"baseSalary":{"@type":"MonetaryAmount","currency":"EUR","value":{"@type":"QuantitativeValue","minValue":55000,"maxValue":70000.5,"unitText":"YEAR"}}}]}</script></head></html>`)
	blocks := extract.FindJSONLD(page)
	if len(blocks) != 1 {
		t.Fatalf("%d blocks", len(blocks))
	}
	jp, ok := extract.ParseJobPosting(blocks[0])
	if !ok {
		t.Fatal("no JobPosting")
	}
	if jp.Title != "Go Developer (m/w/d)" || jp.Company != "Acme GmbH" || jp.EmploymentType != "FULL_TIME" ||
		jp.DatePosted == nil || jp.DatePosted.Hour() != 7 || len(jp.Cities) != 1 || jp.Cities[0] != "Wien" ||
		len(jp.Countries) != 1 || jp.Countries[0] != "AT" {
		t.Errorf("got %+v", jp)
	}
	if jp.Salary == nil || *jp.Salary.Min != 5_500_000 || *jp.Salary.Max != 7_000_000 || jp.Salary.Period != "year" {
		t.Errorf("salary %+v", jp.Salary)
	}
	remote, ok := extract.ParseJobPosting([]byte(`[{"@type":"JobPosting","title":"T","jobLocationType":"TELECOMMUTE",
		"applicantLocationRequirements":[{"@type":"Country","name":"Germany"},{"@type":"Country","name":"Austria"}]}]`))
	if !ok || !remote.Remote || remote.RemoteText != "Germany, Austria" {
		t.Errorf("remote %+v", remote)
	}
	if _, ok := extract.ParseJobPosting([]byte(`{"@type":"Organization"}`)); ok {
		t.Error("an Organization is not a JobPosting")
	}
}
