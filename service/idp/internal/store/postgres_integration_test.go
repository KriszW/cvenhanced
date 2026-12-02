//go:build integration

package store_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/idp/internal/password"
	"github.com/KriszW/cvenhanced/service/idp/internal/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func openTestStore(t *testing.T) (*store.PostgresStore, string) {
	t.Helper()
	baseURL := os.Getenv("TEST_DATABASE_URL")
	if baseURL == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	adminPool, err := pgxpool.New(ctx, baseURL)
	if err != nil {
		t.Fatalf("connect test postgres: %v", err)
	}
	dbName := "idp_test_" + uuid.NewString()[:8]
	if _, err := adminPool.Exec(ctx, "CREATE DATABASE "+dbName); err != nil {
		adminPool.Close()
		t.Fatalf("create db: %v", err)
	}
	t.Cleanup(func() {
		_, _ = adminPool.Exec(context.Background(), "DROP DATABASE IF EXISTS "+dbName+" WITH (FORCE)")
		adminPool.Close()
	})
	cfg := adminPool.Config().ConnConfig.Copy()
	cfg.Database = dbName
	dsn := fmt.Sprintf("postgres://%s:%s@%s:%d/%s?sslmode=disable",
		cfg.User, cfg.Password, cfg.Host, cfg.Port, dbName)

	st, cleanup, err := store.MigrateAndOpen(ctx, dsn)
	if err != nil {
		t.Fatalf("MigrateAndOpen: %v", err)
	}
	t.Cleanup(cleanup)
	return st, dsn
}

