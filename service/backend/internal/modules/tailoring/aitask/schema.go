// Package aitask holds the tailoring module's three AI tasks: "tailoring.tailor" (the tailored CV
// and the match analysis in one structured answer), "tailoring.cover_letter" and
// "tailoring.interview_prep". It builds the
// requests (instructions, input, JSON Schema in the gateway's portable subset) and turns the
// answers into domain values; the honesty check (domain) decides what of them is kept.
package aitask

import (
	"encoding/json"
)

// schema helpers: every object closed, every property required, optional values nullable (the
// gateway's portable subset, ai.CheckSchema).

type node = map[string]any

func object(props [][2]any) node {
	properties := node{}
	required := make([]string, 0, len(props))
	for _, p := range props {
		name := p[0].(string)
		properties[name] = p[1]
		required = append(required, name)
	}
	return node{"type": "object", "properties": properties, "required": required, "additionalProperties": false}
}

func text(description string) node {
	n := node{"type": "string"}
	if description != "" {
		n["description"] = description
	}
	return n
}

func nullableText(description string) node {
	n := node{"type": []any{"string", "null"}}
	if description != "" {
		n["description"] = description
	}
	return n
}

func texts(description string) node {
	n := node{"type": "array", "items": node{"type": "string"}}
	if description != "" {
		n["description"] = description
	}
	return n
}

func array(items node, description string) node {
	return node{"type": "array", "items": items, "description": description}
}

func mustJSON(v any) json.RawMessage {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return data
}

const (
	copyExactly = "Copy exactly from the CV (empty string when absent)."
	rephrase    = "May be rephrased or translated (empty string when absent); no number, skill or fact the item does not state."
)

