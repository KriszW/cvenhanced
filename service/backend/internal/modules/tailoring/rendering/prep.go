package rendering

import (
	"context"
	"embed"
	"encoding/json"
	"strconv"
	"strings"
	"sync"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// An interview preparation is downloaded as a simple, readable document rendered by cvdoc like a
// CV: the applicant's name with "Interview preparation: <title> · <company>" as the headline, no
// contact data, then one section per category (each question an entry: why they ask, the outline,
// the gap strategy and the owner's notes as its text, the talking points with the CV entries they
// come from as its bullet points), the questions to ask and the checklist. Always the
// single-column ATS-classic template (the easiest to read), with the tailored CV's accent and
// page size. The words come from messages/<lang>.json (en, hu, de; English otherwise).

//go:embed messages/*.json
var prepMessageFiles embed.FS

// PrepWords are the words of an exported interview preparation in one language.
type PrepWords struct {
	Title          string            `json:"title"`
	WhyTheyAsk     string            `json:"why_they_ask"`
	From           string            `json:"from"`
	AnswerOutline  string            `json:"answer_outline"`
	GapRequirement string            `json:"gap_requirement"`
	GapStrategy    string            `json:"gap_strategy"`
	Notes          string            `json:"notes"`
	AnswerDraft    string            `json:"answer_draft"`
	QuestionsToAsk string            `json:"questions_to_ask"`
	Checklist      string            `json:"checklist"`
	Done           string            `json:"done"`
	Categories     map[string]string `json:"categories"`
}

var (
	prepWordsOnce sync.Once
	prepWordsAll  map[string]PrepWords
)

// PrepMessages returns the export's words by language (en, hu, de).
func PrepMessages() map[string]PrepWords {
	prepWordsOnce.Do(func() {
		prepWordsAll = map[string]PrepWords{}
		entries, err := prepMessageFiles.ReadDir("messages")
		if err != nil {
			panic(err)
		}
		for _, e := range entries {
			data, err := prepMessageFiles.ReadFile("messages/" + e.Name())
			if err != nil {
				panic(err)
			}
			var w PrepWords
			if err := json.Unmarshal(data, &w); err != nil {
				panic("rendering: " + e.Name() + ": " + err.Error())
			}
			prepWordsAll[strings.TrimSuffix(e.Name(), ".json")] = w
		}
	})
	return prepWordsAll
}

// PrepWordsFor returns the words of a language (its base language; English when there are none).
func PrepWordsFor(tag string) PrepWords {
	base, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(tag)), "-")
	all := PrepMessages()
	if w, ok := all[base]; ok {
		return w
	}
	return all["en"]
}

func fill(template string, values map[string]string) string {
	out := template
	for k, v := range values {
		out = strings.ReplaceAll(out, "{{"+k+"}}", v)
	}
	return out
}

// PrepFilename is the name of an interview preparation's file:
// "<name> - <company> - <listing title> - <Interview preparation>.<ext>", the word in its language.
func PrepFilename(d cvdoc.Document, t domain.Tailoring, language string, format Format) string {
	return domain.ExportFilename(d.Basics.Name, t.ListingCompany, t.ListingTitle, PrepWordsFor(language).Title, string(format))
}

