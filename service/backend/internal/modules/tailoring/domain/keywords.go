package domain

import (
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
)

// The deterministic keyword match (no AI): the technologies, tools and named methods a listing
// asks for, and which of them the main CV mentions. It is cheap and explainable, and it is also
// the backstop of the honesty check: a keyword the listing asks for and the CV lacks is a gap,
// and a rephrased text may not mention a gap.
//
// A keyword is a word of the listing's requirements and nice-to-haves (its description when it
// has neither) that looks like a name: written with capitals inside (PostgreSQL, iOS), in capitals
// (AWS, CI/CD), with + # . / (C++, C#, Node.js), or capitalised in the middle of a sentence (Go,
// Kubernetes), or an item that is just one or two such words. Generic words (Experience,
// Knowledge, Senior, …) are never keywords. Neighbouring keyword words form one keyword
// ("Spring Boot").

// MaxListingKeywords bounds the keywords taken from one listing.
const MaxListingKeywords = 40

// ListingKeywords returns the keywords of a listing, in order of appearance, once each.
func ListingKeywords(l contracts.JobListing) []string {
	items := append(append([]string{}, l.Requirements...), l.NiceToHave...)
	if len(items) == 0 {
		items = splitLines(l.DescriptionText)
	}
	var found []string
	for _, item := range items {
		found = append(found, itemKeywords(item, l.Language)...)
	}
	return uniqueFold(found, MaxListingKeywords)
}

func splitLines(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

type rawWord struct {
	text string
	// first: the first word of its sentence (capitalised anyway).
	first bool
	// breakAfter: punctuation follows, so it does not join the next word.
	breakAfter bool
}

// splitWords cuts an item into words as written (case kept), marking sentence starts.
func splitWords(item string) []rawWord {
	var out []rawWord
	var cur strings.Builder
	sentenceStart := true
	flush := func(breakAfter bool) {
		w := strings.Trim(cur.String(), ".-/")
		cur.Reset()
		if w == "" {
			if breakAfter && len(out) > 0 {
				out[len(out)-1].breakAfter = true
			}
			return
		}
		out = append(out, rawWord{text: w, first: sentenceStart, breakAfter: breakAfter})
		sentenceStart = false
	}
	rs := []rune(item)
	for i, r := range rs {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '+' || r == '#':
			cur.WriteRune(r)
		case r == '.' || r == '/' || r == '-':
			next := rune(0)
			if i+1 < len(rs) {
				next = rs[i+1]
			}
			if unicode.IsLetter(next) || unicode.IsDigit(next) {
				cur.WriteRune(r)
				continue
			}
			flush(true)
			if r == '.' {
				sentenceStart = true
			}
		case unicode.IsSpace(r):
			flush(false)
		default:
			flush(true)
			if r == '!' || r == '?' || r == ':' || r == ';' || r == '•' || r == '·' {
				sentenceStart = true
			}
		}
	}
	flush(true)
	return out
}

// looksLikeName reports whether a word is written like a name (see the package comment); the
// first word of a sentence counts only for its inner capitals, symbols or all-caps.
func looksLikeName(w rawWord, lang string) bool {
	text := w.text
	if isStopWord(text) || !hasLetter(text) {
		return false
	}
	r, size := utf8.DecodeRuneInString(text)
	rest := text[size:]
	if strings.ContainsAny(text, "+#") || strings.ContainsAny(strings.TrimLeft(text, "."), "./") || strings.HasPrefix(text, ".") {
		return true
	}
	if strings.IndexFunc(rest, unicode.IsUpper) >= 0 {
		return true // PostgreSQL, iOS, AWS
	}
	if utf8.RuneCountInString(text) >= 2 && strings.ToUpper(text) == text && strings.ToLower(text) != text {
		return true
	}
	if unicode.IsUpper(r) && !w.first && baseLanguage(lang) != "de" {
		return true // capitalised mid-sentence (German capitalises every noun, so not there)
	}
	return techTerms[strings.Join(Tokens(text), " ")]
}

// techTerms are names of common technologies, recognised however they are written (also in a
// German listing, or lower case). Words that are also ordinary words (go, rest, spring) are left
// to the rules above.
var techTerms = func() map[string]bool {
	words := strings.Fields(`
kubernetes k8s docker podman terraform ansible puppet chef helm istio nginx apache postgresql postgres
mysql mariadb mongodb redis kafka rabbitmq elasticsearch opensearch kibana grafana prometheus loki
opentelemetry jaeger python java javascript typescript kotlin scala rust golang php ruby rails django
flask fastapi laravel symfony react angular vue svelte nextjs node.js nodejs deno graphql grpc openapi
swagger aws azure gcp bigquery snowflake databricks airflow dbt spark hadoop hive tableau powerbi linux
unix git gitlab github bitbucket jenkins circleci argocd sql nosql html css sass tailwind figma jira
confluence scrum kanban devops sre tdd bdd ci/cd microservices serverless lambda cloudformation pulumi
dynamodb cassandra sqlite oracle firebase supabase webpack vite jest cypress playwright selenium junit
maven gradle bash powershell perl haskell elixir erlang clojure swift flutter dart android ios xamarin
unity pandas numpy pytorch tensorflow keras scikit-learn llm nlp sap salesforce excel matlab solidity
c++ c# .net dotnet objective-c webassembly wasm oauth openid saml ldap
`)
	m := make(map[string]bool, len(words))
	for _, w := range words {
		m[strings.Join(Tokens(w), " ")] = true
	}
	return m
}()

