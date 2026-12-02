// Package suggesting finds improvements for the main CV (D-10): checks that need no AI (empty
// bullet lists, very long bullets, missing dates, missing contact details, mixed date precision),
// and the AI's suggestions per field (task "candidate.suggest"), checked so they never invent a
// number: a proposal may bring in a number only as a placeholder such as "[X%]" for the owner to
// fill in. It also writes an accepted text into the CV. Plain logic: no SQL, no HTTP.
package suggesting

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// Errors of writing a suggestion into the CV.
var (
	// ErrNoField: the CV has no such item or field (any more).
	ErrNoField = errors.New("the CV has no such field")
)

// Field is one text of the CV a suggestion can be about: the item (nil for the personal details),
// its section, the field inside it as a JSON pointer, and its text now.
type Field struct {
	ItemID  *uuid.UUID
	Section string
	Pointer string
	Text    string
	// Context names the item for the AI ("Senior Engineer at Acme, 2021-03 – now").
	Context string
	// Max is the field's length limit.
	Max int
	// Bullet is a bullet point (an empty text removes it).
	Bullet bool
}

// Fields lists the texts of the CV the AI may suggest improvements for, in the CV's order.
func Fields(doc cvdoc.Document) []Field {
	var out []Field
	add := func(f Field) {
		if strings.TrimSpace(f.Text) != "" {
			out = append(out, f)
		}
	}
	add(Field{Section: "basics", Pointer: "/headline", Text: doc.Basics.Headline, Max: cvdoc.MaxHeadline, Context: "headline"})
	add(Field{Section: "basics", Pointer: "/summary", Text: doc.Basics.Summary, Max: cvdoc.MaxSummary, Context: "summary"})
	bullets := func(id uuid.UUID, section, context string, items []string) {
		for i, h := range items {
			add(Field{ItemID: ptr(id), Section: section, Pointer: "/highlights/" + strconv.Itoa(i), Text: h, Max: cvdoc.MaxHighlight,
				Context: context, Bullet: true})
		}
	}
	for _, k := range doc.SectionOrder() {
		switch k {
		case cvdoc.SectionWork:
			for _, w := range doc.Work {
				ctx := fmt.Sprintf("%s at %s, %s – %s", w.Position, w.Company, w.StartDate, orNow(w.EndDate))
				add(Field{ItemID: ptr(w.ID), Section: "work", Pointer: "/position", Text: w.Position, Max: cvdoc.MaxShortText, Context: ctx})
				add(Field{ItemID: ptr(w.ID), Section: "work", Pointer: "/summary", Text: w.Summary, Max: cvdoc.MaxSummary, Context: ctx})
				bullets(w.ID, "work", ctx, w.Highlights)
			}
		case cvdoc.SectionEducation:
			for _, e := range doc.Education {
				ctx := fmt.Sprintf("%s %s at %s", e.StudyType, e.Area, e.Institution)
				add(Field{ItemID: ptr(e.ID), Section: "education", Pointer: "/area", Text: e.Area, Max: cvdoc.MaxShortText, Context: ctx})
				bullets(e.ID, "education", ctx, e.Highlights)
			}
		case cvdoc.SectionProjects:
			for _, p := range doc.Projects {
				add(Field{ItemID: ptr(p.ID), Section: "projects", Pointer: "/description", Text: p.Description, Max: cvdoc.MaxSummary, Context: p.Name})
				bullets(p.ID, "projects", p.Name, p.Highlights)
			}
		case cvdoc.SectionVolunteer:
			for _, v := range doc.Volunteer {
				ctx := fmt.Sprintf("%s at %s", v.Position, v.Organization)
				add(Field{ItemID: ptr(v.ID), Section: "volunteer", Pointer: "/summary", Text: v.Summary, Max: cvdoc.MaxSummary, Context: ctx})
				bullets(v.ID, "volunteer", ctx, v.Highlights)
			}
		case cvdoc.SectionAwards:
			for _, a := range doc.Awards {
				add(Field{ItemID: ptr(a.ID), Section: "awards", Pointer: "/summary", Text: a.Summary, Max: 1000, Context: a.Title})
			}
		case cvdoc.SectionPublications:
			for _, p := range doc.Publications {
				add(Field{ItemID: ptr(p.ID), Section: "publications", Pointer: "/summary", Text: p.Summary, Max: 1000, Context: p.Name})
			}
		default:
			id, ok := k.CustomID()
			if !ok {
				continue
			}
			for _, s := range doc.CustomSections {
				if s.ID != id {
					continue
				}
				for _, it := range s.Items {
					section := string(cvdoc.CustomSectionKey(s.ID))
					ctx := s.Title + ": " + it.Title
					add(Field{ItemID: ptr(it.ID), Section: section, Pointer: "/description", Text: it.Description, Max: cvdoc.MaxSummary, Context: ctx})
					bullets(it.ID, section, ctx, it.Highlights)
				}
			}
		}
	}
	return out
}

