// Package domain holds the inbox module's plain types: a notification as the API shows it, and who
// the caller is. No SQL, no HTTP.
package domain

import (
	"context"
	"encoding/json"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/google/uuid"
)

// Notification is one entry of the owner's inbox: a stable type and its parameters (never text to
// show), the page it is about, and when it was made and read.
type Notification struct {
	ID        uuid.UUID
	Type      string
	Link      string
	Data      json.RawMessage
	CreatedAt time.Time
	ReadAt    *time.Time
}

// Page is one page of the inbox, newest first; Next is the id the next page starts before
// (uuid.Nil on the last page).
type Page struct {
	Items []Notification
	Next  uuid.UUID
}

// OwnerIDFrom returns the owner id of the request's identity; false when anonymous or when the
// identity is not an owner's (an id that is not a UUID). The inbox's user id is its string.
func OwnerIDFrom(ctx context.Context) (uuid.UUID, bool) {
	identity := auth.Current(ctx)
	if identity == nil {
		return uuid.Nil, false
	}
	id, err := uuid.Parse(identity.Id)
	return id, err == nil
}
