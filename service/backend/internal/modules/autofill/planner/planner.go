// Package planner builds a fill plan for one form: it reads what the plan fills from through the
// other modules' query contracts (the application profile and the main CV, the listing, the
// listing's tailored CV), runs the deterministic steps of the domain (sensitive questions first,
// then the profile and the CV), the answer library, one AI call for the open questions that are
// left, and picks the CV and cover letter files for upload fields. It stores nothing: the
// createplan command does.
package planner

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// DefaultAITimeout bounds the one AI call of a plan (the extension waits for the answer).
const DefaultAITimeout = 2 * time.Minute

// Deps are what the planner reads from.
type Deps struct {
	AI        ai.Client
	Candidate contracts.Candidate
	Jobs      contracts.Jobs
	Tailoring contracts.Tailoring
	Clock     func() time.Time
	Logger    *zap.Logger
	// AITimeout bounds the AI call (DefaultAITimeout when zero).
	AITimeout time.Duration
}

// Planner builds fill plans.
type Planner struct {
	d Deps
}

// New returns a planner.
func New(d Deps) *Planner {
	if d.AITimeout <= 0 {
		d.AITimeout = DefaultAITimeout
	}
	if d.Logger == nil {
		d.Logger = zap.NewNop()
	}
	return &Planner{d: d}
}

// Input is one form scan.
type Input struct {
	OwnerID   uuid.UUID
	PageURL   string
	PageTitle string
	ListingID *uuid.UUID
	// Language is the page's language (BCP 47, "" when unknown).
	Language string
	Fields   []domain.Field
	// Answers are the owner's active library answers.
	Answers []domain.Answer
}

// Outcome is a plan without its id and time, and the facts the AI step used.
type Outcome struct {
	Plan domain.Plan
	// AIQuestions is how many questions were sent to the AI (0 when none).
	AIQuestions int
}

// Build plans the form.
func (p *Planner) Build(ctx context.Context, in Input) (Outcome, error) {
	facts, tailored, err := p.facts(ctx, in)
	if err != nil {
		return Outcome{}, err
	}
	plan := domain.Plan{OwnerID: in.OwnerID, ListingID: in.ListingID, PageURL: in.PageURL, PageTitle: in.PageTitle,
		AIStatus: domain.AINotNeeded}
	plan.Language = planLanguage(in.Language, facts, tailored)
	facts.Language = domain.BaseLanguage(plan.Language)

	mapped := domain.MapFields(in.Fields, facts)
	plan.File, plan.CoverLetterFile = p.files(mapped, facts, tailored)
	plan.AnswersUsed = p.library(mapped, in.Answers, facts.Language)
	out := Outcome{}
	plan.AIStatus, out.AIQuestions = p.draft(ctx, mapped, facts)

	plan.Fills = make([]domain.Fill, len(mapped))
	for i, m := range mapped {
		plan.Fills[i] = m.Fill
	}
	if !slices.ContainsFunc(plan.Fills, attaches(domain.AttachCV)) {
		plan.File = nil
	}
	if !slices.ContainsFunc(plan.Fills, attaches(domain.AttachCoverLetter)) {
		plan.CoverLetterFile = nil
	}
	out.Plan = plan
	return out, nil
}

// attaches reports whether a fill attaches the plan's file of that kind.
func attaches(kind domain.AttachKind) func(domain.Fill) bool {
	return func(f domain.Fill) bool { return f.Action == domain.ActionAttachFile && f.FileKind == kind }
}

