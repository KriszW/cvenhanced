// Package paging is the cursor paging every list of the API uses: `limit`
// (default 20, maximum 100) and `before` (the previous page's opaque `next_cursor`) in, `items`
// and `next_cursor` (null on the last page) out. Keyset paging, never OFFSET: a store fetches
// limit+1 rows ordered by (time DESC, id DESC) after the cursor, and Page cuts them.
package paging

import (
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Limits of every list (the Limit parameter of the contract).
const (
	DefaultLimit = 20
	MaxLimit     = 100
)

// version prefixes every cursor, so the format can change without misreading old cursors.
const version = "1"

// Cursor is the position after the last item of a page: its time and its id.
type Cursor struct {
	Time time.Time
	ID   uuid.UUID
}

// Encode returns the opaque form clients pass back as `before`.
func (c Cursor) Encode() string {
	raw := version + "|" + c.Time.UTC().Format(time.RFC3339Nano) + "|" + c.ID.String()
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

var errUnreadable = errors.New("unreadable cursor")

// Decode reads a cursor made by Encode.
func Decode(s string) (Cursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return Cursor{}, errUnreadable
	}
	parts := strings.Split(string(raw), "|")
	if len(parts) != 3 || parts[0] != version {
		return Cursor{}, errUnreadable
	}
	t, err := time.Parse(time.RFC3339Nano, parts[1])
	if err != nil {
		return Cursor{}, errUnreadable
	}
	id, err := uuid.Parse(parts[2])
	if err != nil {
		return Cursor{}, errUnreadable
	}
	return Cursor{Time: t, ID: id}, nil
}

// Request is a list request after its parameters were read.
type Request struct {
	Limit int
	// Before is nil for the first page.
	Before *Cursor
}

// Parse reads the limit and before parameters. An unreadable cursor is VALIDATION_FAILED on
// `before`; the limit's range is checked by the contract validator and clamped here.
func Parse(limit *int, before *string) (Request, error) {
	req := Request{Limit: DefaultLimit}
	if limit != nil {
		req.Limit = min(max(*limit, 1), MaxLimit)
	}
	if before != nil {
		c, err := Decode(*before)
		if err != nil {
			return Request{}, apierrors.Validation(apierrors.FieldError{Location: "query", Field: "before", Reason: err.Error()})
		}
		req.Before = &c
	}
	return req, nil
}

// Page cuts the limit+1 rows a store fetched into one page and the cursor of the next one (nil on
// the last page).
func Page[T any](rows []T, limit int, key func(T) Cursor) ([]T, *string) {
	if len(rows) <= limit {
		return rows, nil
	}
	items := rows[:limit]
	next := key(items[len(items)-1]).Encode()
	return items, &next
}
