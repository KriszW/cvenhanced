package importing

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// jstr is a JSON Resume string that also takes a number or a boolean (files in the wild write
// "score": 3.8), and null.
type jstr string

func (s *jstr) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	switch {
	case bytes.Equal(data, []byte("null")):
		*s = ""
	case len(data) > 0 && data[0] == '"':
		var v string
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*s = jstr(v)
	case bytes.Equal(data, []byte("true")), bytes.Equal(data, []byte("false")):
		*s = jstr(data)
	default:
		var n json.Number
		if err := json.Unmarshal(data, &n); err != nil {
			return err
		}
		*s = jstr(n.String())
	}
	return nil
}

type jstrs []jstr

func (l jstrs) strings() []string {
	out := make([]string, 0, len(l))
	for _, s := range l {
		out = append(out, string(s))
	}
	return out
}

// jsonResume is the JSON Resume schema v1.0.0 (https://jsonresume.org/schema), the fields this
// import reads. Unknown fields are ignored, as the schema allows them.
type jsonResume struct {
	Basics *struct {
		Name     jstr `json:"name"`
		Label    jstr `json:"label"`
		Image    jstr `json:"image"`
		Email    jstr `json:"email"`
		Phone    jstr `json:"phone"`
		URL      jstr `json:"url"`
		Summary  jstr `json:"summary"`
		Location *struct {
			Address     jstr `json:"address"`
			PostalCode  jstr `json:"postalCode"`
			City        jstr `json:"city"`
			CountryCode jstr `json:"countryCode"`
			Region      jstr `json:"region"`
		} `json:"location"`
		Profiles []struct {
			Network  jstr `json:"network"`
			Username jstr `json:"username"`
			URL      jstr `json:"url"`
		} `json:"profiles"`
	} `json:"basics"`
	Work []struct {
		Name        jstr  `json:"name"`
		Location    jstr  `json:"location"`
		Description jstr  `json:"description"`
		Position    jstr  `json:"position"`
		URL         jstr  `json:"url"`
		StartDate   jstr  `json:"startDate"`
		EndDate     jstr  `json:"endDate"`
		Summary     jstr  `json:"summary"`
		Highlights  jstrs `json:"highlights"`
	} `json:"work"`
	Volunteer []struct {
		Organization jstr  `json:"organization"`
		Position     jstr  `json:"position"`
		URL          jstr  `json:"url"`
		StartDate    jstr  `json:"startDate"`
		EndDate      jstr  `json:"endDate"`
		Summary      jstr  `json:"summary"`
		Highlights   jstrs `json:"highlights"`
	} `json:"volunteer"`
	Education []struct {
		Institution jstr  `json:"institution"`
		URL         jstr  `json:"url"`
		Area        jstr  `json:"area"`
		StudyType   jstr  `json:"studyType"`
		StartDate   jstr  `json:"startDate"`
		EndDate     jstr  `json:"endDate"`
		Score       jstr  `json:"score"`
		Courses     jstrs `json:"courses"`
	} `json:"education"`
	Awards []struct {
		Title   jstr `json:"title"`
		Date    jstr `json:"date"`
		Awarder jstr `json:"awarder"`
		Summary jstr `json:"summary"`
	} `json:"awards"`
	Certificates []struct {
		Name   jstr `json:"name"`
		Date   jstr `json:"date"`
		URL    jstr `json:"url"`
		Issuer jstr `json:"issuer"`
	} `json:"certificates"`
	Publications []struct {
		Name        jstr `json:"name"`
		Publisher   jstr `json:"publisher"`
		ReleaseDate jstr `json:"releaseDate"`
		URL         jstr `json:"url"`
		Summary     jstr `json:"summary"`
	} `json:"publications"`
	Skills []struct {
		Name     jstr  `json:"name"`
		Level    jstr  `json:"level"`
		Keywords jstrs `json:"keywords"`
	} `json:"skills"`
	Languages []struct {
		Language jstr `json:"language"`
		Fluency  jstr `json:"fluency"`
	} `json:"languages"`
	Interests []struct {
		Name     jstr  `json:"name"`
		Keywords jstrs `json:"keywords"`
	} `json:"interests"`
	References []struct {
		Name      jstr `json:"name"`
		Reference jstr `json:"reference"`
	} `json:"references"`
	Projects []struct {
		Name        jstr  `json:"name"`
		Description jstr  `json:"description"`
		Highlights  jstrs `json:"highlights"`
		Keywords    jstrs `json:"keywords"`
		StartDate   jstr  `json:"startDate"`
		EndDate     jstr  `json:"endDate"`
		URL         jstr  `json:"url"`
		Roles       jstrs `json:"roles"`
		Entity      jstr  `json:"entity"`
		Type        jstr  `json:"type"`
	} `json:"projects"`
}

