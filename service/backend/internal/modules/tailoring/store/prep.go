package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/paging"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const prepColumns = `id, tailoring_id, owner_id, version, status, focus, question_count, language, content, honesty_report,
	owner_notes, error_code, attempts, next_attempt_at, lease_until, created_at, updated_at, completed_at`

func scanPrep(row pgx.Row) (domain.InterviewPrep, error) {
	var p domain.InterviewPrep
	var status string
	var focus, content, honesty, notes []byte
	var errorCode *string
	err := row.Scan(&p.ID, &p.TailoringID, &p.OwnerID, &p.Version, &status, &focus, &p.Count, &p.Language, &content, &honesty,
		&notes, &errorCode, &p.Attempts, &p.NextAttemptAt, &p.LeaseUntil, &p.CreatedAt, &p.UpdatedAt, &p.CompletedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.InterviewPrep{}, ErrNotFound
	}
	if err != nil {
		return domain.InterviewPrep{}, fmt.Errorf("read interview preparation: %w", err)
	}
	p.Status = domain.Status(status)
	if errorCode != nil {
		p.ErrorCode = *errorCode
	}
	if err := json.Unmarshal(focus, &p.Focus); err != nil {
		return domain.InterviewPrep{}, fmt.Errorf("decode focus: %w", err)
	}
	if err := decodeOptional(content, &p.Content); err != nil {
		return domain.InterviewPrep{}, err
	}
	if err := decodeOptional(honesty, &p.Honesty); err != nil {
		return domain.InterviewPrep{}, err
	}
	if err := json.Unmarshal(notes, &p.Notes); err != nil {
		return domain.InterviewPrep{}, fmt.Errorf("decode owner notes: %w", err)
	}
	NormalisePrep(&p)
	utc(&p.NextAttemptAt, &p.CreatedAt, &p.UpdatedAt)
	p.LeaseUntil, p.CompletedAt = utcPtr(p.LeaseUntil), utcPtr(p.CompletedAt)
	return p, nil
}

// NormalisePrep gives a stored preparation empty lists and maps instead of nil ones (rows written
// by an older release read the same).
func NormalisePrep(p *domain.InterviewPrep) {
	if p.Focus == nil {
		p.Focus = []domain.QuestionCategory{}
	}
	if p.Notes.Questions == nil {
		p.Notes.Questions = map[uuid.UUID]domain.QuestionNotes{}
	}
	if p.Notes.Checklist == nil {
		p.Notes.Checklist = []bool{}
	}
	if c := p.Content; c != nil {
		if c.Questions == nil {
			c.Questions = []domain.Question{}
		}
		for i := range c.Questions {
			if c.Questions[i].TalkingPoints == nil {
				c.Questions[i].TalkingPoints = []domain.TalkingPoint{}
			}
		}
		if c.QuestionsToAsk == nil {
			c.QuestionsToAsk = []string{}
		}
		if c.Checklist == nil {
			c.Checklist = []string{}
		}
	}
	if h := p.Honesty; h != nil && h.Dropped == nil {
		h.Dropped = []domain.PrepFinding{}
	}
}

func prepArgs(p domain.InterviewPrep) ([]any, error) {
	focus := p.Focus
	if focus == nil {
		focus = []domain.QuestionCategory{}
	}
	focusJSON, err := json.Marshal(focus)
	if err != nil {
		return nil, err
	}
	content, err := encodeOptional(p.Content, p.Content == nil)
	if err != nil {
		return nil, err
	}
	honesty, err := encodeOptional(p.Honesty, p.Honesty == nil)
	if err != nil {
		return nil, err
	}
	notes := p.Notes
	if notes.Questions == nil {
		notes.Questions = map[uuid.UUID]domain.QuestionNotes{}
	}
	if notes.Checklist == nil {
		notes.Checklist = []bool{}
	}
	notesJSON, err := json.Marshal(notes)
	if err != nil {
		return nil, err
	}
	return []any{p.ID, p.TailoringID, p.OwnerID, p.Version, string(p.Status), focusJSON, p.Count, p.Language, content, honesty,
		notesJSON, nullString(p.ErrorCode), p.Attempts, p.NextAttemptAt, p.LeaseUntil, p.CreatedAt, p.UpdatedAt, p.CompletedAt}, nil
}

// LatestPrep implements Store.
func (s *Postgres) LatestPrep(ctx context.Context, ownerID, tailoringID uuid.UUID) (domain.InterviewPrep, error) {
	return scanPrep(s.pool.QueryRow(ctx, `SELECT `+prepColumns+` FROM tailoring.interview_prep
		WHERE tailoring_id = $1 AND owner_id = $2 ORDER BY version DESC LIMIT 1`, tailoringID, ownerID))
}

// PrepVersion implements Store.
func (s *Postgres) PrepVersion(ctx context.Context, ownerID, tailoringID uuid.UUID, version int) (domain.InterviewPrep, error) {
	return scanPrep(s.pool.QueryRow(ctx, `SELECT `+prepColumns+` FROM tailoring.interview_prep
		WHERE tailoring_id = $1 AND owner_id = $2 AND version = $3`, tailoringID, ownerID, version))
}

// LatestReadyPrep implements Store.
func (s *Postgres) LatestReadyPrep(ctx context.Context, ownerID, tailoringID uuid.UUID) (domain.InterviewPrep, error) {
	return scanPrep(s.pool.QueryRow(ctx, `SELECT `+prepColumns+` FROM tailoring.interview_prep
		WHERE tailoring_id = $1 AND owner_id = $2 AND status = 'ready' ORDER BY version DESC LIMIT 1`, tailoringID, ownerID))
}

// ListPrepVersions implements Store. It reads what the list shows, not the content.
func (s *Postgres) ListPrepVersions(ctx context.Context, ownerID, tailoringID uuid.UUID, before *paging.Cursor, limit int) ([]domain.PrepVersion, error) {
	sql := `SELECT id, version, status, COALESCE(jsonb_array_length(content->'questions'), 0), created_at, completed_at
		FROM tailoring.interview_prep WHERE tailoring_id = $1 AND owner_id = $2`
	args := []any{tailoringID, ownerID}
	if before != nil {
		args = append(args, before.Time, before.ID)
		sql += fmt.Sprintf(` AND (created_at, id) < ($%d, $%d)`, len(args)-1, len(args))
	}
	args = append(args, limit)
	sql += fmt.Sprintf(` ORDER BY created_at DESC, id DESC LIMIT $%d`, len(args))
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("list interview preparations: %w", err)
	}
	defer rows.Close()
	var out []domain.PrepVersion
	for rows.Next() {
		var v domain.PrepVersion
		var status string
		if err := rows.Scan(&v.ID, &v.Version, &status, &v.QuestionCount, &v.CreatedAt, &v.CompletedAt); err != nil {
			return nil, fmt.Errorf("list interview preparations: %w", err)
		}
		v.Status = domain.Status(status)
		v.CreatedAt, v.CompletedAt = v.CreatedAt.UTC(), utcPtr(v.CompletedAt)
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list interview preparations: %w", err)
	}
	return out, nil
}

// ClaimPreps implements Store.
func (s *Postgres) ClaimPreps(ctx context.Context, now, leaseUntil time.Time, limit int) ([]domain.InterviewPrep, error) {
	var out []domain.InterviewPrep
	err := database.InTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `WITH due AS (
				SELECT id FROM tailoring.interview_prep
				WHERE (status = 'pending' AND next_attempt_at <= $1) OR (status = 'running' AND lease_until < $1)
				ORDER BY next_attempt_at, id LIMIT $3 FOR UPDATE SKIP LOCKED)
			UPDATE tailoring.interview_prep p SET status = 'running', attempts = p.attempts + 1, lease_until = $2, updated_at = $1
			FROM due WHERE p.id = due.id
			RETURNING `+prefixed("p.", prepColumns), now, leaseUntil, limit)
		if err != nil {
			return fmt.Errorf("claim interview preparations: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			p, err := scanPrep(rows)
			if err != nil {
				return err
			}
			out = append(out, p)
		}
		return rows.Err()
	})
	return out, err
}

func (t pgTx) LatestPrepForUpdate(ctx context.Context, tailoringID uuid.UUID) (domain.InterviewPrep, error) {
	return scanPrep(t.tx.QueryRow(ctx, `SELECT `+prepColumns+` FROM tailoring.interview_prep
		WHERE tailoring_id = $1 ORDER BY version DESC LIMIT 1 FOR UPDATE`, tailoringID))
}

func (t pgTx) PrepForUpdate(ctx context.Context, ownerID, tailoringID, id uuid.UUID) (domain.InterviewPrep, error) {
	if ownerID == uuid.Nil && tailoringID == uuid.Nil {
		return scanPrep(t.tx.QueryRow(ctx, `SELECT `+prepColumns+` FROM tailoring.interview_prep WHERE id = $1 FOR UPDATE`, id))
	}
	return scanPrep(t.tx.QueryRow(ctx, `SELECT `+prepColumns+` FROM tailoring.interview_prep
		WHERE id = $1 AND tailoring_id = $2 AND owner_id = $3 FOR UPDATE`, id, tailoringID, ownerID))
}

func (t pgTx) PrepWithQuestionForUpdate(ctx context.Context, ownerID, tailoringID, questionID uuid.UUID) (domain.InterviewPrep, error) {
	probe, err := json.Marshal([]map[string]string{{"id": questionID.String()}})
	if err != nil {
		return domain.InterviewPrep{}, err
	}
	return scanPrep(t.tx.QueryRow(ctx, `SELECT `+prepColumns+` FROM tailoring.interview_prep
		WHERE tailoring_id = $1 AND owner_id = $2 AND content->'questions' @> $3::jsonb
		ORDER BY version DESC LIMIT 1 FOR UPDATE`, tailoringID, ownerID, string(probe)))
}

func (t pgTx) InsertPrep(ctx context.Context, p domain.InterviewPrep) error {
	args, err := prepArgs(p)
	if err != nil {
		return err
	}
	_, err = t.tx.Exec(ctx, `INSERT INTO tailoring.interview_prep (`+prepColumns+`) VALUES
		($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)`, args...)
	if err != nil {
		return fmt.Errorf("insert interview preparation: %w", err)
	}
	return nil
}

func (t pgTx) UpdatePrep(ctx context.Context, p domain.InterviewPrep) error {
	args, err := prepArgs(p)
	if err != nil {
		return err
	}
	_, err = t.tx.Exec(ctx, `UPDATE tailoring.interview_prep SET status = $5, focus = $6, question_count = $7, language = $8,
		content = $9, honesty_report = $10, owner_notes = $11, error_code = $12, attempts = $13, next_attempt_at = $14,
		lease_until = $15, updated_at = $17, completed_at = $18
		WHERE id = $1 AND tailoring_id = $2 AND owner_id = $3 AND version = $4 AND created_at = $16`, args...)
	if err != nil {
		return fmt.Errorf("update interview preparation: %w", err)
	}
	return nil
}