// facts reads the profile, the main CV, the listing and its tailored CV.
func (p *Planner) facts(ctx context.Context, in Input) (*domain.Facts, *contracts.TailoredCV, error) {
	profile, err := p.d.Candidate.Profile(ctx, in.OwnerID)
	if err != nil {
		return nil, nil, err
	}
	facts := &domain.Facts{Profile: profile.Profile, ProfileSaved: !profile.IsDefault, Today: p.d.Clock().UTC()}
	main, err := p.d.Candidate.CurrentCV(ctx, in.OwnerID)
	switch {
	case err == nil:
		doc := main.Document
		facts.MainCV = &doc
	case !errors.Is(err, contracts.ErrNoMainCV):
		return nil, nil, err
	}
	var tailored *contracts.TailoredCV
	if in.ListingID != nil {
		listing, err := p.d.Jobs.Listing(ctx, in.OwnerID, *in.ListingID)
		if err != nil {
			return nil, nil, err
		}
		facts.Listing = &listing
		t, err := p.d.Tailoring.CurrentTailoring(ctx, in.OwnerID, *in.ListingID)
		switch {
		case err == nil:
			tailored = &t
			doc := t.Document
			facts.Tailored = &doc
		case !errors.Is(err, contracts.ErrNoTailoring):
			return nil, nil, err
		}
	}
	return facts, tailored, nil
}

// planLanguage is the language the plan writes in: the page's, else the listing's, else the
// tailored CV's, else the main CV's.
func planLanguage(page string, facts *domain.Facts, tailored *contracts.TailoredCV) string {
	switch {
	case page != "":
		return page
	case facts.Listing != nil && facts.Listing.Language != "":
		return facts.Listing.Language
	case tailored != nil && tailored.Language != "":
		return tailored.Language
	case facts.MainCV != nil && facts.MainCV.Layout.Language != "":
		return facts.MainCV.Layout.Language
	}
	return ""
}

// library answers the fields still open from the owner's saved answers.
func (p *Planner) library(mapped []domain.Mapped, answers []domain.Answer, lang string) []uuid.UUID {
	if len(answers) == 0 {
		return nil
	}
	byKey := domain.IndexAnswers(answers)
	var used []uuid.UUID
	for i := range mapped {
		m := &mapped[i]
		if m.Final || !m.Kind.LibraryMayAnswer() || m.Field.Type == domain.TypeFile {
			continue
		}
		match, ok := domain.BestAnswer(m.Field.Question(), lang, answers, byKey)
		if !ok {
			continue
		}
		review := match.Similarity < domain.SureSimilarity
		fill, ok := domain.FillFromText(m.Field, match.Answer.Answer, domain.SourceAnswerLibrary,
			round2(0.95*match.Similarity), review, lang)
		if !ok {
			continue
		}
		id := match.Answer.ID
		fill.AnswerID = &id
		m.Fill, m.Final = fill, true
		if !slices.Contains(used, id) {
			used = append(used, id)
		}
	}
	return used
}

func round2(v float64) float64 { return float64(int(v*100+0.5)) / 100 }

// imageOnly reports whether a file input accepts only images (a photo, not a CV).
func imageOnly(accept string) bool {
	parts := strings.Split(strings.ToLower(accept), ",")
	seen := false
	for _, part := range parts {
		t := strings.TrimSpace(part)
		if t == "" {
			continue
		}
		seen = true
		if !strings.HasPrefix(t, "image/") && !slices.Contains([]string{".jpg", ".jpeg", ".png", ".gif", ".webp", ".heic"}, t) {
			return false
		}
	}
	return seen
}

