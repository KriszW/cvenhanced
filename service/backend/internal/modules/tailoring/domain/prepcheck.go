package domain

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// The honesty check of an interview preparation (D-09 extended to preparation). The questions
// and why they are asked are the interviewer's words; what the candidate would say is policed:
//
//	(a) a talking point must cite at least one item of the main CV (unknown ids are removed; a
//	    talking point left without evidence is dropped: unknown_evidence);
//	(b) every number of a talking point must be one of its cited items' numbers (the tailoring's
//	    number reading: forms, separators, number words); an outline's numbers must be those of
//	    the items its question's talking points cite (the whole CV's when none), a gap strategy's
//	    the whole CV's: new_number;
//	(c) a skill or tool named (a known technology, a name with symbols, dots or inner capitals)
//	    must appear in the main CV (or be the listing's company or title): skill_not_in_cv;
//	(d) outside gap questions no text may name a gap, a skill the listing asks for that the CV
//	    lacks: gap_skill_mentioned. In a gap question naming the missing requirement is the point,
//	    but only to say it is missing or being learnt: a sentence naming it without a negation or
//	    a learning word is a claim of experience (the gap-term check inverted): gap_claimed;
//	(e) a gap question about something the CV does show is no gap question: false_gap.
//
// A talking point is dropped whole; outlines and gap strategies lose the violating sentence. The
// owner's own notes are never checked.

// DraftTalkingPoint is a talking point as the AI proposed it.
type DraftTalkingPoint struct {
	Text        string
	EvidenceIDs []string
}

// DraftQuestion is a question as the AI proposed it.
type DraftQuestion struct {
	Category       QuestionCategory
	Question       string
	WhyTheyAsk     string
	TalkingPoints  []DraftTalkingPoint
	AnswerOutline  string
	GapRequirement string
	GapStrategy    string
}

// PrepDraft is the AI's proposed preparation.
type PrepDraft struct {
	Questions      []DraftQuestion
	QuestionsToAsk []string
	Checklist      []string
}

// PrepCheckInput is what VerifyPrep checks against.
type PrepCheckInput struct {
	// Main is the main CV the tailoring was made from, normalised.
	Main    cvdoc.Document
	Listing contracts.JobListing
	// Language is the preparation's language (the tailoring's).
	Language string
	// GapTerms are skills the listing asks for and the main CV does not mention.
	GapTerms []string
	// CoveredRequirements are the requirements the checked match analysis found covered.
	CoveredRequirements []string
	// Count is the number of questions asked for (clamped to MinPrepQuestions..MaxPrepQuestions).
	Count int
	// NewID gives each kept question its id (uuid.NewV7 when nil).
	NewID func() uuid.UUID
}

// itemFacts is what one item of the main CV states.
type itemFacts struct {
	id      uuid.UUID
	section string
	label   string
	texts   []string
	numbers []string
}

func collectItems[T any](out []itemFacts, spec sectionSpec[T], items []T) []itemFacts {
	for i := range items {
		it := &items[i]
		out = append(out, itemFacts{id: spec.id(it), section: spec.key, label: spec.label(it), texts: spec.texts(it), numbers: spec.numberTexts(it)})
	}
	return out
}

// documentItemList is the facts of every item of a document in the document's own order of
// sections (custom sections and their items included).
func documentItemList(d cvdoc.Document) []itemFacts {
	var out []itemFacts
	out = collectItems(out, workSpec, d.Work)
	out = collectItems(out, educationSpec, d.Education)
	out = collectItems(out, skillSpec, d.Skills)
	out = collectItems(out, projectSpec, d.Projects)
	out = collectItems(out, certificationSpec, d.Certifications)
	out = collectItems(out, languageSpec, d.Languages)
	out = collectItems(out, awardSpec, d.Awards)
	out = collectItems(out, publicationSpec, d.Publications)
	out = collectItems(out, volunteerSpec, d.Volunteer)
	out = collectItems(out, interestSpec, d.Interests)
	for _, s := range d.CustomSections {
		out = append(out, itemFacts{id: s.ID, section: customSectionsKey, label: s.Title, texts: []string{s.Title}, numbers: []string{s.Title}})
		out = collectItems(out, customItemSpec(string(cvdoc.CustomSectionKey(s.ID))), s.Items)
	}
	return out
}

// documentItems are the facts of every item of a document by id.
func documentItems(d cvdoc.Document) map[uuid.UUID]itemFacts {
	list := documentItemList(d)
	out := make(map[uuid.UUID]itemFacts, len(list))
	for _, f := range list {
		out[f.id] = f
	}
	return out
}

