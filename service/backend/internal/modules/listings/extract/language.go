package extract

import (
	"regexp"
	"slices"
	"strings"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
)

// arbeitnowFooter removes the boilerplate line Arbeitnow appends to every description
// ("Find more English Speaking Jobs in Germany on Arbeitnow").
var arbeitnowFooter = regexp.MustCompile(`(?im)^\s*find\s+(?:more\s+)?[^\n]*\bjobs\b[^\n]*\bon\s+arbeitnow\s*$`)

// parenRe matches parenthetical segments so a nested optional clause such as
// "(Englischkenntnisse von Vorteil)" can be judged on its own when it names a language.
var parenRe = regexp.MustCompile(`\(([^()]{1,200})\)`)

// programmingLanguageNoise removes phrases where "language" / "Sprache" / "nyelv" refers to code,
// AI models, or domain jargon rather than spoken languages.
var programmingLanguageNoise = []string{
	"programming languages", "programming language", "scripting languages", "scripting language",
	"query languages", "query language", "markup languages", "markup language",
	"assembly languages", "assembly language", "large language models", "large language model",
	"small language models", "small language model", "visual language models", "visual language model",
	"language models", "language model", "natural language processing", "natural language understanding",
	"natural language generation", "domain specific language", "domain specific languages",
	"programmiersprachen", "programmiersprache", "fachbereichs sprache", "it sprache", "fachsprache",
	"programozasi nyelvek", "programozasi nyelv", "szamitogepes nyelv",
}

type langSpec struct {
	code string
	// aliases are folded whole-word names for the language (EN, DE, HU, native).
	aliases []string
	// compounds are folded whole-word tokens that unambiguously mean language proficiency on
	// their own (e.g. "deutschkenntnisse", "english speaking").
	compounds []string
	// nonLangNext are words immediately after a language alias that mark it as a nationality,
	// company, location or legal phrase rather than a spoken language requirement.
	nonLangNext []string
}