func TestPostgresConcurrencyAndSecurityInvariants(t *testing.T) {
	st, dsn := openTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()

	// Concurrent EnsureSigningKey converges on one active key.
	var wg sync.WaitGroup
	kids := make(chan string, 4)
	for range 4 {
		wg.Go(func() {
			k, err := st.EnsureSigningKey(ctx, now)
			if err != nil {
				t.Errorf("EnsureSigningKey: %v", err)
				return
			}
			kids <- k.Kid
		})
	}
	wg.Wait()
	close(kids)
	var firstKid string
	for kid := range kids {
		if firstKid == "" {
			firstKid = kid
		} else if kid != firstKid {
			t.Fatalf("signing key diverged: %q vs %q", firstKid, kid)
		}
	}

	// Register client.
	if err := st.UpsertClient(ctx, store.Client{
		ClientID:         "cvenhanced",
		ClientSecretHash: store.HashToken("secret-1"),
		RedirectURIs:     []string{"http://localhost:8480/api/auth/callback"},
	}, now); err != nil {
		t.Fatalf("UpsertClient: %v", err)
	}

	// Concurrent CreateInitialAdmin succeeds exactly once.
	hash, err := password.Hash("StrongPass123!")
	if err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 3)
	for i := range 3 {
		wg.Go(func() {
			_, createErr := st.CreateInitialAdmin(ctx, store.User{
				ID: uuid.Must(uuid.NewV7()), Username: fmt.Sprintf("admin%d", i),
				DisplayName: "Admin", PasswordHash: hash,
				Groups: []string{"cvenhanced-member"}, Roles: []string{"owner"},
				IsAdmin: true, CreatedAt: now, UpdatedAt: now,
			})
			errs <- createErr
		})
	}
	wg.Wait()
	close(errs)
	var successes, already int
	for e := range errs {
		switch {
		case e == nil:
			successes++
		case errors.Is(e, store.ErrAdminExists):
			already++
		default:
			t.Fatalf("unexpected error: %v", e)
		}
	}
	if successes != 1 || already != 2 {
		t.Fatalf("concurrent initial admin: successes=%d already=%d", successes, already)
	}

	users, err := st.ListUsers(ctx)
	if err != nil || len(users) != 1 {
		t.Fatalf("ListUsers = (%d, %v)", len(users), err)
	}
	admin := users[0]

	// Auth code replay revokes associated refresh tokens.
	rt1 := store.RefreshToken{
		ID: uuid.Must(uuid.NewV7()), FamilyID: uuid.Must(uuid.NewV7()),
		TokenHash: store.HashToken("rt-1"), ClientID: "cvenhanced", UserID: admin.ID,
		Scope: "openid profile", CreatedAt: now, ExpiresAt: now.Add(time.Hour),
	}
	if err := st.CreateRefreshToken(ctx, rt1); err != nil {
		t.Fatal(err)
	}
	codeHash := store.HashToken("code-1")
	if err := st.CreateAuthCode(ctx, store.AuthCode{
		CodeHash: codeHash, ClientID: "cvenhanced", UserID: admin.ID,
		RedirectURI: "http://localhost:8480/api/auth/callback", Scope: "openid profile",
		CodeChallenge: "challenge", CodeChallengeMethod: "S256",
		CreatedAt: now, ExpiresAt: now.Add(time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ConsumeAuthCode(ctx, codeHash, now); err != nil {
		t.Fatalf("first ConsumeAuthCode: %v", err)
	}
	if _, err := st.ConsumeAuthCode(ctx, codeHash, now); !errors.Is(err, store.ErrCodeUsed) {
		t.Fatalf("second ConsumeAuthCode = %v, want ErrCodeUsed", err)
	}
	// rt-1 was revoked by replay detection.
	if _, _, err := st.RotateRefreshToken(ctx, store.HashToken("rt-1"), store.HashToken("rt-2"), uuid.Must(uuid.NewV7()), now.Add(time.Hour), now); !errors.Is(err, store.ErrTokenReused) {
		t.Fatalf("RotateRefreshToken after code replay = %v, want ErrTokenReused", err)
	}

	// Normal refresh rotation and family revocation on replay.
	rtA := store.RefreshToken{
		ID: uuid.Must(uuid.NewV7()), FamilyID: uuid.Must(uuid.NewV7()),
		TokenHash: store.HashToken("rt-A"), ClientID: "cvenhanced", UserID: admin.ID,
		Scope: "openid profile", CreatedAt: now, ExpiresAt: now.Add(time.Hour),
	}
	if err := st.CreateRefreshToken(ctx, rtA); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.RotateRefreshToken(ctx, store.HashToken("rt-A"), store.HashToken("rt-B"), uuid.Must(uuid.NewV7()), now.Add(time.Hour), now); err != nil {
		t.Fatalf("RotateRefreshToken rt-A -> rt-B: %v", err)
	}
	// Replaying rt-A detects theft and revokes rt-B as well.
	if _, _, err := st.RotateRefreshToken(ctx, store.HashToken("rt-A"), store.HashToken("rt-C"), uuid.Must(uuid.NewV7()), now.Add(time.Hour), now); !errors.Is(err, store.ErrTokenReused) {
		t.Fatalf("replay rt-A = %v, want ErrTokenReused", err)
	}
	if _, _, err := st.RotateRefreshToken(ctx, store.HashToken("rt-B"), store.HashToken("rt-D"), uuid.Must(uuid.NewV7()), now.Add(time.Hour), now); !errors.Is(err, store.ErrTokenReused) {
		t.Fatalf("rt-B should be revoked after family compromise, got %v", err)
	}

	// Schema isolation: unrelated non-idp role cannot read idp.users or idp.signing_keys.
	rawPool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer rawPool.Close()
	if _, err := rawPool.Exec(ctx, "CREATE ROLE unprivileged_app NOLOGIN; GRANT unprivileged_app TO CURRENT_USER;"); err != nil {
		t.Fatal(err)
	}
	conn, err := rawPool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, "SET ROLE unprivileged_app"); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, "SELECT id FROM idp.users"); err == nil {
		t.Fatal("unprivileged role was able to read idp.users")
	}
	if _, err := conn.Exec(ctx, "SELECT kid FROM idp.signing_keys"); err == nil {
		t.Fatal("unprivileged role was able to read idp.signing_keys")
	}
}
