package domain

import (
	"strings"
)

// SensitiveCategory is what a sensitive question is about (D-17).
type SensitiveCategory string

// The categories. SelfIdentification is a field of a voluntary self-identification or
// equal-opportunity section that names no single category.
const (
	SensitiveGender             SensitiveCategory = "gender"
	SensitivePronouns           SensitiveCategory = "pronouns"
	SensitiveEthnicity          SensitiveCategory = "ethnicity"
	SensitiveDisability         SensitiveCategory = "disability"
	SensitiveVeteran            SensitiveCategory = "veteran"
	SensitiveSexualOrientation  SensitiveCategory = "sexual_orientation"
	SensitiveReligion           SensitiveCategory = "religion"
	SensitiveAge                SensitiveCategory = "age"
	SensitiveMaritalStatus      SensitiveCategory = "marital_status"
	SensitiveFamily             SensitiveCategory = "family"
	SensitiveHealth             SensitiveCategory = "health"
	SensitiveCriminalRecord     SensitiveCategory = "criminal_record"
	SensitiveUnionMembership    SensitiveCategory = "union_membership"
	SensitivePoliticalOpinion   SensitiveCategory = "political_opinion"
	SensitiveSelfIdentification SensitiveCategory = "self_identification"
)

// Sensitive questions are never filled, never answered from the library and never sent to the
// AI (D-17). They are recognised by the field's own words (label, accessible name, placeholder,
// help text, name and id attributes, autocomplete), its section's heading and its options, in
// English, Hungarian and German. The rules lean to "sensitive": a question wrongly taken for a
// sensitive one is only left for the owner to fill.

type sensitiveRule struct {
	category SensitiveCategory
	patterns []Pattern
}

var sensitiveRules = []sensitiveRule{
	{SensitiveGender, Ps("gender*", "sex", "=nem", "=neme", "=nemed", "=a nemed", "nemi identitas", "nemi hovatartozas",
		"geschlecht*", "salutation", "anrede", "megszolitas", "honorific*", "transgender*", "gender identity")},
	{SensitivePronouns, Ps("pronoun*", "pronomen", "nevmas*")},
	{SensitiveAge, Ps("age", "=alter", "=ihr alter", "alter in jahren", "=kor", "=korod", "eletkor*", "birth*", "dob",
		"date of birth", "szuletes*", "szuletesi*", "geburt*", "how old", "years old", "over 18", "at least 18", "18 or older",
		"legal age", "nagykoru*", "volljahrig*", "=jahrgang")},
	{SensitiveEthnicity, Ps("race", "races", "racial", "ethnic*", "hispanic*", "latino*", "latina", "latinx", "latine",
		"national origin", "nemzetiseg*", "etnikai*", "etnikum*", "szarmazas*", "rasse", "herkunft*", "abstammung*", "caste",
		"indigenous", "aboriginal", "first nations", "torres strait", "tribal", "tribe")},
	{SensitiveDisability, Ps("disab*", "handicap*", "impairment*", "accommodation*", "fogyatekos*",
		"megvaltozott munkakepesseg*", "behinderung*", "schwerbehinder*", "gleichgestellt*")},
	{SensitiveVeteran, Ps("veteran*", "militar*", "armed forces", "=army", "navy", "air force", "marine corps", "national guard",
		"reservist*", "service member", "servicemember*", "uniformed service*", "katonai*", "katonasag*", "honved*",
		"sorkatona*", "wehrdienst*", "bundeswehr", "zivildienst*")},
	{SensitiveSexualOrientation, Ps("sexual*", "lgbt*", "queer", "heterosexual*", "homosexual*", "bisexual*", "szexualis*",
		"iranyultsag*", "sexuelle*")},
	{SensitiveReligion, Ps("religion*", "religious", "religios*", "faith", "vallas*", "felekezet*", "konfession*",
		"glaubensbekenntnis*", "glaubensrichtung*", "glaubenszugehorigkeit*")},
	{SensitiveMaritalStatus, Ps("marital*", "married", "marriage", "spouse*", "husband", "wife", "civil partnership",
		"domestic partner*", "maiden name", "csaladi allapot*", "hazas*", "feleseg*", "familienstand*", "verheiratet",
		"ehepartner*", "ehegatt*", "zivilstand*", "lebenspartner*")},
	{SensitiveFamily, Ps("family status", "family situation", "familiare situation", "have children", "any children", //nolint:misspell // German: familiäre
		"number of children", "how many children", "your children", "=children", "dependants", "dependents", "pregnan*",
		"maternity", "paternity", "parental leave", "family planning", "gyermekek szama", "gyermekeid szama", "van gyermek*",
		"gyermeke van*", "=gyermekek", "gyerekek szama", "van gyerek*", "terhes*", "eltartott*", "=kinder",
		"anzahl der kinder", "kinderanzahl", "schwanger*", "mutterschutz", "elternzeit")},
	{SensitiveHealth, Ps("health condition*", "health status", "health issue*", "health problem*", "state of health",
		"health information", "health history", "medical condition*", "medical history", "medical information",
		"medical record*", "illness*", "disease*", "mental health", "vaccinat*", "covid*", "blood type", "genetic*",
		"biometric*", "sick*", "egeszsegi*", "betegseg*", "orvosi alkalmassag*", "oltas*", "oltott*", "gesundheitszustand*",
		"gesundheitliche*", "krankheit*", "erkrankung*", "impf*")},
	{SensitiveCriminalRecord, Ps("criminal*", "convict*", "felon*", "misdemeanor*", "misdemeanour*", "offence*", "offense*",
		"arrest*", "background check*", "police record*", "police certificate", "good conduct", "erkolcsi*", "buntet*",
		"priusz*", "vorstraf*", "vorbestraft*", "fuhrungszeugnis*", "strafregister*", "strafrecht*")},
	{SensitiveUnionMembership, Ps("trade union*", "labor union*", "labour union*", "union member*", "union membership",
		"szakszervezet*", "gewerkschaft*")},
	{SensitivePoliticalOpinion, Ps("political*", "politikai*", "politisch*", "party member*", "parttag*",
		"parteimitglied*", "parteizugehorigkeit*")},
}