var langSpecs = []langSpec{
	{
		code:    "en",
		aliases: []string{"english", "englisch", "englische", "englischen", "englischer", "angol", "angolul", "angielski", "angielskiego", "anglais", "engels", "ingles", "inglese"},
		compounds: []string{
			"englischkenntnisse", "englischsprachig", "englischsprachige", "englischsprachigen",
			"english speaking", "angol nyelvtudas", "angol nyelv", "angol nyelvismeret",
			"in englischer sprache", "jezyka angielskiego", "jezyk angielski",
		},
		nonLangNext: []string{"law", "channel", "heritage", "premier", "football", "breakfast"},
	},
	{
		code:    "de",
		aliases: []string{"german", "deutsch", "deutsche", "deutschen", "deutscher", "nemet", "nemetul", "niemiecki", "niemieckiego", "allemand", "duits", "aleman", "tedesco"},
		compounds: []string{
			"deutschkenntnisse", "deutschsprachig", "deutschsprachige", "deutschsprachigen",
			"german speaking", "nemet nyelvtudas", "nemet nyelv", "nemet nyelvismeret",
			"in deutscher sprache", "jezyka niemieckiego", "jezyk niemiecki",
		},
		nonLangNext: []string{
			"security", "nato", "citizenship", "market", "clients", "client", "customers", "customer",
			"company", "companies", "law", "labor", "labour", "tax", "office", "offices", "branch",
			"subsidiary", "headquarters", "manufacturing", "automotive", "industry", "banking", "bank",
			"economy", "government", "federal", "public", "defense", "defence", "standort", "standorten",
			"markt", "kunden", "recht", "unternehmen", "bahn", "post", "telekom",
		},
	},
	{
		code:    "hu",
		aliases: []string{"hungarian", "ungarisch", "ungarische", "ungarischen", "magyar", "magyarul", "wegierski", "hongrois", "hongaars"},
		compounds: []string{
			"ungarischkenntnisse", "ungarischsprachig", "hungarian speaking",
			"magyar nyelvtudas", "magyar nyelv", "magyar nyelvismeret", "anyanyelvi magyar",
		},
		nonLangNext: []string{
			"telekom", "nemzeti", "bank", "post", "posta", "allam", "allamkincstar", "orszag",
			"market", "clients", "client", "company", "companies", "law", "tax", "office", "offices",
			"headquarters", "citizenship", "forint", "forints",
		},
	},
	{
		code:        "fr",
		aliases:     []string{"french", "franzosisch", "franzosische", "franzosischen", "francia", "franciaul", "francais", "francaise", "francuski", "frans"},
		compounds:   []string{"franzosischkenntnisse", "franzosischsprachig", "french speaking", "francia nyelvtudas", "francia nyelv"},
		nonLangNext: []string{"market", "clients", "client", "company", "companies", "law", "tax", "office", "offices", "cuisine"},
	},
	{
		code:        "es",
		aliases:     []string{"spanish", "spanisch", "spanische", "spanischen", "spanyol", "spanyolul", "espanol", "espagnol", "spaans", "hiszpanski"}, //nolint:misspell // German
		compounds:   []string{"spanischkenntnisse", "spanischsprachig", "spanish speaking", "spanyol nyelvtudas", "spanyol nyelv"},
		nonLangNext: []string{"market", "clients", "client", "company", "companies", "law", "tax", "office"},
	},
	{
		code:        "nl",
		aliases:     []string{"dutch", "niederlandisch", "niederlandische", "nederlands", "nederlandse", "holland", "hollandul", "neerlandais", "holenderski"},
		compounds:   []string{"niederlandischkenntnisse", "dutch speaking", "nederlandstalig", "nederlandstalige", "holland nyelvtudas"},
		nonLangNext: []string{"market", "clients", "client", "company", "companies", "law", "tax", "office", "posting", "postings"},
	},
	{
		code:        "pl",
		aliases:     []string{"polish", "polnisch", "polnische", "polnischen", "lengyel", "lengyelul", "polski", "polskiego", "polonais", "pools"},
		compounds:   []string{"polnischkenntnisse", "polish speaking", "lengyel nyelvtudas", "jezyka polskiego", "jezyk polski"},
		nonLangNext: []string{"market", "clients", "client", "company", "companies", "law", "tax", "office", "zloty"},
	},
	{
		code:        "it",
		aliases:     []string{"italian", "italienisch", "italienische", "italienischen", "olasz", "olaszul", "italiano", "italien", "italiaans", "wloski"},
		compounds:   []string{"italienischkenntnisse", "italian speaking", "olasz nyelvtudas", "olasz nyelv"},
		nonLangNext: []string{"market", "clients", "client", "company", "companies", "law", "tax", "office"},
	},
	{
		code:        "cs",
		aliases:     []string{"czech", "tschechisch", "cseh", "csehul", "cesky", "cestina"},
		compounds:   []string{"tschechischkenntnisse", "czech speaking", "cseh nyelvtudas"},
		nonLangNext: []string{"republic", "market", "clients", "client", "company", "law", "tax", "office", "koruna"},
	},
	{
		code:        "sk",
		aliases:     []string{"slovak", "slowakisch", "szlovak", "szlovakul", "slovensky", "slovencina"},
		compounds:   []string{"slowakischkenntnisse", "slovak speaking", "szlovak nyelvtudas"},
		nonLangNext: []string{"republic", "market", "clients", "client", "company", "law", "tax", "office"},
	},
	{
		code:        "ro",
		aliases:     []string{"romanian", "rumanisch", "roman", "romanul", "romana"},
		compounds:   []string{"rumanischkenntnisse", "romanian speaking", "roman nyelvtudas"},
		nonLangNext: []string{"market", "clients", "client", "company", "law", "tax", "office", "numeral", "numerals"},
	},
	{
		code:        "pt",
		aliases:     []string{"portuguese", "portugiesisch", "portugal", "portugues"}, //nolint:misspell // Portuguese
		compounds:   []string{"portugiesischkenntnisse", "portuguese speaking", "portugal nyelvtudas"},
		nonLangNext: []string{"market", "clients", "client", "company", "law", "tax", "office"},
	},
	{
		code:        "sv",
		aliases:     []string{"swedish", "schwedisch", "sved", "svenska"},
		compounds:   []string{"schwedischkenntnisse", "swedish speaking"},
		nonLangNext: []string{"market", "clients", "company", "law", "krona"},
	},
	{
		code:        "da",
		aliases:     []string{"danish", "danisch", "dan", "dansk"},
		compounds:   []string{"danischkenntnisse", "danish speaking"},
		nonLangNext: []string{"market", "clients", "company", "law", "krone"},
	},
	{
		code:        "no",
		aliases:     []string{"norwegian", "norwegisch", "norveg", "norsk"},
		compounds:   []string{"norwegischkenntnisse", "norwegian speaking"},
		nonLangNext: []string{"market", "clients", "company", "law", "krone"},
	},
	{
		code:        "fi",
		aliases:     []string{"finnish", "finnisch", "finn", "suomi"}, //nolint:misspell // German
		compounds:   []string{"finnischkenntnisse", "finnish speaking"},
		nonLangNext: []string{"market", "clients", "company", "law"},
	},
	{
		code:        "hr",
		aliases:     []string{"croatian", "kroatisch", "horvat", "hrvatski"},
		compounds:   []string{"kroatischkenntnisse", "croatian speaking"},
		nonLangNext: []string{"market", "clients", "company", "law"},
	},
	{
		code:        "sr",
		aliases:     []string{"serbian", "serbisch", "szerb", "srpski"},
		compounds:   []string{"serbischkenntnisse", "serbian speaking"},
		nonLangNext: []string{"market", "clients", "company", "law"},
	},
	{
		code:        "bg",
		aliases:     []string{"bulgarian", "bulgarisch", "bolgar"},
		compounds:   []string{"bulgarian speaking"},
		nonLangNext: []string{"market", "clients", "company", "law"},
	},
	{
		code:        "sl",
		aliases:     []string{"slovenian", "slovene", "slowenisch", "szloven", "slovenscina"},
		compounds:   []string{"slowenischkenntnisse", "slovenian speaking"},
		nonLangNext: []string{"market", "clients", "company", "law"},
	},
	{
		code:        "uk",
		aliases:     []string{"ukrainian", "ukrainisch", "ukran"},
		compounds:   []string{"ukrainian speaking"},
		nonLangNext: []string{"market", "clients", "company", "law"},
	},
	{
		code:        "ru",
		aliases:     []string{"russian", "russisch", "orosz", "russkii"},
		compounds:   []string{"russischkenntnisse", "russian speaking", "orosz nyelvtudas"},
		nonLangNext: []string{"market", "clients", "company", "law"},
	},
	{
		code:        "el",
		aliases:     []string{"greek", "griechisch", "gorog"},
		compounds:   []string{"greek speaking"},
		nonLangNext: []string{"market", "clients", "company", "law"},
	},
	{
		code:        "tr",
		aliases:     []string{"turkish", "turkisch", "torok", "turkce"}, //nolint:misspell // German
		compounds:   []string{"turkischkenntnisse", "turkish speaking"},
		nonLangNext: []string{"market", "clients", "company", "law"},
	},
	{
		code:        "ca",
		aliases:     []string{"catalan", "katalanisch", "katalan"},
		compounds:   []string{"catalan speaking"},
		nonLangNext: []string{"market", "clients", "company", "law"},
	},
	{
		code:        "zh",
		aliases:     []string{"chinese", "mandarin", "cantonese", "chinesisch", "kinai"},
		compounds:   []string{"chinesischkenntnisse", "chinese speaking", "mandarin speaking"},
		nonLangNext: []string{"market", "clients", "company", "law", "new year"},
	},
	{
		code:        "ja",
		aliases:     []string{"japanese", "japanisch", "japan", "japanul"},
		compounds:   []string{"japanischkenntnisse", "japanese speaking", "japan nyelvtudas"},
		nonLangNext: []string{"market", "clients", "company", "law", "yen"},
	},
	{
		code:        "ko",
		aliases:     []string{"korean", "koreanisch", "koreai"},
		compounds:   []string{"koreanischkenntnisse", "korean speaking"},
		nonLangNext: []string{"market", "clients", "company", "law"},
	},
}

