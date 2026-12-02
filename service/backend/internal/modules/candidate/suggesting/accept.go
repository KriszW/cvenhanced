package suggesting

import (
	"errors"
	"strings"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
)

// Errors of accepting a suggestion.
var (
	ErrNotApplicable = errors.New("the suggestion has no single text field")
	ErrOutdated      = errors.New("the field no longer holds the suggestion's text")
	ErrPlaceholder   = errors.New("the text still holds a placeholder of the proposal")
)

// Accept writes the owner's final text into the field a suggestion is about. The field must still
// hold the text the suggestion was made for (ErrOutdated), and the text may not keep one of the
// proposal's placeholders (ErrPlaceholder). The caller validates the document.
func Accept(doc *cvdoc.Document, s domain.Suggestion, text string) error {
	if !s.Applicable {
		return ErrNotApplicable
	}
	current, ok := Current(*doc, s.ItemID, s.Field)
	if !ok || strings.TrimSpace(current) != strings.TrimSpace(s.Original) {
		return ErrOutdated
	}
	if s.Proposed != nil && HasPlaceholder(*s.Proposed, text) {
		return ErrPlaceholder
	}
	return Set(doc, s.ItemID, s.Field, text)
}
