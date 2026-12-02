package domain

import (
	"strings"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
)

// Spoken languages are named in English, Hungarian or German ("English", "angol", "Englisch",
// "Englischkenntnisse", "angolul"); levels are the CEFR's (A1–C2), native, or the usual words for
// them.

type languageName struct {
	code     string
	patterns []Pattern
}

var languageNames = []languageName{
	{"en", Ps("english*", "angol*", "englisch*")},
	{"de", Ps("german*", "nemet*", "deutsch*")},
	{"hu", Ps("hungarian*", "magyar*", "ungarisch*")},
	{"fr", Ps("french*", "francia*", "franzosisch*")},
	{"es", Ps("spanish*", "spanyol*", "spanisch*")}, //nolint:misspell // German: Spanish
	{"it", Ps("italian*", "olasz*", "italienisch*")},
	{"nl", Ps("dutch*", "holland*", "niederlandisch*")},
	{"pl", Ps("polish*", "lengyel*", "polnisch*")},
	{"pt", Ps("portuguese*", "portugal*", "portugiesisch*")},
	{"ru", Ps("russian*", "orosz*", "russisch*")},
	{"zh", Ps("chinese*", "mandarin*", "kinai*", "chinesisch*")},
	{"ja", Ps("japanese*", "japan*", "japanisch*")},
	{"ro", Ps("romanian*", "roman nyelv*", "rumanisch*")},
	{"cs", Ps("czech*", "cseh*", "tschechisch*")},
	{"sk", Ps("slovak*", "szlovak*", "slowakisch*")},
	{"hr", Ps("croatian*", "horvat*", "kroatisch*")},
	{"sr", Ps("serbian*", "szerb*", "serbisch*")},
	{"uk", Ps("ukrainian*", "ukran*", "ukrainisch*")},
	{"sv", Ps("swedish*", "sved*", "schwedisch*")},
	{"ar", Ps("arabic*", "arab*", "arabisch*")},
	{"tr", Ps("turkish*", "torok*", "turkisch*")}, //nolint:misspell // German: Turkish
}

// languageIn finds the first spoken language a text names.
func languageIn(words []string) (string, bool) {
	for _, l := range languageNames {
		if anyMatch(l.patterns, words) {
			return l.code, true
		}
	}
	return "", false
}

// LanguageCode reads a spoken language's name (or code) in English, Hungarian or German.
func LanguageCode(name string) (string, bool) {
	t := strings.ToLower(strings.TrimSpace(name))
	for _, l := range languageNames {
		if t == l.code {
			return l.code, true
		}
	}
	return languageIn(Tokens(name))
}

// Language levels, ranked: A1 = 1 … C2 = 6, native = 7.
const (
	levelA1     = 1
	levelA2     = 2
	levelB1     = 3
	levelB2     = 4
	levelC1     = 5
	levelC2     = 6
	levelNative = 7
)

var cefrRanks = map[cvdoc.Fluency]int{cvdoc.FluencyA1: levelA1, cvdoc.FluencyA2: levelA2, cvdoc.FluencyB1: levelB1,
	cvdoc.FluencyB2: levelB2, cvdoc.FluencyC1: levelC1, cvdoc.FluencyC2: levelC2, cvdoc.FluencyNative: levelNative}

var levelWords = []struct {
	rank     int
	patterns []Pattern
}{
	{levelNative, Ps("native*", "mother tongue", "first language", "bilingual", "anyanyelv*", "muttersprach*")},
	{levelC2, Ps("proficient", "near native", "full professional*", "expert", "mastery", "kivalo*", "anyanyelvi szint*",
		"verhandlungssicher*", "exzellent*")},
	{levelC1, Ps("advanced", "fluent*", "professional working*", "felsofok*", "folyekony*", "fliessend*",
		"sehr gute kenntnisse", "sehr gut")},
	{levelB2, Ps("upper intermediate", "conversational", "kozepfok*", "gute kenntnisse", "=gut")},
	{levelB1, Ps("intermediate", "limited working*", "tarsalgasi*", "mittel*")},
	{levelA2, Ps("elementary", "basic*", "beginner*", "alapfok*", "grundkenntnisse*", "anfanger*", "elementar*")},
}

// LanguageLevelOf reads a language level from an option's text: a CEFR code, native, or the
// usual words; the rank (A1 = 1 … C2 = 6, native = 7).
func LanguageLevelOf(text string) (int, bool) {
	words := Tokens(text)
	for _, w := range words {
		switch w {
		case "a1":
			return levelA1, true
		case "a2":
			return levelA2, true
		case "b1":
			return levelB1, true
		case "b2":
			return levelB2, true
		case "c1":
			return levelC1, true
		case "c2":
			return levelC2, true
		}
	}
	for _, lw := range levelWords {
		if anyMatch(lw.patterns, words) {
			return lw.rank, true
		}
	}
	return 0, false
}

// fluencyRank is the rank of a CV language's level.
func fluencyRank(f cvdoc.Fluency) int { return cefrRanks[f] }

// fluencyWord is how a CV level is written in a list of languages.
func fluencyWord(f cvdoc.Fluency, lang string) string {
	if f != cvdoc.FluencyNative {
		return string(f)
	}
	switch lang {
	case "hu":
		return "anyanyelvi"
	case "de":
		return "Muttersprache"
	}
	return "native"
}

// Education levels, ranked.
const (
	eduSecondary  = 1
	eduVocational = 2
	eduAssociate  = 3
	eduBachelor   = 4
	eduMaster     = 5
	eduDoctorate  = 6
)

var educationWords = []struct {
	rank     int
	patterns []Pattern
}{
	{eduDoctorate, Ps("phd", "ph d", "doctor*", "doctoral", "dphil", "dr", "doktor*", "promotion", "=dr rer nat")},
	{eduMaster, Ps("master*", "msc", "m sc", "ma", "mba", "meng", "m eng", "mphil", "llm", "mester*", "egyetemi diploma",
		"magister", "diplom", "diplom ingenieur", "staatsexamen")},
	{eduBachelor, Ps("bachelor*", "bsc", "b sc", "ba", "beng", "b eng", "bba", "llb", "alapkepzes*", "foiskola*",
		"foiskolai*", "undergraduate", "licence", "licentiate")},
	{eduAssociate, Ps("associate*", "hnd", "felsofoku szakkepzes*", "fachhochschulreife")},
	{eduVocational, Ps("vocational*", "apprenticeship*", "trade school", "technikum", "szakmunkas*", "szakkepzes*",
		"okj", "ausbildung*", "berufsausbildung*", "lehre")},
	{eduSecondary, Ps("high school", "secondary*", "a level*", "gcse", "matura", "erettsegi*", "gimnazium*",
		"kozepiskola*", "abitur", "gymnasium", "realschul*", "mittlere reife", "hauptschul*")},
}

// EducationLevelOf reads the level of a degree or an option's text.
func EducationLevelOf(text string) (int, bool) {
	words := Tokens(text)
	for _, ew := range educationWords {
		if anyMatch(ew.patterns, words) {
			return ew.rank, true
		}
	}
	return 0, false
}
