package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/inbox/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Postgres is the Store on the app's pool (role app_runtime).
type Postgres struct {
	pool  *pgxpool.Pool
	inbox *notifications.Inbox
	audit *audit.Writer
}

// NewPostgres returns the production store.
func NewPostgres(pool *pgxpool.Pool, inbox *notifications.Inbox, writer *audit.Writer) *Postgres {
	return &Postgres{pool: pool, inbox: inbox, audit: writer}
}

var _ Store = (*Postgres)(nil)

// List implements Store: reminder and system notifications (never job alert notifications, which
// belong to /api/v1/alerts/inbox).
func (s *Postgres) List(ctx context.Context, ownerID uuid.UUID, before uuid.UUID, unreadOnly bool, limit int) (domain.Page, error) {
	return s.listFiltered(ctx, ownerID, before, unreadOnly, limit)
}

func (s *Postgres) listFiltered(ctx context.Context, ownerID uuid.UUID, before uuid.UUID, unreadOnly bool, limit int) (domain.Page, error) {
	cursor := pgtype.UUID{}
	if before != uuid.Nil {
		cursor = pgtype.UUID{Bytes: before, Valid: true}
	}
	query := `SELECT id, type, link, data, created_at, read_at FROM notification
		WHERE user_id = $1 AND type NOT LIKE 'alerts.%' AND ($2::uuid IS NULL OR id < $2::uuid)`
	if unreadOnly {
		query += ` AND read_at IS NULL`
	}
	query += ` ORDER BY id DESC LIMIT $3`
	rows, err := s.pool.Query(ctx, query, ownerID.String(), cursor, limit+1)
	if err != nil {
		return domain.Page{}, fmt.Errorf("list inbox notifications: %w", err)
	}
	defer rows.Close()
	page := domain.Page{Items: []domain.Notification{}}
	for rows.Next() {
		var (
			n    domain.Notification
			link pgtype.Text
			data []byte
		)
		if err := rows.Scan(&n.ID, &n.Type, &link, &data, &n.CreatedAt, &n.ReadAt); err != nil {
			return domain.Page{}, fmt.Errorf("list inbox notifications: %w", err)
		}
		n.Link, n.Data, n.CreatedAt = link.String, json.RawMessage(data), n.CreatedAt.UTC()
		if n.ReadAt != nil {
			readAt := n.ReadAt.UTC()
			n.ReadAt = &readAt
		}
		page.Items = append(page.Items, n)
	}
	if err := rows.Err(); err != nil {
		return domain.Page{}, fmt.Errorf("list inbox notifications: %w", err)
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		page.Next = page.Items[limit-1].ID
	}
	return page, nil
}

// UnreadCount implements Store.
func (s *Postgres) UnreadCount(ctx context.Context, ownerID uuid.UUID) (int64, error) {
	var count int64
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM notification WHERE user_id = $1 AND type NOT LIKE 'alerts.%' AND read_at IS NULL`,
		ownerID.String()).Scan(&count); err != nil {
		return 0, fmt.Errorf("count unread notifications: %w", err)
	}
	return count, nil
}

// InTx implements Store.
func (s *Postgres) InTx(ctx context.Context, fn func(ctx context.Context, tx Tx) error) error {
	return database.InTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		return fn(ctx, pgTx{tx: tx, inbox: s.inbox, audit: s.audit})
	})
}

type pgTx struct {
	tx    pgx.Tx
	inbox *notifications.Inbox
	audit *audit.Writer
}

func (t pgTx) MarkRead(ctx context.Context, ownerID, id uuid.UUID) (bool, error) {
	tag, err := t.tx.Exec(ctx, `UPDATE notification SET read_at = now()
		WHERE id = $1 AND user_id = $2 AND type NOT LIKE 'alerts.%' AND read_at IS NULL`,
		id, ownerID.String())
	if err != nil {
		return false, fmt.Errorf("mark notification read: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

func (t pgTx) Exists(ctx context.Context, ownerID, id uuid.UUID) (bool, error) {
	var found bool
	if err := t.tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM notification WHERE id = $1 AND user_id = $2 AND type NOT LIKE 'alerts.%')`,
		id, ownerID.String()).Scan(&found); err != nil {
		return false, fmt.Errorf("look up notification: %w", err)
	}
	return found, nil
}

func (t pgTx) MarkAllRead(ctx context.Context, ownerID uuid.UUID) (int64, error) {
	tag, err := t.tx.Exec(ctx, `UPDATE notification SET read_at = now()
		WHERE user_id = $1 AND type NOT LIKE 'alerts.%' AND read_at IS NULL`,
		ownerID.String())
	if err != nil {
		return 0, fmt.Errorf("mark all notifications read: %w", err)
	}
	return tag.RowsAffected(), nil
}

func (t pgTx) Audit(ctx context.Context, entry audit.Entry) error {
	return t.audit.Record(ctx, t.tx, entry)
}