// TailorSchema is the JSON Schema of the "tailoring.tailor" answer. Only top-level headline and
// summary are nullable (null keeps the main CV's value); nested optional fields use "" so the
// schema stays well within Anthropic's 16-union-type structured-output limit.
var TailorSchema = mustJSON(object([][2]any{
	{"headline", nullableText("null keeps the CV's headline; only a translation into the target language otherwise.")},
	{"summary", nullableText("The rewritten summary, only facts from the CV; null keeps it.")},
	{"section_order", texts("Section keys in the order to show them (summary, work, education, skills, projects, certifications, languages, awards, publications, volunteer, interests, custom:<id>).")},
	{"hidden_sections", texts("Section keys to leave out.")},
	{"work", array(object([][2]any{
		{"id", text("The CV item's id.")},
		{"company", text(copyExactly)},
		{"position", text("Copy, or translate into the target language when it differs from the CV's.")},
		{"location", text(copyExactly)},
		{"employment_type", text(copyExactly)},
		{"start_date", text(copyExactly)},
		{"end_date", text(copyExactly)},
		{"url", text(copyExactly)},
		{"summary", text(rephrase)},
		{"highlights", texts("Bullet points: select, reorder, rephrase; never more than the item has.")},
		{"keywords", texts("Keywords the CV uses; never translated.")},
	}), "Jobs to show, in order. Leave out the ones that do not help.")},
	{"education", array(object([][2]any{
		{"id", text("The CV item's id.")},
		{"institution", text(copyExactly)},
		{"area", text("Copy, or translate into the target language when it differs from the CV's (empty string when absent).")},
		{"study_type", text(copyExactly)},
		{"start_date", text(copyExactly)},
		{"end_date", text(copyExactly)},
		{"score", text(copyExactly)},
		{"courses", texts("A selection of the CV's courses, copied exactly.")},
		{"highlights", texts("Bullet points: select, reorder, rephrase; never more than the item has.")},
	}), "Education to show, in order.")},
	{"skills", array(object([][2]any{
		{"id", text("The CV item's id.")},
		{"name", text(copyExactly)},
		{"level", text(copyExactly)},
		{"category", text(copyExactly)},
		{"keywords", texts("Keywords the CV uses; never translated.")},
	}), "Skill groups to show, in order.")},
	{"projects", array(object([][2]any{
		{"id", text("The CV item's id.")},
		{"name", text(copyExactly)},
		{"description", text(rephrase)},
		{"highlights", texts("Bullet points: select, reorder, rephrase; never more than the item has.")},
		{"keywords", texts("Keywords the CV uses; never translated.")},
		{"url", text(copyExactly)},
		{"start_date", text(copyExactly)},
		{"end_date", text(copyExactly)},
	}), "Projects to show, in order.")},
	{"certifications", array(object([][2]any{
		{"id", text("The CV item's id.")},
		{"name", text(copyExactly)},
		{"issuer", text(copyExactly)},
		{"date", text(copyExactly)},
		{"url", text(copyExactly)},
	}), "Certificates to show, in order.")},
	{"languages", array(object([][2]any{
		{"id", text("The CV item's id.")},
		{"language", text(copyExactly)},
		{"fluency", text(copyExactly)},
	}), "Spoken languages to show, in order.")},
	{"awards", array(object([][2]any{
		{"id", text("The CV item's id.")},
		{"title", text(copyExactly)},
		{"awarder", text(copyExactly)},
		{"date", text(copyExactly)},
		{"summary", text(rephrase)},
	}), "Awards to show, in order.")},
	{"publications", array(object([][2]any{
		{"id", text("The CV item's id.")},
		{"name", text(copyExactly)},
		{"publisher", text(copyExactly)},
		{"release_date", text(copyExactly)},
		{"url", text(copyExactly)},
		{"summary", text(rephrase)},
	}), "Publications to show, in order.")},
	{"volunteer", array(object([][2]any{
		{"id", text("The CV item's id.")},
		{"organization", text(copyExactly)},
		{"position", text("Copy, or translate into the target language when it differs from the CV's (empty string when absent).")},
		{"start_date", text(copyExactly)},
		{"end_date", text(copyExactly)},
		{"summary", text(rephrase)},
		{"highlights", texts("Bullet points: select, reorder, rephrase; never more than the item has.")},
	}), "Volunteer work to show, in order.")},
	{"interests", array(object([][2]any{
		{"id", text("The CV item's id.")},
		{"name", text(copyExactly)},
		{"keywords", texts("Keywords the CV uses.")},
	}), "Interests to show, in order.")},
	{"custom_sections", array(object([][2]any{
		{"id", text("The CV section's id.")},
		{"title", text(copyExactly)},
		{"items", array(object([][2]any{
			{"id", text("The CV item's id.")},
			{"title", text(copyExactly)},
			{"subtitle", text(copyExactly)},
			{"date", text(copyExactly)},
			{"description", text(rephrase)},
			{"highlights", texts("Bullet points: select, reorder, rephrase; never more than the item has.")},
		}), "Entries to show, in order.")},
	}), "The CV's own sections to show.")},
	{"match", object([][2]any{
		{"score", node{"type": "integer", "description": "0 to 100: how well the CV fits the listing."}},
		{"matched_keywords", texts("The listing's important keywords (technologies, tools, methods) the CV shows.")},
		{"missing_keywords", texts("The listing's important keywords the CV does not show: the gaps.")},
		{"requirement_coverage", array(object([][2]any{
			{"requirement", text("A requirement or nice-to-have of the listing, as it says it.")},
			{"covered", node{"type": "boolean"}},
			{"evidence_item_ids", texts("Ids of the CV items that show it.")},
		}), "Every requirement and nice-to-have of the listing.")},
		{"notes", texts("Up to five short observations for the candidate, in the target language.")},
	})},
}))

// CoverLetterSchema is the JSON Schema of the "tailoring.cover_letter" answer.
var CoverLetterSchema = mustJSON(object([][2]any{
	{"greeting", text("The salutation, e.g. \"Dear Hiring Team,\".")},
	{"paragraphs", texts("The letter's paragraphs, without greeting, closing or signature.")},
	{"closing", text("The complimentary close, e.g. \"Kind regards,\".")},
}))
