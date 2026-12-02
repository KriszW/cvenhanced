// Package learnanswers is the command behind POST /api/v1/autofill/answers/learn: the extension's
// "Save answers" sends the questions of a form and the answers the owner kept or edited. Each is
// saved by its question key: a new question is added (origin learned), a known one gets the new
// answer. Sensitive questions are dropped and never stored (D-17), and so are questions the
// profile or the CV answer anyway and empty answers; the answer counts each. Audited as
// autofill.answers.learn with the counts only.
package learnanswers

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/apimap"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/google/uuid"
)

// Item is one question of the form with the owner's answer.
type Item struct {
	Question   string
	Answer     string
	FieldType  domain.FieldType
	WasAIDraft bool
}

// Input is the command's input.
type Input struct {
	OwnerID   uuid.UUID
	PageURL   string
	ListingID *uuid.UUID
	Language  string
	Items     []Item
}

// Result counts what happened to the items.
type Result struct {
	Created          int `json:"created"`
	Updated          int `json:"updated"`
	Unchanged        int `json:"unchanged"`
	DroppedSensitive int `json:"dropped_sensitive"`
	DroppedProfile   int `json:"dropped_profile"`
	DroppedEmpty     int `json:"dropped_empty"`
}

// Handler answers learnAnswers.
type Handler struct {
	command cqrs.Handler[Input, Result]
}

// Deps are what the command needs.
type Deps struct {
	Store   store.Store
	Jobs    contracts.Jobs
	Clock   func() time.Time
	NewID   func() uuid.UUID
	Metrics metrics.Metrics
}

// New returns the handler.
func New(d Deps) *Handler {
	return &Handler{command: cqrs.Command("autofill.learn_answers", func(ctx context.Context, in Input) (Result, error) {
		if in.ListingID != nil {
			if _, err := d.Jobs.Listing(ctx, in.OwnerID, *in.ListingID); err != nil {
				return Result{}, err
			}
		}
		res, err := learn(ctx, d, in)
		if errors.Is(err, store.ErrDuplicate) {
			// Another request saved one of the questions meanwhile: once more, it is known now.
			res, err = learn(ctx, d, in)
		}
		if err != nil {
			return Result{}, err
		}
		d.Metrics.Learned(ctx, map[string]int{"created": res.Created, "updated": res.Updated, "unchanged": res.Unchanged,
			string(domain.LearnDropSensitive): res.DroppedSensitive, string(domain.LearnDropProfile): res.DroppedProfile,
			string(domain.LearnDropEmpty): res.DroppedEmpty})
		return res, nil
	})}
}

func learn(ctx context.Context, d Deps, in Input) (Result, error) {
	var res Result
	host := store.PageHost(in.PageURL)
	err := d.Store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		res = Result{}
		now := domain.Now(d.Clock)
		for _, item := range in.Items {
			question, answer := strings.TrimSpace(item.Question), strings.TrimSpace(item.Answer)
			switch domain.LearnDecision(question, answer, item.FieldType) {
			case domain.LearnDropSensitive:
				res.DroppedSensitive++
				continue
			case domain.LearnDropProfile:
				res.DroppedProfile++
				continue
			case domain.LearnDropEmpty:
				res.DroppedEmpty++
				continue
			}
			if len([]rune(answer)) > domain.MaxAnswerChars {
				answer = string([]rune(answer)[:domain.MaxAnswerChars])
			}
			key := domain.QuestionKey(question)
			existing, err := tx.ActiveAnswerByKeyForUpdate(ctx, in.OwnerID, key)
			switch {
			case err == nil:
				if existing.Answer == answer && existing.WasAIDraft == item.WasAIDraft {
					res.Unchanged++
					continue
				}
				existing.Answer, existing.WasAIDraft, existing.FieldType = answer, item.WasAIDraft, item.FieldType
				existing.SourceHost, existing.ListingID, existing.UpdatedAt = host, in.ListingID, now
				if in.Language != "" {
					existing.Language = in.Language
				}
				if err := tx.UpdateAnswer(ctx, existing); err != nil {
					return err
				}
				res.Updated++
			case errors.Is(err, store.ErrNotFound):
				a := domain.Answer{ID: d.NewID(), OwnerID: in.OwnerID, Question: question, QuestionKey: key, Answer: answer,
					Language: in.Language, Tags: []string{}, Origin: domain.OriginLearned, WasAIDraft: item.WasAIDraft,
					FieldType: item.FieldType, SourceHost: host, ListingID: in.ListingID, CreatedAt: now, UpdatedAt: now}
				if err := tx.InsertAnswer(ctx, a); err != nil {
					return err
				}
				res.Created++
			default:
				return err
			}
		}
		targetID := ""
		if in.ListingID != nil {
			targetID = in.ListingID.String()
		}
		return tx.Audit(ctx, audit.Entry{Action: store.ActionAnswersLearn, TargetType: store.TargetAnswer, TargetID: targetID,
			After: struct {
				Result
				PageHost string `json:"page_host"`
				Items    int    `json:"items"`
			}{res, host, len(in.Items)}})
	})
	return res, err
}

// Handle implements the learnAnswers operation.
func (h *Handler) Handle(ctx context.Context, req api.LearnAnswersRequestObject) (api.LearnAnswersResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	if req.Body == nil {
		return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Reason: "is required"})
	}
	b := req.Body
	in := Input{OwnerID: ownerID, PageURL: b.PageUrl, ListingID: b.ListingId}
	if b.Language != nil {
		in.Language = *b.Language
	}
	for _, it := range b.Items {
		in.Items = append(in.Items, Item{Question: it.Question, Answer: it.Answer, FieldType: domain.FieldType(it.FieldType),
			WasAIDraft: it.WasAiDraft})
	}
	res, err := h.command(ctx, in)
	if err != nil {
		return nil, err
	}
	return api.LearnAnswers200JSONResponse{Created: apimap.Count(res.Created), Updated: apimap.Count(res.Updated),
		Unchanged: apimap.Count(res.Unchanged), DroppedSensitive: apimap.Count(res.DroppedSensitive),
		DroppedProfile: apimap.Count(res.DroppedProfile), DroppedEmpty: apimap.Count(res.DroppedEmpty)}, nil
}