func hasLetter(s string) bool { return strings.IndexFunc(s, unicode.IsLetter) >= 0 }

func itemKeywords(item, lang string) []string {
	words := splitWords(item)
	var content []rawWord
	for _, w := range words {
		if !isStopWord(w.text) && !isNumberLike(w.text) {
			content = append(content, w)
		}
	}
	// An item that is just a name or two ("Kubernetes", "Spring Boot") is a keyword as a whole.
	if len(words) <= 3 && len(content) >= 1 && len(content) <= 2 && unicode.IsUpper(firstRune(content[0].text)) {
		names := make([]string, len(content))
		for i, w := range content {
			names[i] = w.text
		}
		if len(content) == 1 || isAdjacent(words, content) {
			return []string{strings.Join(names, " ")}
		}
		return names
	}
	var out []string
	var run []string
	end := func() {
		if len(run) > 0 {
			out = append(out, strings.Join(run, " "))
			run = nil
		}
	}
	for _, w := range words {
		if looksLikeName(w, lang) {
			run = append(run, w.text)
			if w.breakAfter || len(run) == 3 {
				end()
			}
			continue
		}
		end()
	}
	end()
	return out
}

func firstRune(s string) rune {
	r, _ := utf8.DecodeRuneInString(s)
	return r
}

// isAdjacent reports whether the content words follow each other directly in words.
func isAdjacent(words, content []rawWord) bool {
	for i := range words {
		if words[i].text == content[0].text && i+1 < len(words) && words[i+1].text == content[1].text && !words[i].breakAfter {
			return true
		}
	}
	return false
}

func isNumberLike(s string) bool {
	return strings.IndexFunc(s, unicode.IsLetter) < 0
}

func isStopWord(s string) bool { return stopWords[Fold(s)] }

// stopWords are generic words of requirements (en, hu, de) that are never keywords.
var stopWords = func() map[string]bool {
	words := strings.Fields(`
a an and or the of in on at for to with without from by as is are be been being will would should must can
we you our your their they it its this that these those who which what when where how why
experience experienced years year yrs plus nice have has having good great strong solid deep excellent
basic advanced proven working knowledge understanding familiarity familiar ability able skills skill
proficiency proficient hands hands-on expertise expert background degree bachelor bachelors master masters
phd university education field related relevant similar equivalent least minimum preferred required
requirement requirements responsibilities benefits bonus ideal ideally candidate candidates role team
teams environment environments work working company job position opportunity including include includes
e.g eg i.e ie etc such like other others new modern large scale high level fluent written spoken
communication communicate collaborative collaboration mindset passion passionate motivated self
senior junior mid lead principal staff medior intern internship full part time remote hybrid onsite
office us join looking seek seeking offer offers apply application please also any all some more most
very well use using used build building develop developing development design designing maintain
maintaining production systems system services service tools tool technologies technology frameworks
framework languages language programming software engineer engineers engineering developer developers
tapasztalat tapasztalatod tapasztalattal ismeret ismerete ismereted ismerete jo jó eros erős legalabb
legalább ev év eves éves elony előny elonyt előnyt felsofoku felsőfokú kozepfoku középfokú alapfoku
alapfokú es és vagy a az egy van vagy vagyunk keresunk keresünk szamara számára terulet terület munka
munkatapasztalat vegzettseg végzettség diploma kepesseg képesség keszseg készség nyelvtudas nyelvtudás
csapat csapatban fejlesztes fejlesztés fejleszto fejlesztő mernok mérnök tudas tudás magabiztos
erfahrung erfahrungen kenntnisse kenntnis berufserfahrung studium ausbildung abschluss jahre jahren
teamfahigkeit teamfähigkeit kommunikationsfahigkeit kommunikationsfähigkeit deutschkenntnisse
englischkenntnisse sprachkenntnisse arbeitsweise bereich bereichen entwicklung umgang wissen verstandnis
verständnis freude spass spaß interesse bereitschaft fahigkeit fähigkeit vorteil vorteilhaft und oder mit
von zu fur für im in der die das den dem des ein eine einer einem sehr gute guter gutes sicherer sicheres
idealerweise wunschenswert wünschenswert mindestens sie ihr ihre wir uns unser unsere team teams kunden
aufgaben arbeit zusammenarbeit verantwortung qualitat qualität losungen lösungen anwendungen projekte
projekten systeme systemen informatik
`)
	m := make(map[string]bool, len(words))
	for _, w := range words {
		m[Fold(w)] = true
	}
	return m
}()

// KeywordMatch is the deterministic match of a listing's keywords and a CV.
type KeywordMatch struct {
	Keywords []string
	Matched  []string
	Missing  []string
	// Score is the share of keywords the CV mentions, 0-100 (0 without keywords).
	Score int
}

// MatchKeywords checks which keywords the CV (its corpus) mentions.
func MatchKeywords(keywords []string, cv *Corpus) KeywordMatch {
	m := KeywordMatch{Keywords: append([]string{}, keywords...), Matched: []string{}, Missing: []string{}}
	for _, k := range keywords {
		if cv.HasPhrase(k) {
			m.Matched = append(m.Matched, k)
		} else {
			m.Missing = append(m.Missing, k)
		}
	}
	if len(keywords) > 0 {
		m.Score = int(math.Round(100 * float64(len(m.Matched)) / float64(len(keywords))))
	}
	return m
}
