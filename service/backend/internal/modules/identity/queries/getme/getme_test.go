package getme

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/store/storetest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

func TestGetMe(t *testing.T) {
	s := storetest.New()
	owner := domain.Owner{ID: uuid.Must(uuid.NewV7()), DisplayName: "Alex", Locale: domain.LocaleHU, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	_ = s.InTx(context.Background(), func(ctx context.Context, tx store.Tx) error {
		_, err := tx.InsertOwnerIfMissing(ctx, owner)
		return err
	})
	as := func(id string, method domain.AuthMethod) context.Context {
		ctx := context.Background()
		if id != "" {
			ctx = auth.NewContext(ctx, auth.AuthState{LoggedIn: true, Identity: &auth.TokenIdentity{Id: id}})
		}
		if method != "" {
			ctx = domain.WithAuthMethod(ctx, method)
		}
		return ctx
	}
	tests := []struct {
		name   string
		ctx    context.Context
		method api.MeAuthMethod
	}{
		{"owner mode", as(owner.ID.String(), domain.AuthOwnerMode), api.MeAuthMethodOwnerMode},
		{"token", as(owner.ID.String(), domain.AuthToken), api.MeAuthMethodToken},
		{"anonymous", as("", ""), ""},
		{"signed in by the base, not by the identity module", as(owner.ID.String(), ""), ""},
		{"another identity", as(uuid.Must(uuid.NewV7()).String(), domain.AuthToken), ""},
		{"an identity that is no owner id", as("keycloak-user", domain.AuthToken), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := New(s).Handle(tt.ctx, api.GetMeRequestObject{})
			if tt.method == "" {
				var apiErr *apierrors.Error
				if !errors.As(err, &apiErr) || apiErr.Entry != apierrors.LoginRequired {
					t.Fatalf("got %v %v", res, err)
				}
				return
			}
			me, ok := res.(api.GetMe200JSONResponse)
			if err != nil || !ok || me.Id != owner.ID || me.DisplayName != "Alex" || me.Locale != api.Hu || me.AuthMethod != tt.method {
				t.Errorf("got %+v %v", res, err)
			}
		})
	}
}