// selfIdentification are the words of a voluntary self-identification or equal-opportunity
// section (or question): every field there is sensitive.
var selfIdentification = Ps("self identif*", "self identify", "voluntary self*", "voluntary disclosure*",
	"equal employment", "equal opportunit*", "=eeo", "eeo*", "eeoc", "ofccp", "affirmative action", "diversity*",
	"demographic*", "inclusion survey", "eselyegyenloseg*", "sokszinuseg*", "chancengleichheit*", "diversitat*", "vielfalt*")

// sensitiveAutocomplete are the autocomplete tokens of sensitive data.
var sensitiveAutocomplete = map[string]SensitiveCategory{
	"sex": SensitiveGender, "honorific-prefix": SensitiveGender, "bday": SensitiveAge, "bday-day": SensitiveAge,
	"bday-month": SensitiveAge, "bday-year": SensitiveAge,
}

// optionRule recognises a sensitive question by its choices: a decisive option alone, or at least
// two of the weaker ones (a gender option also counts with an "I'd rather not say" option).
type optionRule struct {
	category SensitiveCategory
	// decisive options: one is enough (an option containing the phrase).
	decisive []Pattern
	// weak options: two are needed (an option that is exactly the phrase).
	weak []Pattern
	// withDecline: one weak option and a decline option are enough.
	withDecline bool
}

var optionRules = []optionRule{
	{category: SensitivePronouns, decisive: Ps("he him", "she her", "they them", "ze zir", "xe xem", "he his", "she hers")},
	{category: SensitiveGender, decisive: Ps("non binary", "nonbinary", "genderqueer", "gender fluid", "genderfluid",
		"agender", "two spirit", "transgender*", "intersex"),
		weak: Ps("=male", "=female", "=man", "=woman", "=men", "=women", "=ferfi", "=mannlich", "=weiblich", "=divers",
			"=herr", "=frau", "=mr", "=mrs", "=ms", "=miss", "=mx", "=a man", "=a woman", "=trans"),
		withDecline: true},
	{category: SensitiveEthnicity, decisive: Ps("two or more races", "hispanic or latino", "native hawaiian",
		"pacific islander", "american indian", "alaska native", "african american", "middle eastern"),
		weak: Ps("=white", "=black", "=asian", "=hispanic", "=latino", "=caucasian", "=roma", "=cigany", "=feher", "=weiss")},
	{category: SensitiveVeteran, decisive: Ps("veteran*", "military")},
	{category: SensitiveDisability, decisive: Ps("disab*", "fogyatekos*", "behinderung*", "schwerbehinder*")},
	{category: SensitiveSexualOrientation, decisive: Ps("heterosexual*", "homosexual*", "bisexual*", "asexual*",
		"pansexual*", "lesbian*"),
		weak: Ps("=straight", "=gay", "=queer")},
	{category: SensitiveReligion, weak: Ps("=christian", "=catholic", "=protestant", "=muslim", "=islam", "=jewish",
		"=hindu", "=buddhist", "=sikh", "=atheist", "=agnostic", "=kereszteny", "=katolikus", "=reformatus",
		"=evangelikus", "=zsido", "=muszlim", "=ateista", "=christlich", "=evangelisch", "=katholisch", "=judisch",
		"=muslimisch", "=konfessionslos")},
	{category: SensitiveMaritalStatus, decisive: Ps("domestic partnership", "civil partnership"),
		weak: Ps("=married", "=single", "=divorced", "=widowed", "=separated", "=hazas", "=egyedulallo", "=elvalt",
			"=ozvegy", "=verheiratet", "=ledig", "=geschieden", "=verwitwet")},
}

