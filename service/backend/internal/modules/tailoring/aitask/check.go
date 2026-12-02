package aitask

import (
	"errors"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
)

// ErrInvalidResult is returned when the checked tailored CV still breaks the CV document's rules
// (it never should: the check reverts to the main CV, which is valid).
var ErrInvalidResult = errors.New("the tailored CV does not pass the document's checks")

// Tailored is a checked tailoring result.
type Tailored struct {
	Document cvdoc.Document
	Match    domain.Match
	Changes  []domain.Change
	Honesty  domain.HonestyReport
	// MatchCheck counts what the match's sanity check removed.
	MatchCheck domain.MatchCheck
}

// Check turns an answer into the truthful tailored CV: the match analysis is checked first (its
// gaps feed the honesty check), then the draft is checked against the main CV (domain.VerifyAI).
// It never changes in.Main: the main CV may be shared with other goroutines (contracts.Candidate).
func Check(out TailorOutput, in TailorInput, template cvdoc.TemplateID) (Tailored, error) {
	main := in.Main.Clone()
	main.Normalise()
	match, matchCheck := domain.SanitiseMatch(out.MatchAnalysis(), main, in.Listing)
	keywords := domain.MatchKeywords(domain.ListingKeywords(in.Listing), domain.NewCorpus(domain.DocumentTexts(main)...))
	draft := out.Draft(main, LayoutFor(main, template, in.Language))
	result := domain.VerifyAI(domain.CheckInput{
		Main: main, Draft: draft, Language: in.Language, GapTerms: domain.GapTerms(keywords.Missing, &match),
	})
	doc := result.Document
	doc.Normalise()
	if errs := cvdoc.Validate(&doc, "/document"); len(errs) > 0 {
		return Tailored{}, ErrInvalidResult
	}
	return Tailored{Document: doc, Match: match, Changes: result.Changes, Honesty: domain.NewHonestyReport(result.Rejected),
		MatchCheck: matchCheck}, nil
}

// CheckLetter turns a cover letter answer into the truthful letter; like Check, it changes neither CV.
func CheckLetter(out CoverLetterOutput, main, tailored cvdoc.Document, listing contracts.JobListing, language, signature string) (domain.LetterContent, []domain.Finding, bool) {
	main = main.Clone()
	main.Normalise()
	keywords := domain.MatchKeywords(domain.ListingKeywords(listing), domain.NewCorpus(domain.DocumentTexts(main)...))
	return domain.VerifyLetter(domain.LetterInput{
		Content: domain.LetterContent{Greeting: out.Greeting, Paragraphs: out.Paragraphs, Closing: out.Closing, Signature: signature},
		Main:    main, Tailored: tailored, Language: language, GapTerms: keywords.Missing,
	})
}