// files decides the upload fields: a CV field gets the listing's tailored CV, else the main CV;
// a lone generic upload field too (to look at); a cover letter field gets the written cover
// letter of the listing's tailored CV (to look at), else it is left for the owner.
func (p *Planner) files(mapped []domain.Mapped, facts *domain.Facts, tailored *contracts.TailoredCV) (*domain.PlanFile, *domain.PlanCoverLetterFile) {
	file, letter := planFile(facts, tailored), coverLetterFile(tailored)
	cvFields, generic := 0, 0
	for _, m := range mapped {
		switch {
		case m.Field.Type != domain.TypeFile || m.Fill.Sensitive:
		case m.Kind == domain.KindCVFile && !imageOnly(m.Field.Accept):
			cvFields++
		case m.Kind == domain.KindGenericFile && !imageOnly(m.Field.Accept):
			generic++
		}
	}
	for i := range mapped {
		m := &mapped[i]
		if m.Field.Type != domain.TypeFile || m.Fill.Sensitive {
			continue
		}
		attach, review, confidence := false, false, 0.95
		switch {
		case imageOnly(m.Field.Accept):
		case m.Kind == domain.KindCVFile:
			attach = true
		case m.Kind == domain.KindGenericFile && cvFields == 0 && generic == 1:
			attach, review, confidence = true, true, 0.6
		case m.Kind == domain.KindCoverLetterFile:
			if letter == nil {
				m.Fill = domain.Skip(m.Field.Key, domain.ReasonCoverLetterFile, true)
				continue
			}
			m.Fill = attachFill(m.Field, domain.AttachCoverLetter, domain.SourceTailoredCV, confidence, true)
			continue
		}
		if !attach {
			m.Fill = domain.Skip(m.Field.Key, domain.ReasonFileNotRecognised, m.Field.Required)
			continue
		}
		if file == nil {
			m.Fill = domain.Skip(m.Field.Key, domain.ReasonNoCVFile, true)
			continue
		}
		src := domain.SourceCV
		if file.Kind == domain.FileTailoredCV {
			src = domain.SourceTailoredCV
		}
		m.Fill = attachFill(m.Field, domain.AttachCV, src, confidence, review)
	}
	return file, letter
}

// attachFill attaches one of the plan's files to an upload field; a field that holds a file
// already is marked for review.
func attachFill(f domain.Field, kind domain.AttachKind, src domain.Source, confidence float64, review bool) domain.Fill {
	fill := domain.Fill{Key: f.Key, Action: domain.ActionAttachFile, FileKind: kind, Source: src, Confidence: confidence,
		NeedsReview: review}
	if strings.TrimSpace(f.CurrentValue) != "" {
		fill.NeedsReview, fill.Reason = true, domain.ReasonReplacesCurrentValue
	}
	return fill
}

// coverLetterFile is the cover letter to attach: the written letter of the listing's ready
// tailored CV, else none.
func coverLetterFile(tailored *contracts.TailoredCV) *domain.PlanCoverLetterFile {
	if tailored == nil || tailored.CoverLetter == nil {
		return nil
	}
	return &domain.PlanCoverLetterFile{TailoringID: tailored.ID, Filename: tailored.CoverLetter.Filename}
}

// planFile is the CV to attach: the listing's ready tailored CV, else the saved main CV.
func planFile(facts *domain.Facts, tailored *contracts.TailoredCV) *domain.PlanFile {
	if tailored != nil {
		id := tailored.ID
		var company, title string
		if facts.Listing != nil {
			company, title = facts.Listing.Company, facts.Listing.Title
		}
		return &domain.PlanFile{Kind: domain.FileTailoredCV, TailoringID: &id,
			Filename: ExportFilename(tailored.Document.Basics.Name, company, title)}
	}
	if facts.MainCV != nil {
		return &domain.PlanFile{Kind: domain.FileMainCV, Filename: cvdoc.Filename(facts.MainCV.Basics.Name, cvdoc.FormatPDF)}
	}
	return nil
}

// ExportFilename is a tailored CV's PDF name, as the tailoring module names it:
// "<name> - <company> - <listing title>.pdf", each part cleaned like cvdoc's file names.
func ExportFilename(name, company, title string) string {
	var parts []string
	for _, p := range []struct {
		text string
		max  int
	}{{name, 60}, {company, 60}, {title, 80}} {
		if clean := cvdoc.CleanFilenamePart(p.text, p.max); clean != "" {
			parts = append(parts, clean)
		}
	}
	if len(parts) == 0 {
		return "CV.pdf"
	}
	return strings.Join(parts, " - ") + ".pdf"
}
