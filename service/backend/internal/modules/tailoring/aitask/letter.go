package aitask

import (
	"encoding/json"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
)

// CoverLetterInstructions is the system prompt of "tailoring.cover_letter".
const CoverLetterInstructions = `You write a cover letter for a job application from the candidate's tailored CV.

Rules (software checks the letter and removes every sentence that breaks them):
1. Use only facts the CV states. Never add a number, percentage, amount, duration or year the CV does not state; never claim an employer, title, degree, skill, tool or experience the CV does not show.
2. Do not mention skills the listing asks for that the CV does not show.
3. Write in the requested language, tone and length: "short" is about 150 words in two or three paragraphs, "medium" about 300 words in three to five paragraphs.
4. Return the greeting (e.g. "Dear Hiring Team,"), the paragraphs and the closing (e.g. "Kind regards,"). Do not write the candidate's name, contact details or the date: they are added separately.`

// CoverLetterInput is what a letter is written from.
type CoverLetterInput struct {
	Tailored cvdoc.Document
	Listing  contracts.JobListing
	Language string
	Tone     domain.Tone
	Length   domain.Length
}

// CoverLetterRequest builds the "tailoring.cover_letter" request.
func CoverLetterRequest(in CoverLetterInput) ai.Request {
	description := in.Listing.DescriptionText
	if r := []rune(description); len(r) > maxListingText/2 {
		description = string(r[:maxListingText/2])
	}
	cv := in.Tailored
	cv.Basics.PhotoID = nil
	cv.Basics.Email, cv.Basics.Phone, cv.Basics.Location = "", "", cvdoc.Location{}
	payload := map[string]any{
		"language": in.Language,
		"tone":     in.Tone,
		"length":   in.Length,
		"cv":       cv,
		"listing": map[string]any{
			"title": in.Listing.Title, "company": in.Listing.Company, "requirements": in.Listing.Requirements,
			"responsibilities": in.Listing.Responsibilities, "description": description,
		},
	}
	data, _ := json.Marshal(payload) // maps, strings and the CV document always encode
	return ai.Request{Task: TaskCoverLetter, System: CoverLetterInstructions, Input: string(data), Schema: CoverLetterSchema}
}

// CoverLetterOutput is the "tailoring.cover_letter" answer.
type CoverLetterOutput struct {
	Greeting   string   `json:"greeting"`
	Paragraphs []string `json:"paragraphs"`
	Closing    string   `json:"closing"`
}
