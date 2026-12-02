package domain

import (
	"strings"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// The match analysis comes from the AI in the same call as the tailored CV and is checked before
// it is shown (D-10): the score is kept between 0 and 100; a matched keyword must appear in the
// main CV and a missing one (a gap) must not, so false gaps and false matches go; a requirement
// must come from the listing (its words appear in the listing's text); evidence must name items
// of the main CV, and a requirement without any is not covered.

// Limits of a match analysis.
const (
	MaxMatchKeywords  = 50
	MaxCoverage       = 100
	MaxNotes          = 10
	MaxNoteLength     = 500
	maxRequirementLen = 500
	maxKeywordLen     = 100
)

// MatchCheck counts what SanitiseMatch removed or changed.
type MatchCheck struct {
	ScoreClamped     bool
	FalseGaps        int
	FalseMatches     int
	UnknownEvidence  int
	InventedRequires int
}

// SanitiseMatch checks an AI's match analysis against the main CV and the listing.
func SanitiseMatch(m Match, main cvdoc.Document, listing contracts.JobListing) (Match, MatchCheck) {
	var check MatchCheck
	cv := NewCorpus(DocumentTexts(main)...)
	out := Match{Score: m.Score}
	if out.Score < 0 {
		out.Score, check.ScoreClamped = 0, true
	}
	if out.Score > 100 {
		out.Score, check.ScoreClamped = 100, true
	}

	out.MatchedKeywords = []string{}
	for _, k := range uniqueFold(m.MatchedKeywords, MaxMatchKeywords*2) {
		if !cv.HasPhrase(k) {
			check.FalseMatches++
			continue
		}
		if len(out.MatchedKeywords) < MaxMatchKeywords {
			out.MatchedKeywords = append(out.MatchedKeywords, k)
		}
	}
	out.MissingKeywords = []string{}
	for _, k := range uniqueFold(m.MissingKeywords, MaxMatchKeywords*2) {
		if cv.HasPhrase(k) {
			check.FalseGaps++
			continue
		}
		if len(out.MissingKeywords) < MaxMatchKeywords {
			out.MissingKeywords = append(out.MissingKeywords, k)
		}
	}

	listingText := NewCorpus(listingTexts(listing)...)
	out.RequirementCoverage = []Coverage{}
	seen := map[string]bool{}
	for _, cov := range m.RequirementCoverage {
		req := strings.TrimSpace(cov.Requirement)
		key := strings.Join(Tokens(req), " ")
		if req == "" || runeLen(req) > maxRequirementLen || seen[key] {
			continue
		}
		if !listingText.HasAllWords(req) {
			check.InventedRequires++
			continue
		}
		seen[key] = true
		evidence := []uuid.UUID{}
		for _, id := range cov.EvidenceItemIDs {
			if id == uuid.Nil || !HasItem(main, id) {
				check.UnknownEvidence++
				continue
			}
			if !containsID(evidence, id) {
				evidence = append(evidence, id)
			}
		}
		out.RequirementCoverage = append(out.RequirementCoverage, Coverage{Requirement: req, Covered: cov.Covered && len(evidence) > 0, EvidenceItemIDs: evidence})
		if len(out.RequirementCoverage) == MaxCoverage {
			break
		}
	}

	out.Notes = []string{}
	for _, n := range m.Notes {
		if n = strings.TrimSpace(n); n != "" && runeLen(n) <= MaxNoteLength && len(out.Notes) < MaxNotes {
			out.Notes = append(out.Notes, n)
		}
	}
	return out, check
}

func containsID(ids []uuid.UUID, id uuid.UUID) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

func listingTexts(l contracts.JobListing) []string {
	out := []string{l.Title, l.Company, l.Location, l.DescriptionText}
	out = append(out, l.Requirements...)
	out = append(out, l.NiceToHave...)
	out = append(out, l.Responsibilities...)
	out = append(out, l.Benefits...)
	return out
}

// GapTerms are the skills a rephrased text may not name: the listing's keywords the main CV does
// not mention, and the checked match analysis's missing keywords.
func GapTerms(deterministicMissing []string, m *Match) []string {
	terms := append([]string{}, deterministicMissing...)
	if m != nil {
		terms = append(terms, m.MissingKeywords...)
	}
	return uniqueFold(terms, 200)
}