// proficiencySignals indicate that a clause is describing a spoken language requirement.
var proficiencySignals = []string{
	// CEFR levels
	"a1", "a2", "b1", "b2", "c1", "c2",
	// English
	"fluent", "fluency", "proficient", "proficiency", "spoken", "written", "command of",
	"language", "languages", "speaking", "speak", "speaks", "native", "bilingual",
	"conversational", "business level", "working proficiency", "professional working",
	"communication skills", "communicate in", "communicating in", "cv in", "resume in",
	"apply in", "mother tongue",
	// German
	"fliessend", "fliessende", "fliessendes", "verhandlungssicher", "verhandlungssichere",
	"wort und schrift", "sprachkenntnisse", "sprache", "sprachen", "niveau", "muttersprache",
	"muttersprachlich", "muttersprachliches", "muttersprachler", "unternehmenssprache",
	"unternehmenskommunikation", "arbeitssprache", "sprichst", "sprechen", "kenntnisse",
	// Hungarian
	"nyelvtudas", "nyelvismeret", "nyelv", "nyelven", "nyelvu", "targyalokepes", "targyalasi",
	"kommunikaciokepes", "kozepfoku", "felsofoku", "aktiv", "folyekony", "anyanyelvi",
	"irasban", "szoban", "szintu",
	// Polish
	"jezyk", "jezyka", "znajomosc", "poziomie", "biegla", "komunikatywny", "komunikatywna",
	// Dutch
	"vloeiend", "taal", "woord en geschrift", "beheersing",
	// French
	"courant", "maitrise", "langue", "langues", "bilingue", "parle", "ecrit",
}