// ItemLabel is the one-line name of a document's item (as the CV shows it: title, then where),
// and its section key; false when the document has no such item.
func ItemLabel(d cvdoc.Document, id uuid.UUID) (label, section string, ok bool) {
	f, ok := documentItems(d)[id]
	return f.label, f.section, ok
}

type prepChecker struct {
	lang      string
	mainLang  string
	items     map[uuid.UUID]itemFacts
	cv        *Corpus
	cvNumbers NumberSet
	// allowed is what a named skill may be: the CV's text, the listing's company and title.
	allowed  *Corpus
	gapTerms []string
	covered  map[string]bool
	findings []PrepFinding
}

// VerifyPrep returns the truthful preparation and what was dropped; ok is false when no question
// is left.
func VerifyPrep(in PrepCheckInput, draft PrepDraft) (PrepContent, []PrepFinding, bool) {
	newID := in.NewID
	if newID == nil {
		newID = func() uuid.UUID { return uuid.Must(uuid.NewV7()) }
	}
	lang := in.Language
	if lang == "" {
		lang = in.Main.Layout.Language
	}
	texts := DocumentTexts(in.Main)
	c := &prepChecker{
		lang: lang, mainLang: in.Main.Layout.Language, items: documentItems(in.Main),
		cv: NewCorpus(texts...), cvNumbers: DocumentNumbers(in.Main),
		allowed: NewCorpus(append(texts, in.Listing.Company, in.Listing.Title)...),
		covered: map[string]bool{},
	}
	for _, t := range in.GapTerms {
		if !c.cv.HasPhrase(t) {
			c.gapTerms = append(c.gapTerms, t)
		}
	}
	for _, r := range in.CoveredRequirements {
		if key := strings.Join(Tokens(r), " "); key != "" {
			c.covered[key] = true
		}
	}
	limit := min(max(in.Count, MinPrepQuestions), MaxPrepQuestions)

	out := PrepContent{Questions: []Question{}, QuestionsToAsk: []string{}, Checklist: []string{}}
	seen := map[string]bool{}
	for i, dq := range draft.Questions {
		if len(out.Questions) == limit {
			break
		}
		if q, ok := c.question(fmt.Sprintf("questions/%d", i), dq, seen); ok {
			q.ID = newID()
			out.Questions = append(out.Questions, q)
		}
	}
	out.QuestionsToAsk = c.shortList("questions_to_ask_them", draft.QuestionsToAsk, MaxQuestionsToAsk)
	out.Checklist = c.shortList("checklist", draft.Checklist, MaxChecklist)
	findings := c.findings
	if findings == nil {
		findings = []PrepFinding{}
	}
	return out, findings, len(out.Questions) > 0
}

func (c *prepChecker) find(rule PrepRule, field, question, text string, values []string) {
	if values == nil {
		values = []string{}
	}
	c.findings = append(c.findings, PrepFinding{Rule: rule, Field: field, Question: question, Text: text, Values: values})
}

func (c *prepChecker) question(field string, dq DraftQuestion, seen map[string]bool) (Question, bool) {
	text, why := strings.TrimSpace(dq.Question), strings.TrimSpace(dq.WhyTheyAsk)
	if !dq.Category.Valid() || text == "" {
		return Question{}, false
	}
	if runeLen(text) > MaxQuestionText || runeLen(why) > MaxWhyText {
		c.find(PrepRuleTooLong, field, text, text, nil)
		return Question{}, false
	}
	key := strings.Join(Tokens(text), " ")
	if seen[key] {
		c.find(PrepRuleDuplicate, field, text, text, nil)
		return Question{}, false
	}
	q := Question{Category: dq.Category, Question: text, WhyTheyAsk: why, TalkingPoints: []TalkingPoint{}}
	gap := dq.Category == CategoryGap
	terms := c.gapTerms
	if gap {
		req := strings.TrimSpace(dq.GapRequirement)
		if runeLen(req) > MaxGapRequirement {
			c.find(PrepRuleTooLong, field+"/gap_requirement", text, req, nil)
			return Question{}, false
		}
		if req == "" {
			if found := MentionedTerms(text, c.gapTerms); len(found) > 0 {
				req = found[0]
			}
		}
		if req != "" && c.isCovered(req) {
			c.find(PrepRuleFalseGap, field, text, req, []string{req})
			return Question{}, false
		}
		q.GapRequirement = req
		if req != "" {
			terms = append(append([]string{}, c.gapTerms...), req)
		}
	}

	var cited []uuid.UUID
	for j, tp := range dq.TalkingPoints {
		if len(q.TalkingPoints) == MaxTalkingPoints {
			break
		}
		if point, ok := c.talkingPoint(fmt.Sprintf("%s/talking_points/%d", field, j), text, tp, gap, terms); ok {
			q.TalkingPoints = append(q.TalkingPoints, point)
			cited = append(cited, point.EvidenceItemIDs...)
		}
	}
	if outline := strings.TrimSpace(dq.AnswerOutline); outline != "" {
		numbers := c.cvNumbers
		if len(cited) > 0 {
			numbers = c.numbersOf(cited)
		}
		q.AnswerOutline = c.sentences(field+"/answer_outline", text, outline, MaxOutlineText, numbers, gap, terms)
	}
	if strategy := strings.TrimSpace(dq.GapStrategy); gap && strategy != "" {
		q.GapStrategy = c.sentences(field+"/gap_strategy", text, strategy, MaxGapStrategy, c.cvNumbers, true, terms)
	}
	seen[key] = true
	return q, true
}

