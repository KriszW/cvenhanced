package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/textsearch"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/paging"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Postgres is the Store on the app's pool (role app_runtime).
type Postgres struct {
	pool  *pgxpool.Pool
	audit *audit.Writer
}

// NewPostgres returns the production store.
func NewPostgres(pool *pgxpool.Pool, writer *audit.Writer) *Postgres {
	return &Postgres{pool: pool, audit: writer}
}

var _ Store = (*Postgres)(nil)

const answerColumns = `id, owner_id, question, question_key, answer, language, tags, origin, was_ai_draft, field_type,
	source_host, listing_id, times_used, last_used_at, created_at, updated_at, retired_at`

func scanAnswer(row pgx.Row) (domain.Answer, error) {
	var (
		a                   domain.Answer
		origin, fieldType   string
		lastUsed, retiredAt *time.Time
	)
	err := row.Scan(&a.ID, &a.OwnerID, &a.Question, &a.QuestionKey, &a.Answer, &a.Language, &a.Tags, &origin,
		&a.WasAIDraft, &fieldType, &a.SourceHost, &a.ListingID, &a.TimesUsed, &lastUsed, &a.CreatedAt, &a.UpdatedAt, &retiredAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Answer{}, ErrNotFound
	}
	if err != nil {
		return domain.Answer{}, fmt.Errorf("read answer: %w", err)
	}
	a.Origin, a.FieldType = domain.Origin(origin), domain.FieldType(fieldType)
	a.CreatedAt, a.UpdatedAt = a.CreatedAt.UTC(), a.UpdatedAt.UTC()
	a.LastUsedAt, a.RetiredAt = utc(lastUsed), utc(retiredAt)
	if a.Tags == nil {
		a.Tags = []string{}
	}
	return a, nil
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func scanAnswers(rows pgx.Rows) ([]domain.Answer, error) {
	defer rows.Close()
	out := []domain.Answer{}
	for rows.Next() {
		a, err := scanAnswer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read answers: %w", err)
	}
	return out, nil
}

// ActiveAnswers implements Store.
func (s *Postgres) ActiveAnswers(ctx context.Context, ownerID uuid.UUID) ([]domain.Answer, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+answerColumns+` FROM autofill.answer
		WHERE owner_id = $1 AND retired_at IS NULL ORDER BY created_at DESC, id DESC LIMIT $2`, ownerID, MaxPlanningAnswers)
	if err != nil {
		return nil, fmt.Errorf("read answers: %w", err)
	}
	return scanAnswers(rows)
}

// ListAnswers implements Store.
func (s *Postgres) ListAnswers(ctx context.Context, ownerID uuid.UUID, words []string, before *paging.Cursor, limit int) ([]domain.Answer, error) {
	where := []string{"owner_id = $1", "retired_at IS NULL"}
	args := []any{ownerID}
	arg := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	for _, w := range words {
		where = append(where, "search_text LIKE "+arg(textsearch.LikePattern(w))+` ESCAPE '\'`)
	}
	if before != nil {
		where = append(where, "(created_at, id) < ("+arg(before.Time)+"::timestamptz, "+arg(before.ID)+"::uuid)")
	}
	rows, err := s.pool.Query(ctx, `SELECT `+answerColumns+` FROM autofill.answer WHERE `+strings.Join(where, " AND ")+
		` ORDER BY created_at DESC, id DESC LIMIT `+arg(limit), args...)
	if err != nil {
		return nil, fmt.Errorf("list answers: %w", err)
	}
	return scanAnswers(rows)
}

// InTx implements Store.
func (s *Postgres) InTx(ctx context.Context, fn func(ctx context.Context, tx Tx) error) error {
	return database.InTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		return fn(ctx, pgTx{tx: tx, audit: s.audit})
	})
}

type pgTx struct {
	tx    pgx.Tx
	audit *audit.Writer
}