// optionalPhrases mark a clause as nice-to-have rather than required.
var optionalPhrases = []string{
	"is a plus", "as a plus", "a plus", "be a plus", "would be a plus",
	"is an advantage", "an advantage", "as an advantage", "is a bonus", "a bonus",
	"nice to have", "optional", "would be great", "is appreciated", "is helpful",
	"beneficial", "desirable",
	"von vorteil", "wunschenswert", "ein plus", "gerne gesehen", "hilfreich", "kein muss",
	"elony", "elonyt jelent", "elonynek szamit", "plusz", "opcionalis", "nem kotelezo",
	"mile widziany", "mile widziana", "dodatkowym atutem", "atutem", "een pre", "un plus",
}

// hardRequirementPhrases override "preferably" when a minimum level is stated alongside it
// (e.g. "English (B2 level at minimum, but preferably C1 or C2)").
var hardRequirementPhrases = []string{
	"at minimum", "minimum", "at least", "mindestens", "required", "mandatory", "vorausgesetzt",
	"erforderlich", "elvaras", "szukseges", "kotelezo",
}

var soleLanguagePhrases = []struct {
	code    string
	phrases []string
}{
	{"en", []string{
		"english only", "only english", "working language is english", "company language is english",
		"office language is english", "team language is english", "english is our working language",
		"unternehmenssprache ist englisch", "arbeitssprache ist englisch", "arbeitssprache englisch",
		"munkanyelv az angol", "munkanyelve az angol",
	}},
	{"de", []string{
		"german only", "only german", "working language is german", "company language is german",
		"unternehmenssprache ist deutsch", "arbeitssprache ist deutsch", "arbeitssprache deutsch",
		"unternehmenskommunikation ist in deutscher sprache",
	}},
	{"hu", []string{
		"hungarian only", "only hungarian", "working language is hungarian", "munkanyelv a magyar",
	}},
}

