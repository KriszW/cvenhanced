// Package rendering renders tailored CVs and cover letters with the platform's renderer
// (internal/platform/cvdoc): the tailored CV with the main CV's photo, the downloads with their
// "<name> - <company> - <listing title>" names.
package rendering

import (
	"context"
	"errors"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
)

// ContentSecurityPolicy of an HTML preview: inline styles, data: fonts and images, nothing else
// (the same as the main CV's preview).
const ContentSecurityPolicy = "default-src 'none'; style-src 'unsafe-inline'; font-src data:; img-src data:; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'none'; sandbox"

// Format is a download format.
type Format string

// The download formats.
const (
	PDF  Format = "pdf"
	DOCX Format = "docx"
)

// Renderer renders a tailoring's documents.
type Renderer struct {
	R         *cvdoc.Renderer
	Candidate contracts.Candidate
}

// Ready returns the tailored CV of a ready tailoring, or TAILORING_NOT_READY.
func Ready(t domain.Tailoring) (cvdoc.Document, error) {
	if t.Status != domain.StatusReady || t.Document == nil {
		return cvdoc.Document{}, apierrors.TailoringNotReady.Err()
	}
	return *t.Document, nil
}

// options adds the photo the tailored CV shows (the main CV's, when the layout shows it).
func (r Renderer) options(ctx context.Context, t domain.Tailoring, d cvdoc.Document, o cvdoc.RenderOptions) (cvdoc.RenderOptions, error) {
	if !d.Layout.PhotoVisible || d.Basics.PhotoID == nil {
		return o, nil
	}
	photo, err := r.Candidate.CVPhoto(ctx, t.OwnerID, *d.Basics.PhotoID)
	if errors.Is(err, contracts.ErrPhotoNotFound) {
		return o, nil
	}
	if err != nil {
		return o, err
	}
	o.Photo = &photo
	return o, nil
}

// HTML is the tailored CV's self-contained HTML page (the preview).
func (r Renderer) HTML(ctx context.Context, t domain.Tailoring, o cvdoc.RenderOptions) ([]byte, error) {
	d, err := Ready(t)
	if err != nil {
		return nil, err
	}
	if o, err = r.options(ctx, t, d, o); err != nil {
		return nil, err
	}
	rendered, err := r.R.HTML(ctx, d, o)
	if err != nil {
		return nil, err
	}
	return rendered.HTML, nil
}

// PageCount renders a proposed or ready tailored CV document as PDF and returns its page count.
func (r Renderer) PageCount(ctx context.Context, t domain.Tailoring, d cvdoc.Document) (int, error) {
	o, err := r.options(ctx, t, d, cvdoc.RenderOptions{})
	if err != nil {
		return 0, err
	}
	return r.R.PageCount(ctx, d, o)
}

// Export is the tailored CV as a file named "<name> - <company> - <listing title>.<ext>".
func (r Renderer) Export(ctx context.Context, t domain.Tailoring, format Format, o cvdoc.RenderOptions) (cvdoc.File, error) {
	d, err := Ready(t)
	if err != nil {
		return cvdoc.File{}, err
	}
	if o, err = r.options(ctx, t, d, o); err != nil {
		return cvdoc.File{}, err
	}
	var f cvdoc.File
	switch format {
	case PDF:
		f, err = r.R.PDF(ctx, d, o)
	case DOCX:
		f, err = r.R.DOCX(ctx, d, o)
	default:
		return cvdoc.File{}, apierrors.Validation(apierrors.FieldError{Location: "query", Field: "format", Reason: "must be pdf or docx"})
	}
	if err != nil {
		return cvdoc.File{}, err
	}
	f.Filename = domain.ExportFilename(d.Basics.Name, t.ListingCompany, t.ListingTitle, "", string(format))
	return f, nil
}

// Letter is a cover letter as a file in the tailored CV's styling, named
// "<name> - <company> - <listing title> - <Cover letter>.<ext>"; date is the letter's date
// (YYYY-MM-DD).
func (r Renderer) Letter(ctx context.Context, t domain.Tailoring, c domain.CoverLetter, format Format, date string) (cvdoc.File, error) {
	d, err := Ready(t)
	if err != nil {
		return cvdoc.File{}, err
	}
	if c.Content == nil {
		return cvdoc.File{}, apierrors.CoverLetterNotReady.Err()
	}
	d.Layout.Language = c.Language
	letter := cvdoc.Letter{Date: date, Recipient: t.ListingCompany, Subject: cvdoc.LetterSubject(c.Language, t.ListingTitle),
		Greeting: c.Content.Greeting, Paragraphs: c.Content.Paragraphs, Closing: c.Content.Closing, Signature: c.Content.Signature}
	var f cvdoc.File
	switch format {
	case PDF:
		f, err = r.R.LetterPDF(ctx, d, letter, cvdoc.RenderOptions{})
	case DOCX:
		f, err = r.R.LetterDOCX(ctx, d, letter, cvdoc.RenderOptions{})
	default:
		return cvdoc.File{}, apierrors.Validation(apierrors.FieldError{Location: "query", Field: "format", Reason: "must be pdf or docx"})
	}
	if err != nil {
		return cvdoc.File{}, err
	}
	f.Filename = LetterFilename(d, t, c.Language, format)
	return f, nil
}

// LetterFilename is the name of a cover letter's file:
// "<name> - <company> - <listing title> - <Cover letter>.<ext>", the word in the letter's language.
func LetterFilename(d cvdoc.Document, t domain.Tailoring, language string, format Format) string {
	return domain.ExportFilename(d.Basics.Name, t.ListingCompany, t.ListingTitle, cvdoc.CoverLetterWord(language), string(format))
}