// jsonResumeSections are the top-level keys of a JSON Resume; a document with none of them is not
// one.
var jsonResumeSections = []string{"basics", "work", "volunteer", "education", "awards", "certificates", "publications",
	"skills", "languages", "interests", "references", "projects"}

// FromJSONResume maps a JSON Resume (schema v1.0.0) onto a CV draft, without AI: field by field,
// shortened to the CV's limits, dates normalised (a year alone becomes January, flagged). What
// the CV cannot hold (the photo address, references, a company's description, roles) is flagged
// as not imported; a language level in words is mapped to CEFR where it is clear. A document that
// is not JSON, or has none of the JSON Resume sections, is ErrUnreadable.
func FromJSONResume(data []byte, newID func() uuid.UUID) (cvdoc.Document, []domain.Flag, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(data, &keys); err != nil {
		return cvdoc.Document{}, nil, ErrUnreadable
	}
	known := false
	for _, k := range jsonResumeSections {
		if _, ok := keys[k]; ok {
			known = true
			break
		}
	}
	if !known {
		return cvdoc.Document{}, nil, ErrUnreadable
	}
	var jr jsonResume
	if err := json.Unmarshal(data, &jr); err != nil {
		return cvdoc.Document{}, nil, ErrUnreadable
	}
	b := &builder{newID: newID, levels: cefrFromWords}
	raw := rawDraft{}
	if jb := jr.Basics; jb != nil {
		raw.Basics = rawBasics{Name: string(jb.Name), Headline: string(jb.Label), Email: string(jb.Email), Phone: string(jb.Phone),
			Website: string(jb.URL), Summary: string(jb.Summary)}
		if l := jb.Location; l != nil {
			raw.Basics.Location = rawLocation{Address: string(l.Address), PostalCode: string(l.PostalCode), City: string(l.City),
				Region: string(l.Region), CountryCode: string(l.CountryCode)}
		}
		for _, p := range jb.Profiles {
			raw.Basics.Profiles = append(raw.Basics.Profiles, rawProfile{Network: string(p.Network), Username: string(p.Username), URL: string(p.URL)})
		}
		if jb.Image != "" {
			b.drop(domain.FlagNotImported, "/basics/photo_id", string(jb.Image))
		}
	}
	for _, w := range jr.Work {
		raw.Work = append(raw.Work, rawWork{Company: string(w.Name), Position: string(w.Position), Location: string(w.Location),
			StartDate: string(w.StartDate), EndDate: string(w.EndDate), Summary: string(w.Summary), Highlights: w.Highlights.strings(),
			URL: string(w.URL)})
		if w.Description != "" {
			b.drop(domain.FlagNotImported, "/work", string(w.Description))
		}
	}
	for _, v := range jr.Volunteer {
		raw.Volunteer = append(raw.Volunteer, rawVolunteer{Organization: string(v.Organization), Position: string(v.Position),
			StartDate: string(v.StartDate), EndDate: string(v.EndDate), Summary: string(v.Summary), Highlights: v.Highlights.strings()})
		if v.URL != "" {
			b.drop(domain.FlagNotImported, "/volunteer", string(v.URL))
		}
	}
	for _, e := range jr.Education {
		raw.Education = append(raw.Education, rawEducation{Institution: string(e.Institution), Area: string(e.Area),
			StudyType: string(e.StudyType), StartDate: string(e.StartDate), EndDate: string(e.EndDate), Score: string(e.Score),
			Courses: e.Courses.strings()})
		if e.URL != "" {
			b.drop(domain.FlagNotImported, "/education", string(e.URL))
		}
	}
	for _, a := range jr.Awards {
		raw.Awards = append(raw.Awards, rawAward{Title: string(a.Title), Awarder: string(a.Awarder), Date: string(a.Date), Summary: string(a.Summary)})
	}
	for _, c := range jr.Certificates {
		raw.Certifications = append(raw.Certifications, rawCertification{Name: string(c.Name), Issuer: string(c.Issuer), Date: string(c.Date), URL: string(c.URL)})
	}
	for _, p := range jr.Publications {
		raw.Publications = append(raw.Publications, rawPublication{Name: string(p.Name), Publisher: string(p.Publisher),
			ReleaseDate: string(p.ReleaseDate), URL: string(p.URL), Summary: string(p.Summary)})
	}
	for _, s := range jr.Skills {
		raw.Skills = append(raw.Skills, rawSkill{Name: string(s.Name), Level: string(s.Level), Keywords: s.Keywords.strings()})
	}
	for _, l := range jr.Languages {
		raw.Languages = append(raw.Languages, rawLanguage{Language: string(l.Language), Fluency: string(l.Fluency)})
	}
	for _, in := range jr.Interests {
		raw.Interests = append(raw.Interests, rawInterest{Name: string(in.Name), Keywords: in.Keywords.strings()})
	}
	for _, p := range jr.Projects {
		raw.Projects = append(raw.Projects, rawProject{Name: string(p.Name), Description: string(p.Description),
			Highlights: p.Highlights.strings(), Keywords: p.Keywords.strings(), StartDate: string(p.StartDate),
			EndDate: string(p.EndDate), URL: string(p.URL)})
		var extra []string
		if len(p.Roles) > 0 {
			extra = append(extra, strings.Join(p.Roles.strings(), ", "))
		}
		for _, v := range []jstr{p.Entity, p.Type} {
			if v != "" {
				extra = append(extra, string(v))
			}
		}
		if len(extra) > 0 {
			b.drop(domain.FlagNotImported, "/projects", strings.Join(extra, "; "))
		}
	}
	// References are other people's personal data: the application profile holds them, the CV
	// does not.
	for _, r := range jr.References {
		b.drop(domain.FlagNotImported, "/references", string(r.Name))
	}
	doc := b.build(raw)
	b.settle(&doc)
	return doc, nonNilFlags(b.flags), nil
}