// proseMarkers identify the language a job ad is written in (used when the ad does not explicitly
// negate that language). Words are folded (no accents, lower case) and intentionally chosen to be
// distinct across these languages.
var proseMarkers = []struct {
	code      string
	strong    []string // unambiguous job-posting words (weight 2)
	stopwords []string // frequent function words (weight 1)
}{
	{
		code:      "de",
		strong:    []string{"aufgaben", "wir bieten", "dein profil", "ihr profil", "erfahrung", "kenntnisse", "entwickler", "entwicklung", "vor ort", "vollzeit", "teilzeit", "gehalt", "bewirb", "bewerbung", "anforderungen", "mitarbeiter", "zusammenarbeit", "unbefristet"},
		stopwords: []string{"und", "der", "die", "das", "mit", "fur", "ein", "eine", "einen", "einer", "wir", "du", "dich", "deine", "deinen", "ihre", "oder", "auf", "bei", "aus", "von", "zu", "zum", "zur", "als", "auch", "sowie", "ueber", "uber", "nicht", "bist", "hast", "kannst"},
	},
	{
		code:      "hu",
		strong:    []string{"feladatok", "elvarasok", "amit kinalunk", "tapasztalat", "fejleszto", "munkavegzes", "jelentkezes", "fizetes", "munkaido", "csapatunk", "lehetoseg", "szakmai", "vallalat", "allashirdetes", "munkakor", "kollegak"},
		stopwords: []string{"es", "az", "egy", "vagy", "hogy", "meg", "nem", "van", "lesz", "mint", "mely", "amely", "akik", "szamara", "keresunk", "varunk", "resze", "mellett", "kozott", "soran", "alatt", "belul", "teruleten"},
	},
	{
		code:      "en",
		strong:    []string{"responsibilities", "requirements", "qualifications", "we offer", "what you will", "about the role", "about us", "apply now", "benefits", "experience with", "looking for"},
		stopwords: []string{"the", "and", "with", "for", "you", "your", "our", "are", "will", "that", "this", "from", "have", "work", "team", "build", "building", "role", "skills", "years", "using"},
	},
	{
		code:      "pl",
		strong:    []string{"wymagania", "oferujemy", "obowiazki", "doswiadczenie", "umowa", "stawka", "wynagrodzenie", "zespol", "praca", "znajomosc"},
		stopwords: []string{"oraz", "dla", "jest", "nie", "sie", "jako", "przez", "przy", "ktore", "ktory", "naszym", "bedziesz", "mozliwosc"},
	},
	{
		code:      "fr",
		strong:    []string{"missions", "profil recherche", "nous recherchons", "competences", "experience", "equipe", "teletravail", "candidature", "poste"},
		stopwords: []string{"les", "des", "une", "pour", "avec", "dans", "sur", "vous", "nous", "votre", "notre", "sont", "cette", "vous serez"},
	},
	{
		code:      "nl",
		strong:    []string{"functie", "wij bieden", "wat ga je doen", "ervaring", "salaris", "vacature", "solliciteer", "werkzaamheden"}, //nolint:misspell // Dutch
		stopwords: []string{"het", "een", "van", "voor", "met", "zijn", "naar", "bij", "ook", "maar", "door", "wordt", "onze", "jouw"},
	},
	{
		code:      "es",
		strong:    []string{"requisitos", "ofrecemos", "responsabilidades", "experiencia", "equipo", "puesto", "buscamos", "salario"},
		stopwords: []string{"los", "las", "una", "para", "con", "por", "como", "sobre", "nuestro", "nuestra", "seras", "trabajo"},
	},
	{
		code:      "it",
		strong:    []string{"requisiti", "offriamo", "responsabilita", "esperienza", "candidatura", "azienda", "cerchiamo", "stipendio"},
		stopwords: []string{"degli", "delle", "della", "nella", "sono", "con", "per", "come", "nostro", "nostra", "lavoro"},
	},
}