// PrepDocument is the interview preparation as the CV document cvdoc renders. Its section and
// entry ids are derived from the preparation's, so the same preparation gives the same file.
func PrepDocument(t domain.Tailoring, tailored cvdoc.Document, p domain.InterviewPrep) cvdoc.Document {
	words := PrepWordsFor(p.Language)
	source := tailored
	if t.Source != nil {
		source = *t.Source
	}
	var where []string
	for _, s := range []string{t.ListingTitle, t.ListingCompany} {
		if s = strings.TrimSpace(s); s != "" {
			where = append(where, s)
		}
	}
	headline := words.Title
	if len(where) > 0 {
		headline += ": " + strings.Join(where, " · ")
	}
	doc := cvdoc.Document{
		SchemaVersion: 1,
		Basics:        cvdoc.Basics{Name: tailored.Basics.Name, Headline: headline},
		Layout: cvdoc.Layout{TemplateID: cvdoc.TemplateATSClassic, Accent: tailored.Layout.Accent, PageSize: tailored.Layout.PageSize,
			FontScale: tailored.Layout.FontScale, Language: p.Language, HiddenSections: []cvdoc.SectionKey{}},
	}
	id := func(name string) uuid.UUID { return uuid.NewSHA1(p.ID, []byte(name)) }
	add := func(section cvdoc.CustomSection) {
		if len(section.Items) == 0 {
			return
		}
		doc.CustomSections = append(doc.CustomSections, section)
		doc.Layout.SectionOrder = append(doc.Layout.SectionOrder, cvdoc.CustomSectionKey(section.ID))
	}
	var content domain.PrepContent
	if p.Content != nil {
		content = *p.Content
	}
	for _, category := range domain.QuestionCategories {
		section := cvdoc.CustomSection{ID: id("category:" + string(category)), Title: words.Categories[string(category)], Items: []cvdoc.CustomItem{}}
		for _, q := range content.Questions {
			if q.Category != category {
				continue
			}
			section.Items = append(section.Items, prepEntry(q, p.Notes.Questions[q.ID], words, source))
		}
		add(section)
	}
	ask := cvdoc.CustomSection{ID: id("questions_to_ask"), Title: words.QuestionsToAsk, Items: []cvdoc.CustomItem{}}
	for i, q := range content.QuestionsToAsk {
		ask.Items = append(ask.Items, cvdoc.CustomItem{ID: id("ask:" + strconv.Itoa(i)), Title: q, Highlights: []string{}})
	}
	add(ask)
	checklist := cvdoc.CustomSection{ID: id("checklist"), Title: words.Checklist, Items: []cvdoc.CustomItem{}}
	for i, item := range content.Checklist {
		if p.Notes.Checked(i) {
			item += " " + words.Done
		}
		checklist.Items = append(checklist.Items, cvdoc.CustomItem{ID: id("checklist:" + strconv.Itoa(i)), Title: item, Highlights: []string{}})
	}
	add(checklist)
	doc.Normalise()
	return doc
}

func prepEntry(q domain.Question, notes domain.QuestionNotes, words PrepWords, source cvdoc.Document) cvdoc.CustomItem {
	var lines []string
	line := func(template, text string) {
		if text = strings.TrimSpace(text); text != "" {
			lines = append(lines, fill(template, map[string]string{"text": text}))
		}
	}
	line(words.WhyTheyAsk, q.WhyTheyAsk)
	line(words.GapRequirement, q.GapRequirement)
	line(words.AnswerOutline, q.AnswerOutline)
	line(words.GapStrategy, q.GapStrategy)
	line(words.Notes, notes.Notes)
	line(words.AnswerDraft, notes.AnswerDraft)
	points := make([]string, 0, len(q.TalkingPoints))
	for _, tp := range q.TalkingPoints {
		var labels []string
		for _, id := range tp.EvidenceItemIDs {
			if label, _, ok := domain.ItemLabel(source, id); ok && label != "" {
				labels = append(labels, label)
			}
		}
		text := tp.Text
		if len(labels) > 0 {
			text += " (" + fill(words.From, map[string]string{"items": strings.Join(labels, "; ")}) + ")"
		}
		points = append(points, text)
	}
	return cvdoc.CustomItem{ID: q.ID, Title: q.Question, Description: strings.Join(lines, "\n"), Highlights: points}
}

// ReadyPrep returns the content of a ready preparation, or INTERVIEW_PREP_NOT_READY.
func ReadyPrep(p domain.InterviewPrep) error {
	if p.Status != domain.StatusReady || p.Content == nil {
		return apierrors.InterviewPrepNotReady.Err()
	}
	return nil
}

// InterviewPrep is a ready interview preparation as a file named
// "<name> - <company> - <listing title> - <Interview preparation>.<ext>".
func (r Renderer) InterviewPrep(ctx context.Context, t domain.Tailoring, p domain.InterviewPrep, format Format) (cvdoc.File, error) {
	d, err := Ready(t)
	if err != nil {
		return cvdoc.File{}, err
	}
	if err := ReadyPrep(p); err != nil {
		return cvdoc.File{}, err
	}
	doc := PrepDocument(t, d, p)
	var f cvdoc.File
	switch format {
	case PDF:
		f, err = r.R.PDF(ctx, doc, cvdoc.RenderOptions{})
	case DOCX:
		f, err = r.R.DOCX(ctx, doc, cvdoc.RenderOptions{})
	default:
		return cvdoc.File{}, apierrors.Validation(apierrors.FieldError{Location: "query", Field: "format", Reason: "must be pdf or docx"})
	}
	if err != nil {
		return cvdoc.File{}, err
	}
	f.Filename = PrepFilename(d, t, p.Language, format)
	return f, nil
}
