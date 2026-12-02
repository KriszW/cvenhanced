package domain

import (
	"slices"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// customSections checks the custom sections: a section must be one of the main CV's (its title
// fixed), and its items are checked like any other section's.
func (c *checker) customSections(main, draft []cvdoc.CustomSection) []cvdoc.CustomSection {
	byID := make(map[uuid.UUID]*cvdoc.CustomSection, len(main))
	for i := range main {
		byID[main[i].ID] = &main[i]
	}
	out := make([]cvdoc.CustomSection, 0, len(draft))
	seen := map[uuid.UUID]bool{}
	for i := range draft {
		d := &draft[i]
		orig, ok := byID[d.ID]
		switch {
		case !ok:
			rule := RuleUnknownItem
			if other, known := c.sectionOf[d.ID]; known && other != customSectionsKey {
				rule = RuleWrongSection
			}
			c.find(Finding{Rule: rule, Section: customSectionsKey, ItemID: idPtr(d.ID), After: d.Title})
			if c.mode == modeReport {
				out = append(out, *d)
			}
			continue
		case seen[d.ID]:
			c.find(Finding{Rule: RuleDuplicateItem, Section: customSectionsKey, ItemID: idPtr(d.ID), After: d.Title})
			continue
		}
		seen[d.ID] = true
		key := string(cvdoc.CustomSectionKey(d.ID))
		section := cvdoc.CustomSection{ID: orig.ID, Title: orig.Title}
		if d.Title != orig.Title {
			c.find(Finding{Rule: RuleFixedField, Section: key, ItemID: idPtr(d.ID), Field: "title", Before: orig.Title, After: d.Title})
			if c.mode == modeReport {
				section.Title = d.Title
			}
		}
		section.Items = verifySection(c, customItemSpec(key), orig.Items, d.Items)
		out = append(out, section)
	}
	if c.mode == modeRevert {
		for _, s := range main {
			if !seen[s.ID] {
				c.change(Change{Kind: ChangeHidden, Section: string(cvdoc.CustomSectionKey(s.ID)), ItemID: idPtr(s.ID), Before: s.Title})
			}
		}
	}
	return out
}

// sectionChanges logs the sections the tailored CV hides or moves against the main CV.
func (c *checker) sectionChanges(main, out cvdoc.Document) {
	visible := func(d *cvdoc.Document) []cvdoc.SectionKey {
		var keys []cvdoc.SectionKey
		for _, k := range d.SectionOrder() {
			if !d.Hidden(k) {
				keys = append(keys, k)
			}
		}
		return keys
	}
	mainKeys, outKeys := visible(&main), visible(&out)
	for _, k := range mainKeys {
		if !slices.Contains(outKeys, k) && out.Hidden(k) {
			c.change(Change{Kind: ChangeHidden, Section: string(k), Field: "section"})
		}
	}
	pos := map[cvdoc.SectionKey]int{}
	for i, k := range mainKeys {
		pos[k] = i
	}
	var common []cvdoc.SectionKey
	var seq []int
	for _, k := range outKeys {
		if p, ok := pos[k]; ok {
			common = append(common, k)
			seq = append(seq, p)
		}
	}
	inOrder := longestIncreasing(seq)
	for i, k := range common {
		if !inOrder[i] {
			c.change(Change{Kind: ChangeReordered, Section: string(k), Field: "section"})
		}
	}
}

// UserEdits lists what the owner changed between two versions of a tailored CV, item by item,
// for the change log (kind user_edit).
func UserEdits(prev, next cvdoc.Document) []Change {
	var out []Change
	edit := func(section, field string, id *uuid.UUID, before, after string) {
		out = append(out, Change{Kind: ChangeUserEdit, Section: section, ItemID: id, Field: field, Before: before, After: after})
	}
	pb, nb := prev.Basics, next.Basics
	for _, f := range []struct{ name, before, after string }{
		{"name", pb.Name, nb.Name}, {"headline", pb.Headline, nb.Headline}, {"email", pb.Email, nb.Email},
		{"phone", pb.Phone, nb.Phone}, {"website", pb.Website, nb.Website}, {"summary", pb.Summary, nb.Summary},
		{"location", locationText(pb.Location), locationText(nb.Location)}, {"profiles", profilesText(pb.Profiles), profilesText(nb.Profiles)},
	} {
		if f.before != f.after {
			edit("basics", f.name, nil, f.before, f.after)
		}
	}
	out = append(out, sectionEdits(workSpec, prev.Work, next.Work)...)
	out = append(out, sectionEdits(educationSpec, prev.Education, next.Education)...)
	out = append(out, sectionEdits(skillSpec, prev.Skills, next.Skills)...)
	out = append(out, sectionEdits(projectSpec, prev.Projects, next.Projects)...)
	out = append(out, sectionEdits(certificationSpec, prev.Certifications, next.Certifications)...)
	out = append(out, sectionEdits(languageSpec, prev.Languages, next.Languages)...)
	out = append(out, sectionEdits(awardSpec, prev.Awards, next.Awards)...)
	out = append(out, sectionEdits(publicationSpec, prev.Publications, next.Publications)...)
	out = append(out, sectionEdits(volunteerSpec, prev.Volunteer, next.Volunteer)...)
	out = append(out, sectionEdits(interestSpec, prev.Interests, next.Interests)...)
	prevCustom := map[uuid.UUID]cvdoc.CustomSection{}
	for _, s := range prev.CustomSections {
		prevCustom[s.ID] = s
	}
	nextCustom := map[uuid.UUID]bool{}
	for _, s := range next.CustomSections {
		nextCustom[s.ID] = true
		key := string(cvdoc.CustomSectionKey(s.ID))
		p, ok := prevCustom[s.ID]
		if !ok {
			edit(key, "added", idPtr(s.ID), "", s.Title)
			continue
		}
		if p.Title != s.Title {
			edit(key, "title", idPtr(s.ID), p.Title, s.Title)
		}
		out = append(out, sectionEdits(customItemSpec(key), p.Items, s.Items)...)
	}
	for _, s := range prev.CustomSections {
		if !nextCustom[s.ID] {
			edit(string(cvdoc.CustomSectionKey(s.ID)), "removed", idPtr(s.ID), s.Title, "")
		}
	}
	pl, nl := prev.Layout, next.Layout
	if pl.TemplateID != nl.TemplateID || pl.Accent != nl.Accent || pl.PageSize != nl.PageSize || pl.FontScale != nl.FontScale ||
		pl.PhotoVisible != nl.PhotoVisible || pl.Language != nl.Language ||
		!slices.Equal(prev.SectionOrder(), next.SectionOrder()) || !slices.Equal(pl.HiddenSections, nl.HiddenSections) {
		edit("layout", "layout", nil, "", "")
	}
	return out
}

func sectionEdits[T any](spec sectionSpec[T], prev, next []T) []Change {
	var out []Change
	byID := map[uuid.UUID]*T{}
	var prevOrder []uuid.UUID
	for i := range prev {
		id := spec.id(&prev[i])
		byID[id] = &prev[i]
		prevOrder = append(prevOrder, id)
	}
	seen := map[uuid.UUID]bool{}
	var kept []uuid.UUID
	for i := range next {
		n := &next[i]
		id := spec.id(n)
		seen[id] = true
		p, ok := byID[id]
		if !ok {
			out = append(out, Change{Kind: ChangeUserEdit, Section: spec.key, ItemID: idPtr(id), Field: "added", After: spec.label(n)})
			continue
		}
		kept = append(kept, id)
		for _, f := range spec.fields {
			before, after := joinList(f.texts(p)), joinList(f.texts(n))
			if before != after {
				out = append(out, Change{Kind: ChangeUserEdit, Section: spec.key, ItemID: idPtr(id), Field: f.name, Before: before, After: after})
			}
		}
	}
	for i := range prev {
		if id := spec.id(&prev[i]); !seen[id] {
			out = append(out, Change{Kind: ChangeUserEdit, Section: spec.key, ItemID: idPtr(id), Field: "removed", Before: spec.label(&prev[i])})
		}
	}
	if len(movedItems(prevOrder, kept)) > 0 {
		out = append(out, Change{Kind: ChangeUserEdit, Section: spec.key, Field: "order"})
	}
	return out
}