// DetectRequiredLanguages returns the ISO 639-1 codes of spoken languages required by a listing,
// sorted alphabetically. It reads explicit language requirements in EN/DE/HU/PL/FR/NL (ignoring
// optional "plus/von Vorteil/előny" mentions and negated "no German required" clauses) and adds
// the language the ad itself is written in unless negated or overridden by a sole working-language
// statement.
func DetectRequiredLanguages(title, description string) []string {
	cleanDesc := arbeitnowFooter.ReplaceAllString(description, "")
	required := map[string]bool{}
	negated := map[string]bool{}
	sole := ""

	for _, rawClause := range splitClauses(title + "\n" + cleanDesc) {
		f := fold(rawClause).without(programmingLanguageNoise...)
		if strings.TrimSpace(string(f)) == "" {
			continue
		}
		for _, s := range soleLanguagePhrases {
			if f.has(s.phrases...) {
				sole = s.code
				required[s.code] = true
			}
		}
		for _, spec := range langSpecs {
			if isNegated(f, spec) {
				negated[spec.code] = true
			}
		}
		if isOptionalClause(f) {
			continue
		}
		matched := clauseLanguages(f)
		for _, code := range matched {
			if !negated[code] {
				required[code] = true
			}
		}
	}

	if prose := detectProseLanguage(title, cleanDesc); prose != "" {
		if !negated[prose] && (sole == "" || sole == prose) {
			required[prose] = true
		}
	}

	for code := range negated {
		delete(required, code)
	}
	if len(required) == 0 {
		return nil
	}
	out := make([]string, 0, len(required))
	for code := range required {
		out = append(out, code)
	}
	slices.Sort(out)
	return out
}

// splitClauses breaks text into short clauses so an optional or negated mention stays scoped to
// its own clause instead of poisoning neighbouring requirements.
func splitClauses(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		for _, part := range splitSentences(line) {
			// Split out parentheticals only when they name a language themselves (e.g.
			// "(Englischkenntnisse von Vorteil)"), keeping "(B2)" attached to its language.
			expanded := splitLanguageParens(part)
			for _, seg := range expanded {
				out = append(out, splitOptionalComma(seg)...)
			}
		}
	}
	return out
}