// isCovered reports whether the CV shows a requirement (a false gap): it names it, or the match
// analysis found it covered.
func (c *prepChecker) isCovered(req string) bool {
	return c.cv.HasPhrase(req) || c.covered[strings.Join(Tokens(req), " ")]
}

func (c *prepChecker) talkingPoint(field, question string, tp DraftTalkingPoint, gap bool, terms []string) (TalkingPoint, bool) {
	text := strings.TrimSpace(tp.Text)
	if text == "" {
		return TalkingPoint{}, false
	}
	if runeLen(text) > MaxTalkingPointText {
		c.find(PrepRuleTooLong, field, question, text, nil)
		return TalkingPoint{}, false
	}
	ids := c.evidence(tp.EvidenceIDs)
	if len(ids) == 0 {
		values := make([]string, 0, len(tp.EvidenceIDs))
		for _, id := range tp.EvidenceIDs {
			if id = strings.TrimSpace(id); id != "" {
				values = append(values, id)
			}
		}
		c.find(PrepRuleUnknownEvidence, field, question, text, values)
		return TalkingPoint{}, false
	}
	if rule, values := c.problem(text, c.numbersOf(ids), gap, terms); rule != "" {
		c.find(rule, field, question, text, values)
		return TalkingPoint{}, false
	}
	return TalkingPoint{Text: text, EvidenceItemIDs: ids}, true
}

// evidence keeps the ids that are items of the main CV, once each.
func (c *prepChecker) evidence(raw []string) []uuid.UUID {
	var out []uuid.UUID
	for _, s := range raw {
		id, err := uuid.Parse(strings.TrimSpace(s))
		if err != nil || id == uuid.Nil {
			continue
		}
		if _, ok := c.items[id]; !ok || containsID(out, id) {
			continue
		}
		out = append(out, id)
		if len(out) == MaxEvidencePerPoint {
			break
		}
	}
	return out
}

// numbersOf is the set of numbers the items state (their texts; of dates only the years).
func (c *prepChecker) numbersOf(ids []uuid.UUID) NumberSet {
	set := NumberSet{}
	for _, id := range ids {
		for _, t := range c.items[id].numbers {
			set.Add(t, c.mainLang)
		}
	}
	return set
}

// problem checks one statement of the candidate: its numbers, the gaps it names and the skills.
func (c *prepChecker) problem(text string, numbers NumberSet, gap bool, terms []string) (PrepRule, []string) {
	if missing := numbers.Missing(text, c.lang); len(missing) > 0 {
		return PrepRuleNewNumber, missing
	}
	if !gap {
		if found := MentionedTerms(text, c.gapTerms); len(found) > 0 {
			return PrepRuleGapSkillMentioned, found
		}
	} else if claimed := c.claimedGaps(text, terms); len(claimed) > 0 {
		return PrepRuleGapClaimed, claimed
	}
	excused := []string{}
	if gap {
		excused = terms
	}
	if unknown := c.unknownSkills(text, excused); len(unknown) > 0 {
		return PrepRuleSkillNotInCV, unknown
	}
	return "", nil
}

// sentences keeps the sentences of an outline or a gap strategy that pass the checks.
func (c *prepChecker) sentences(field, question, text string, limit int, numbers NumberSet, gap bool, terms []string) string {
	if runeLen(text) > limit {
		c.find(PrepRuleTooLong, field, question, text, nil)
		return ""
	}
	var kept strings.Builder
	for _, s := range Sentences(text) {
		if strings.TrimSpace(s) == "" {
			continue
		}
		if rule, values := c.problem(s, numbers, gap, terms); rule != "" {
			c.find(rule, field, question, strings.TrimSpace(s), values)
			continue
		}
		kept.WriteString(s)
	}
	return strings.TrimSpace(kept.String())
}