// PageHost is the host name of a page address ("" when it has none).
func PageHost(pageURL string) string {
	u, err := url.Parse(pageURL)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// SearchText is what the list's search looks in: the question and the answer, folded.
func SearchText(a domain.Answer) string {
	return textsearch.Fold(a.Question + " " + a.Answer)
}

func (t pgTx) InsertPlan(ctx context.Context, p domain.Plan) error {
	fills, err := json.Marshal(p.Fills)
	if err != nil {
		return fmt.Errorf("write plan: %w", err)
	}
	var file, letter []byte
	if p.File != nil {
		if file, err = json.Marshal(p.File); err != nil {
			return fmt.Errorf("write plan: %w", err)
		}
	}
	if p.CoverLetterFile != nil {
		if letter, err = json.Marshal(p.CoverLetterFile); err != nil {
			return fmt.Errorf("write plan: %w", err)
		}
	}
	_, err = t.tx.Exec(ctx, `INSERT INTO autofill.plan (id, owner_id, listing_id, page_url, page_host, page_title, language,
		field_count, fills, file, cover_letter_file, ai_status, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		p.ID, p.OwnerID, p.ListingID, p.PageURL, PageHost(p.PageURL), p.PageTitle, p.Language, len(p.Fills), fills, file,
		letter, string(p.AIStatus), p.CreatedAt)
	if err != nil {
		return fmt.Errorf("insert plan: %w", err)
	}
	return nil
}

func (t pgTx) MarkAnswersUsed(ctx context.Context, ownerID uuid.UUID, ids []uuid.UUID, at time.Time) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := t.tx.Exec(ctx, `UPDATE autofill.answer SET times_used = times_used + 1, last_used_at = $3
		WHERE owner_id = $1 AND id = ANY($2::uuid[])`, ownerID, ids, at)
	if err != nil {
		return fmt.Errorf("mark answers used: %w", err)
	}
	return nil
}

func (t pgTx) AnswerForUpdate(ctx context.Context, ownerID, id uuid.UUID) (domain.Answer, error) {
	return scanAnswer(t.tx.QueryRow(ctx, `SELECT `+answerColumns+` FROM autofill.answer WHERE id = $1 AND owner_id = $2 FOR UPDATE`,
		id, ownerID))
}

func (t pgTx) ActiveAnswerByKeyForUpdate(ctx context.Context, ownerID uuid.UUID, key string) (domain.Answer, error) {
	return scanAnswer(t.tx.QueryRow(ctx, `SELECT `+answerColumns+` FROM autofill.answer
		WHERE owner_id = $1 AND question_key = $2 AND retired_at IS NULL FOR UPDATE`, ownerID, key))
}

func orEmpty(tags []string) []string {
	if tags == nil {
		return []string{}
	}
	return tags
}

func (t pgTx) InsertAnswer(ctx context.Context, a domain.Answer) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO autofill.answer (id, owner_id, question, question_key, answer, language, tags, origin,
		was_ai_draft, field_type, source_host, listing_id, times_used, last_used_at, search_text, created_at, updated_at, retired_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)`,
		a.ID, a.OwnerID, a.Question, a.QuestionKey, a.Answer, a.Language, orEmpty(a.Tags), string(a.Origin), a.WasAIDraft,
		string(a.FieldType), a.SourceHost, a.ListingID, a.TimesUsed, a.LastUsedAt, SearchText(a), a.CreatedAt, a.UpdatedAt,
		a.RetiredAt)
	if database.IsUniqueViolation(err) {
		return ErrDuplicate
	}
	if err != nil {
		return fmt.Errorf("insert answer: %w", err)
	}
	return nil
}

func (t pgTx) UpdateAnswer(ctx context.Context, a domain.Answer) error {
	_, err := t.tx.Exec(ctx, `UPDATE autofill.answer SET question = $3, question_key = $4, answer = $5, language = $6,
		tags = $7, origin = $8, was_ai_draft = $9, field_type = $10, source_host = $11, listing_id = $12, search_text = $13,
		updated_at = $14, retired_at = $15 WHERE id = $1 AND owner_id = $2`,
		a.ID, a.OwnerID, a.Question, a.QuestionKey, a.Answer, a.Language, orEmpty(a.Tags), string(a.Origin), a.WasAIDraft,
		string(a.FieldType), a.SourceHost, a.ListingID, SearchText(a), a.UpdatedAt, a.RetiredAt)
	if database.IsUniqueViolation(err) {
		return ErrDuplicate
	}
	if err != nil {
		return fmt.Errorf("update answer: %w", err)
	}
	return nil
}

func (t pgTx) Audit(ctx context.Context, entry audit.Entry) error {
	return t.audit.Record(ctx, t.tx, entry)
}
