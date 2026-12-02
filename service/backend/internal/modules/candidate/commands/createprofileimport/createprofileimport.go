// Package createprofileimport is the command behind POST /api/v1/cv/imports/profile: the owner's
// LinkedIn profile, as the browser extension read it in the owner's browser (D-06, D-30), becomes
// a CV import. The draft is built at once and without AI (importing.FromProfile), so the import
// is ready; it is reviewed and applied like every import (getimport, applyimport). There is no
// file: the import is stored with its file already gone (the clean-up never looks at it) and a
// blob key that names none. Audited as candidate.cv.import.create (format, status, the sections
// read and the counts, never the profile's content).
package createprofileimport

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/apimap"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/importing"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Input is the command's input.
type Input struct {
	OwnerID uuid.UUID
	Profile importing.Profile
}

// Handler answers createCvProfileImport.
type Handler struct {
	command cqrs.Handler[Input, domain.Import]
}

// New returns the handler.
func New(s store.Store, clock func() time.Time, newID func() uuid.UUID, m metrics.Metrics) *Handler {
	return &Handler{command: cqrs.Command("candidate.create_profile_import", func(ctx context.Context, in Input) (domain.Import, error) {
		format := string(domain.FormatLinkedInProfile)
		doc, flags, err := importing.FromProfile(in.Profile, newID)
		if errors.Is(err, importing.ErrProfileEmpty) {
			m.Import(ctx, format, "empty")
			return domain.Import{}, apierrors.CvImportProfileEmpty.Err()
		}
		if err != nil {
			return domain.Import{}, err
		}
		now := domain.Now(clock)
		imp := domain.Import{ID: newID(), OwnerID: in.OwnerID, Format: domain.FormatLinkedInProfile,
			FileName: importing.ProfileFileName(in.Profile.URL), Status: domain.ImportReady, Draft: &doc, Flags: flags,
			CreatedAt: now, CompletedAt: &now, FileDeletedAt: &now}
		imp.BlobKey = domain.ProfileImportKey(in.OwnerID, imp.ID)
		err = s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			if err := tx.InsertImport(ctx, imp); err != nil {
				return err
			}
			return tx.Audit(ctx, audit.Entry{
				Action: store.ActionImportCreate, TargetType: store.TargetImport, TargetID: imp.ID.String(),
				After: map[string]any{"format": format, "bytes": 0, "status": string(imp.Status), "flags": len(imp.Flags),
					"sections": in.Profile.Sections, "counts": counts(in.Profile)},
			})
		})
		if err != nil {
			return domain.Import{}, err
		}
		m.Import(ctx, format, string(imp.Status))
		for _, f := range imp.Flags {
			m.ImportFlag(ctx, string(f.Code))
		}
		return imp, nil
	})}
}

// counts are how many entries of each section arrived (the audit record's numbers, no content).
func counts(p importing.Profile) map[string]int {
	return map[string]int{"experience": len(p.Experience), "education": len(p.Education), "skills": len(p.Skills),
		"certifications": len(p.Certifications), "languages": len(p.Languages), "projects": len(p.Projects)}
}

// Handle implements the createCvProfileImport operation.
func (h *Handler) Handle(ctx context.Context, req api.CreateCvProfileImportRequestObject) (api.CreateCvProfileImportResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	if req.Body == nil {
		return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Reason: "a profile capture is required"})
	}
	imp, err := h.command(ctx, Input{OwnerID: ownerID, Profile: profileOf(*req.Body)})
	if err != nil {
		return nil, err
	}
	return api.CreateCvProfileImport201JSONResponse(apimap.Import(imp, nil)), nil
}

// profileOf maps the contract's capture onto the importer's plain types.
func profileOf(c api.ProfileCapture) importing.Profile {
	p := importing.Profile{URL: c.ProfileUrl, Name: str(c.Name), Headline: str(c.Headline), Location: str(c.Location),
		About: str(c.About), Skills: c.Skills}
	for _, s := range c.CapturedSections {
		p.Sections = append(p.Sections, string(s))
	}
	for _, w := range c.Experience {
		p.Experience = append(p.Experience, importing.ProfilePosition{Company: w.Company, Title: w.Title, Location: str(w.Location),
			EmploymentType: str(w.EmploymentType), Start: w.Start, End: str(w.End), Lines: w.DescriptionLines})
	}
	for _, e := range c.Education {
		p.Education = append(p.Education, importing.ProfileEducation{School: e.School, Degree: str(e.Degree), Field: str(e.Field),
			Grade: str(e.Grade), Start: str(e.Start), End: str(e.End), Lines: e.DescriptionLines})
	}
	for _, cert := range c.Certifications {
		p.Certifications = append(p.Certifications, importing.ProfileCertification{Name: cert.Name, Issuer: str(cert.Issuer),
			Issued: str(cert.Issued), URL: str(cert.Url)})
	}
	for _, l := range c.Languages {
		p.Languages = append(p.Languages, importing.ProfileLanguage{Language: l.Language, Proficiency: str(l.ProficiencyText)})
	}
	for _, pr := range c.Projects {
		p.Projects = append(p.Projects, importing.ProfileProject{Name: pr.Name, Start: str(pr.Start), End: str(pr.End),
			URL: str(pr.Url), Lines: pr.DescriptionLines})
	}
	return p
}

func str(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}