// cefrFromWords maps the words JSON Resumes use for a language level onto CEFR, where the meaning
// is clear; other words are not guessed.
func cefrFromWords(v string) (cvdoc.Fluency, bool) {
	w := normalise(v)
	switch {
	case w == "":
		return "", false
	case strings.Contains(w, "native") || strings.Contains(w, "mother tongue") || strings.Contains(w, "bilingual") ||
		strings.Contains(w, "anyanyelv") || strings.Contains(w, "muttersprach"):
		return cvdoc.FluencyNative, true
	}
	for _, f := range []cvdoc.Fluency{cvdoc.FluencyA1, cvdoc.FluencyA2, cvdoc.FluencyB1, cvdoc.FluencyB2, cvdoc.FluencyC1, cvdoc.FluencyC2} {
		if strings.Contains(" "+w+" ", " "+strings.ToLower(string(f))+" ") {
			return f, true
		}
	}
	table := []struct {
		words []string
		level cvdoc.Fluency
	}{
		{[]string{"full professional", "fluent", "proficient", "advanced"}, cvdoc.FluencyC1},
		{[]string{"professional working", "upper intermediate"}, cvdoc.FluencyB2},
		{[]string{"limited working", "intermediate", "conversational"}, cvdoc.FluencyB1},
		{[]string{"elementary", "basic"}, cvdoc.FluencyA2},
		{[]string{"beginner"}, cvdoc.FluencyA1},
	}
	for _, row := range table {
		for _, word := range row.words {
			if strings.Contains(w, word) {
				return row.level, true
			}
		}
	}
	return "", false
}