func splitSentences(line string) []string {
	replacer := strings.NewReplacer(
		". ", "\n",
		"! ", "\n",
		"? ", "\n",
		"; ", "\n",
		" | ", "\n",
		" • ", "\n",
		" · ", "\n",
	)
	var out []string
	for _, s := range strings.Split(replacer.Replace(line), "\n") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func splitLanguageParens(s string) []string {
	var extras []string
	stripped := parenRe.ReplaceAllStringFunc(s, func(match string) string {
		inner := strings.TrimSpace(match[1 : len(match)-1])
		if mentionsAnyLanguage(fold(inner)) {
			extras = append(extras, inner)
			return " "
		}
		return match
	})
	out := make([]string, 0, 1+len(extras))
	if trimmed := strings.TrimSpace(stripped); trimmed != "" {
		out = append(out, trimmed)
	}
	return append(out, extras...)
}

// splitOptionalComma splits "Fluent English, German is a plus" at the comma when the tail holds an
// optional or negation marker, while leaving "Fluent in English, German, and French" intact.
func splitOptionalComma(s string) []string {
	parts := strings.Split(s, ",")
	if len(parts) <= 1 {
		return []string{s}
	}
	var out []string
	cur := parts[0]
	for _, next := range parts[1:] {
		nf := fold(next)
		if isOptionalClause(nf) || hasAnyNegation(nf) {
			if t := strings.TrimSpace(cur); t != "" {
				out = append(out, t)
			}
			cur = next
		} else {
			cur += "," + next
		}
	}
	if t := strings.TrimSpace(cur); t != "" {
		out = append(out, t)
	}
	return out
}

func mentionsAnyLanguage(f folded) bool {
	for _, spec := range langSpecs {
		if f.has(spec.compounds...) || f.has(spec.aliases...) {
			return true
		}
	}
	return false
}

func isOptionalClause(f folded) bool {
	if f.has(optionalPhrases...) {
		return true
	}
	// "German preferred" / "preferably German" is optional unless the clause also states a hard
	// minimum (e.g. "English (B2 level at minimum, but preferably C1 or C2)").
	if !f.has(hardRequirementPhrases...) && f.has("preferred", "preferably") {
		return true
	}
	return false
}

func isNegated(f folded, spec langSpec) bool {
	s := string(f)
	for _, alias := range append(slices.Clone(spec.aliases), spec.compounds...) {
		a := geo.Fold(alias)
		for _, pat := range []string{
			" no " + a + " required ", " no " + a + " needed ", " no " + a + " skills ",
			" no knowledge of " + a + " ", " without " + a + " ",
			" " + a + " not required ", " " + a + " is not required ", " " + a + " not needed ",
			" do not need " + a + " ", " don t need " + a + " ", " dont need " + a + " ",
			" kein " + a + " ", " keine " + a + " ", " ohne " + a + " ",
			" " + a + " nicht erforderlich ", " " + a + " nicht notwendig ", " " + a + " kein muss ",
			" " + a + " nem elvaras ", " " + a + " nem szukseges ", " " + a + " nem feltetel ",
			" " + a + " nelkul ",
		} {
			if strings.Contains(s, pat) {
				return true
			}
		}
	}
	return false
}

func hasAnyNegation(f folded) bool {
	for _, spec := range langSpecs {
		if isNegated(f, spec) {
			return true
		}
	}
	return false
}

func clauseLanguages(f folded) []string {
	hasSignal := f.has(proficiencySignals...)
	// Compound German coordination like "Deutsch- und Englischkenntnisse" folds to
	// "deutsch und englischkenntnisse": seeing any language's compound token in the clause also
	// provides the proficiency signal for coordinated languages in the same clause.
	hasCompound := false
	for _, spec := range langSpecs {
		if f.has(spec.compounds...) {
			hasCompound = true
			break
		}
	}
	var out []string
	for _, spec := range langSpecs {
		if f.has(spec.compounds...) {
			out = append(out, spec.code)
			continue
		}
		if !hasSignal && !hasCompound {
			continue
		}
		if hasValidLanguageAlias(f, spec) {
			out = append(out, spec.code)
		}
	}
	return out
}

func hasValidLanguageAlias(f folded, spec langSpec) bool {
	tokens := strings.Fields(string(f))
	if len(tokens) == 0 {
		return false
	}
	aliasSet := make(map[string]bool, len(spec.aliases))
	for _, a := range spec.aliases {
		aliasSet[geo.Fold(a)] = true
	}
	nonLang := make(map[string]bool, len(spec.nonLangNext))
	for _, w := range spec.nonLangNext {
		nonLang[geo.Fold(w)] = true
	}
	for i, tok := range tokens {
		if !aliasSet[tok] {
			continue
		}
		// Skip nationality/company phrases such as "German security clearance" or "Magyar Telekom".
		if i+1 < len(tokens) && nonLang[tokens[i+1]] {
			continue
		}
		if i+2 < len(tokens) && tokens[i+1] == "nato" && nonLang[tokens[i+2]] {
			continue
		}
		return true
	}
	return false
}

// detectProseLanguage identifies the language a listing is written in when there is enough clear
// prose signal (avoiding false guesses on tiny or mixed-language snippets).
func detectProseLanguage(title, description string) string {
	f := fold(title, " ", description)
	tokens := strings.Fields(string(f))
	if len(tokens) < 5 {
		return ""
	}
	wordSet := make(map[string]bool, len(tokens))
	for _, tok := range tokens {
		wordSet[tok] = true
	}
	bestCode, bestScore, secondScore := "", 0, 0
	for _, m := range proseMarkers {
		score := 0
		for _, phrase := range m.strong {
			if f.has(phrase) {
				score += 2
			}
		}
		for _, w := range m.stopwords {
			if strings.Contains(w, " ") {
				if f.has(w) {
					score++
				}
			} else if wordSet[w] {
				score++
			}
		}
		if score > bestScore {
			secondScore = bestScore
			bestScore = score
			bestCode = m.code
		} else if score > secondScore {
			secondScore = score
		}
	}
	if bestScore >= 4 && bestScore >= secondScore*2 {
		return bestCode
	}
	// Short German/Hungarian descriptions ("Vor Ort in Wien: Java, Spring Boot und Kafka.") have
	// clear unambiguous markers even with few total words.
	if bestScore >= 3 && secondScore == 0 && (bestCode == "de" || bestCode == "hu" || bestCode == "pl" || bestCode == "fr" || bestCode == "nl") {
		return bestCode
	}
	return ""
}
