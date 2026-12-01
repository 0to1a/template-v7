package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"project/internal/gen/db"
	"project/internal/platform/dbtest"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

func newTestRepository(t *testing.T) (Repository, *pgxpool.Pool) {
	t.Helper()
	pool := dbtest.Pool(t)
	return NewRepository(db.New(pool)), pool
}

func softDelete(t *testing.T, pool *pgxpool.Pool, email string) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), "UPDATE users SET deleted_at = now() WHERE email = $1", email); err != nil {
		t.Fatalf("soft delete %s: %v", email, err)
	}
}

func TestRepository_GetActiveUserByEmail(t *testing.T) {
	repo, pool := newTestRepository(t)
	ctx := context.Background()

	got, err := repo.GetActiveUserByEmail(ctx, "ADMIN@Localhost")
	if err != nil {
		t.Fatalf("seeded admin: %v", err)
	}
	if got.PublicUUID != adminUUID || got.Email != "admin@localhost" {
		t.Fatalf("got %+v, want the seeded admin", got)
	}

	if _, err := repo.GetActiveUserByEmail(ctx, "nobody@example.com"); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("unknown email: err = %v, want ErrUserNotFound", err)
	}

	softDelete(t, pool, "admin@localhost")
	if _, err := repo.GetActiveUserByEmail(ctx, "admin@localhost"); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("soft-deleted user: err = %v, want ErrUserNotFound", err)
	}
}

func TestRepository_CreateUser(t *testing.T) {
	repo, _ := newTestRepository(t)
	ctx := context.Background()

	created, err := repo.CreateUser(ctx, "new@example.com")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if created.Email != "new@example.com" || created.PublicUUID == "" || created.PublicUUID == adminUUID {
		t.Fatalf("created = %+v, want new@example.com with its own public UUID", created)
	}

	found, err := repo.GetActiveUserByEmail(ctx, "new@example.com")
	if err != nil || found != created {
		t.Fatalf("lookup after create = %+v, %v; want %+v", found, err, created)
	}

	// users_email_active_key is on lower(email)
	if _, err := repo.CreateUser(ctx, "NEW@example.com"); err == nil {
		t.Fatal("duplicate email differing only in case: want unique violation, got nil")
	}
}

func TestRepository_RevokeRefreshToken(t *testing.T) {
	repo, pool := newTestRepository(t)
	ctx := context.Background()
	future := time.Now().Add(time.Hour)

	if err := repo.CreateRefreshToken(ctx, adminUUID, []byte("live"), future); err != nil {
		t.Fatalf("CreateRefreshToken: %v", err)
	}
	owner, err := repo.RevokeRefreshToken(ctx, []byte("live"))
	if err != nil || owner != adminUUID {
		t.Fatalf("first revoke = %q, %v; want %q", owner, err, adminUUID)
	}
	if _, err := repo.RevokeRefreshToken(ctx, []byte("live")); !errors.Is(err, ErrRefreshTokenNotFound) {
		t.Fatalf("second revoke: err = %v, want ErrRefreshTokenNotFound", err)
	}

	if err := repo.CreateRefreshToken(ctx, adminUUID, []byte("expired"), time.Now().Add(-time.Minute)); err != nil {
		t.Fatalf("CreateRefreshToken expired: %v", err)
	}
	if _, err := repo.RevokeRefreshToken(ctx, []byte("expired")); !errors.Is(err, ErrRefreshTokenNotFound) {
		t.Fatalf("expired token: err = %v, want ErrRefreshTokenNotFound", err)
	}

	if _, err := repo.RevokeRefreshToken(ctx, []byte("unknown")); !errors.Is(err, ErrRefreshTokenNotFound) {
		t.Fatalf("unknown token: err = %v, want ErrRefreshTokenNotFound", err)
	}

	if err := repo.CreateRefreshToken(ctx, adminUUID, []byte("orphaned"), future); err != nil {
		t.Fatalf("CreateRefreshToken orphaned: %v", err)
	}
	softDelete(t, pool, "admin@localhost")
	if _, err := repo.RevokeRefreshToken(ctx, []byte("orphaned")); !errors.Is(err, ErrRefreshTokenNotFound) {
		t.Fatalf("token of soft-deleted user: err = %v, want ErrRefreshTokenNotFound", err)
	}
}

func isRevoked(t *testing.T, pool *pgxpool.Pool, hash string) bool {
	t.Helper()
	var revoked bool
	if err := pool.QueryRow(t.Context(), "SELECT revoked_at IS NOT NULL FROM refresh_tokens WHERE token_hash = $1", []byte(hash)).Scan(&revoked); err != nil {
		t.Fatalf("token %s: %v", hash, err)
	}
	return revoked
}

func TestRepository_RevokeRefreshTokensIfReused(t *testing.T) {
	repo, pool := newTestRepository(t)
	ctx := context.Background()
	future := time.Now().Add(time.Hour)

	other, err := repo.CreateUser(ctx, "other@example.com")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	for _, tok := range []struct {
		owner string
		hash  string
	}{{adminUUID, "rotated"}, {adminUUID, "current"}, {other.PublicUUID, "other"}} {
		if err := repo.CreateRefreshToken(ctx, tok.owner, []byte(tok.hash), future); err != nil {
			t.Fatalf("CreateRefreshToken %s: %v", tok.hash, err)
		}
	}
	if _, err := repo.RevokeRefreshToken(ctx, []byte("rotated")); err != nil {
		t.Fatalf("rotate: %v", err)
	}

	// A token that was never revoked is not a replay
	if err := repo.RevokeRefreshTokensIfReused(ctx, []byte("current")); err != nil {
		t.Fatalf("RevokeRefreshTokensIfReused live token: %v", err)
	}
	if isRevoked(t, pool, "current") {
		t.Fatal("live token passed in: its session was revoked, want no-op")
	}

	if err := repo.RevokeRefreshTokensIfReused(ctx, []byte("rotated")); err != nil {
		t.Fatalf("RevokeRefreshTokensIfReused replay: %v", err)
	}
	if !isRevoked(t, pool, "current") {
		t.Fatal("replay: the user's other session is still live, want revoked")
	}
	if isRevoked(t, pool, "other") {
		t.Fatal("replay: another user's session was revoked, want untouched")
	}
}