// declineOptions are the "I'd rather not say" choices of self-identification questions.
var declineOptions = Ps("decline to self identify", "decline to answer", "decline to state", "don t wish to answer",
	"do not wish to answer", "prefer not to say", "prefer not to answer", "prefer not to disclose", "choose not to disclose",
	"i choose not to", "nem kivanok nyilatkozni", "nem kivanom megadni", "nem szeretnem megadni", "keine angabe*",
	"mochte ich nicht angeben", "nicht angeben")

// identityWords hint that a question with a decline option is about the person's identity.
var identityWords = Ps("identify", "identity", "self", "voluntary", "demographic*", "identitas*", "identitat*")

// maxTopicHeadingWords is the longest section heading read as the section's topic.
const maxTopicHeadingWords = 5

// ClassifySensitive says whether a field is a sensitive question, and about what.
func ClassifySensitive(f Field) (SensitiveCategory, bool) {
	if f.Autocomplete != "" {
		for _, tok := range strings.Fields(strings.ToLower(f.Autocomplete)) {
			if c, ok := sensitiveAutocomplete[tok]; ok {
				return c, true
			}
		}
	}
	own := [][]string{Tokens(f.Label), Tokens(f.AriaLabel), Tokens(f.Placeholder), AttrTokens(f.Name), AttrTokens(f.IDAttr)}
	if c, ok := categoryOf(own...); ok {
		return c, true
	}
	if c, ok := categoryOfOptions(f); ok {
		return c, true
	}
	// A short heading names its section's topic ("Veteran status"); a long one may only list what
	// the section holds ("Personal details: name, date of birth, …").
	section := Tokens(f.SectionHeading)
	if len(section) <= maxTopicHeadingWords {
		if c, ok := categoryOf(section); ok {
			return c, true
		}
	}
	for _, words := range [][]string{own[0], own[1], own[2], section} {
		if anyMatch(selfIdentification, words) {
			return SensitiveSelfIdentification, true
		}
	}
	return "", false
}

// SensitiveQuestion classifies a question on its own (the answer library's questions).
func SensitiveQuestion(question string) (SensitiveCategory, bool) {
	return ClassifySensitive(Field{Label: question})
}

// categoryOf is the category of the most specific sensitive pattern any of the texts contains.
func categoryOf(texts ...[]string) (SensitiveCategory, bool) {
	var (
		best   SensitiveCategory
		weight int
		found  bool
	)
	for _, words := range texts {
		if len(words) == 0 {
			continue
		}
		for _, r := range sensitiveRules {
			if p, ok := bestMatch(r.patterns, words); ok && (!found || p.weight > weight) {
				best, weight, found = r.category, p.weight, true
			}
		}
	}
	return best, found
}

// categoryOfOptions recognises a sensitive question by its choices.
func categoryOfOptions(f Field) (SensitiveCategory, bool) {
	if len(f.Options) == 0 {
		return "", false
	}
	labels := make([][]string, 0, len(f.Options))
	decline := false
	for _, o := range f.Options {
		words := Tokens(o.Label)
		if len(words) == 0 {
			words = Tokens(o.Value)
		}
		labels = append(labels, words)
		if anyMatch(declineOptions, words) {
			decline = true
		}
	}
	for _, r := range optionRules {
		weak := 0
		for i, words := range labels {
			if anyMatch(r.decisive, words) {
				return r.category, true
			}
			if anyMatch(r.weak, words) || (r.category == SensitiveGender && isHungarianWoman(f.Options[i].Label)) {
				weak++
			}
		}
		if weak >= 2 || (weak >= 1 && decline && r.withDecline) {
			return r.category, true
		}
	}
	if decline {
		for _, words := range [][]string{Tokens(f.Label), Tokens(f.AriaLabel), Tokens(f.HelpText)} {
			if anyMatch(identityWords, words) {
				return SensitiveSelfIdentification, true
			}
		}
	}
	return "", false
}

// isHungarianWoman: "Nő" (woman) folds to "no" (the English "no"), so it is compared with its
// accent.
func isHungarianWoman(label string) bool {
	return strings.ToLower(strings.TrimSpace(strings.Trim(label, ".:*"))) == "nő"
}
