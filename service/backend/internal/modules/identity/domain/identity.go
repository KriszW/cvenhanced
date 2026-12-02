package domain

import (
	"context"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/permissions"
	"github.com/google/uuid"
)

// OwnerIdentity is the identity a request carries when it acts as the owner.
func OwnerIdentity(o Owner) *auth.TokenIdentity {
	return &auth.TokenIdentity{Id: o.ID.String(), UserName: "owner", Roles: []string{permissions.RoleOwner}}
}

// OwnerIDFrom returns the owner id of the request's identity; false when anonymous or when the
// identity is not the owner's (an id that is not a UUID).
func OwnerIDFrom(ctx context.Context) (uuid.UUID, bool) {
	identity := auth.Current(ctx)
	if identity == nil {
		return uuid.Nil, false
	}
	id, err := uuid.Parse(identity.Id)
	return id, err == nil
}