func ptr(id uuid.UUID) *uuid.UUID { return &id }

func orNow(end string) string {
	if end == "" {
		return "now"
	}
	return end
}

// target is a writable text: where it lives in the document.
type target struct {
	text *string
	// list and index address a bullet point (text points into list).
	list  *[]string
	index int
}

// locate finds a text field of the document by item id (nil: the personal details) and pointer.
func locate(doc *cvdoc.Document, itemID *uuid.UUID, pointer string) (target, bool) {
	if itemID == nil {
		b := &doc.Basics
		switch pointer {
		case "/headline":
			return target{text: &b.Headline}, true
		case "/summary":
			return target{text: &b.Summary}, true
		case "/email":
			return target{text: &b.Email}, true
		case "/phone":
			return target{text: &b.Phone}, true
		}
		return target{}, false
	}
	id := *itemID
	field := func(fields map[string]*string, highlights *[]string) (target, bool) {
		if t, ok := fields[pointer]; ok {
			return target{text: t}, true
		}
		rest, ok := strings.CutPrefix(pointer, "/highlights/")
		if !ok || highlights == nil {
			return target{}, false
		}
		i, err := strconv.Atoi(rest)
		if err != nil || i < 0 || i >= len(*highlights) || strconv.Itoa(i) != rest {
			return target{}, false
		}
		return target{text: &(*highlights)[i], list: highlights, index: i}, true
	}
	for i := range doc.Work {
		if w := &doc.Work[i]; w.ID == id {
			return field(map[string]*string{"/position": &w.Position, "/summary": &w.Summary}, &w.Highlights)
		}
	}
	for i := range doc.Education {
		if e := &doc.Education[i]; e.ID == id {
			return field(map[string]*string{"/area": &e.Area}, &e.Highlights)
		}
	}
	for i := range doc.Projects {
		if p := &doc.Projects[i]; p.ID == id {
			return field(map[string]*string{"/description": &p.Description}, &p.Highlights)
		}
	}
	for i := range doc.Volunteer {
		if v := &doc.Volunteer[i]; v.ID == id {
			return field(map[string]*string{"/summary": &v.Summary}, &v.Highlights)
		}
	}
	for i := range doc.Awards {
		if a := &doc.Awards[i]; a.ID == id {
			return field(map[string]*string{"/summary": &a.Summary}, nil)
		}
	}
	for i := range doc.Publications {
		if p := &doc.Publications[i]; p.ID == id {
			return field(map[string]*string{"/summary": &p.Summary}, nil)
		}
	}
	for i := range doc.CustomSections {
		s := &doc.CustomSections[i]
		for j := range s.Items {
			if it := &s.Items[j]; it.ID == id {
				return field(map[string]*string{"/description": &it.Description}, &it.Highlights)
			}
		}
	}
	return target{}, false
}

// Current returns a field's text now; false when the CV has no such field.
func Current(doc cvdoc.Document, itemID *uuid.UUID, pointer string) (string, bool) {
	t, ok := locate(&doc, itemID, pointer)
	if !ok {
		return "", false
	}
	return *t.text, true
}

// Set writes text into a field of the document; an empty text removes a bullet point.
func Set(doc *cvdoc.Document, itemID *uuid.UUID, pointer, text string) error {
	t, ok := locate(doc, itemID, pointer)
	if !ok {
		return ErrNoField
	}
	text = strings.TrimSpace(text)
	if text == "" && t.list != nil {
		*t.list = append((*t.list)[:t.index:t.index], (*t.list)[t.index+1:]...)
		return nil
	}
	*t.text = text
	return nil
}