// claimedGaps are the terms a text names in a sentence that does not say they are missing or
// being learnt: a claim of experience the CV does not show.
func (c *prepChecker) claimedGaps(text string, terms []string) []string {
	var out []string
	for _, s := range Sentences(text) {
		found := MentionedTerms(s, terms)
		if len(found) == 0 || admitsGap(s, c.lang) {
			continue
		}
		for _, f := range found {
			if !containsFold(out, f) {
				out = append(out, f)
			}
		}
	}
	return out
}

// unknownSkills are the skills or tools a text names that the CV (or the listing's company and
// title) does not have; excused terms are left to the gap check.
func (c *prepChecker) unknownSkills(text string, excused []string) []string {
	var out []string
	for _, w := range splitWords(text) {
		if !techLike(w.text) || c.allowed.HasPhrase(w.text) || containsFold(excused, w.text) || containsFold(out, w.text) {
			continue
		}
		if len(MentionedTerms(w.text, excused)) > 0 {
			continue
		}
		out = append(out, w.text)
	}
	return out
}

func containsFold(items []string, s string) bool {
	key := strings.Join(Tokens(s), " ")
	for _, it := range items {
		if strings.Join(Tokens(it), " ") == key {
			return true
		}
	}
	return false
}

// techLike reports whether a word, as written, names a skill or tool: symbols (C++, C#), a dot
// (Node.js, .NET), capitals inside a word with small letters (PostgreSQL, GraphQL), or a known
// technology written with a capital (Kubernetes, React; "react" in lower case is the verb).
func techLike(w string) bool {
	if isStopWord(w) || !hasLetter(w) {
		return false
	}
	if strings.ContainsAny(w, "+#.") {
		return true
	}
	first, size := utf8.DecodeRuneInString(w)
	rest := w[size:]
	if strings.IndexFunc(rest, unicode.IsUpper) >= 0 && strings.IndexFunc(rest, unicode.IsLower) >= 0 {
		return true
	}
	return unicode.IsUpper(first) && techTerms[strings.Join(Tokens(w), " ")]
}

// gapAdmissions are words that say a skill is missing or being learnt, folded, per language.
var gapAdmissions = map[string]map[string]bool{
	"en": wordSet(`not never no without yet haven hasn hadn didn don doesn isn wasn aren weren cannot learning learn studying unfamiliar lack lacking missing gap`),
	"hu": wordSet(`nem nincs nincsen sosem soha semmi nelkul hianyzik hiany hianyom tanulom tanulnam tanulni tanulok megtanulnam megtanulni megtanulom ismerkedem ismerkednek ismerkednem ismerkedni`),
	"de": wordSet(`nicht kein keine keinen keinem keiner nie niemals ohne lerne lernen einarbeiten einarbeitung fehlt fehlende`),
	"fr": wordSet(`ne pas jamais sans aucun aucune apprendre apprends manque`),
	"es": wordSet(`no nunca sin aprender aprendiendo falta`),
	"it": wordSet(`non mai senza imparare imparando manca`),
	"nl": wordSet(`niet geen nooit zonder leren ontbreekt`),
	"pt": wordSet(`nao nunca sem aprender aprendendo falta`),
	"pl": wordSet(`nie nigdy bez ucze uczyc uczenia brak`),
}

func wordSet(words string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(words) {
		m[Fold(w)] = true
	}
	return m
}

// admitsGap reports whether a sentence says something is missing or being learnt (in the
// preparation's language; English for languages without a list).
func admitsGap(sentence, lang string) bool {
	words, ok := gapAdmissions[baseLanguage(lang)]
	if !ok {
		words = gapAdmissions["en"]
	}
	for _, t := range Tokens(sentence) {
		if words[t] {
			return true
		}
	}
	return false
}

// shortList keeps the trimmed, distinct entries of a list within the limits.
func (c *prepChecker) shortList(field string, items []string, maxItems int) []string {
	out := []string{}
	seen := map[string]bool{}
	for i, s := range items {
		if len(out) == maxItems {
			break
		}
		s = strings.TrimSpace(s)
		key := strings.Join(Tokens(s), " ")
		if key == "" || seen[key] {
			continue
		}
		if runeLen(s) > MaxShortPrepText {
			c.find(PrepRuleTooLong, fmt.Sprintf("%s/%d", field, i), "", s, nil)
			continue
		}
		seen[key] = true
		out = append(out, s)
	}
	return out
}
