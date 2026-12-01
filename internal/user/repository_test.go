package user

import (
	"context"
	"errors"
	"testing"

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

func softDeleteAdmin(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), "UPDATE users SET deleted_at = now() WHERE public_uuid = $1", testPublicUUID); err != nil {
		t.Fatalf("soft delete: %v", err)
	}
}

func TestRepository_GetProfileByPublicUUID(t *testing.T) {
	repo, pool := newTestRepository(t)
	ctx := context.Background()

	got, err := repo.GetProfileByPublicUUID(ctx, testPublicUUID)
	if err != nil {
		t.Fatalf("seeded admin: %v", err)
	}
	if got != (Profile{Email: "admin@localhost", DisplayName: ""}) {
		t.Fatalf("got %+v, want the seeded admin with an empty display name", got)
	}

	for _, id := range []string{unknownPublicUUID, "not-a-uuid"} {
		if _, err := repo.GetProfileByPublicUUID(ctx, id); !errors.Is(err, ErrUserNotFound) {
			t.Fatalf("%q: err = %v, want ErrUserNotFound", id, err)
		}
	}

	softDeleteAdmin(t, pool)
	if _, err := repo.GetProfileByPublicUUID(ctx, testPublicUUID); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("soft-deleted user: err = %v, want ErrUserNotFound", err)
	}
}

func TestRepository_UpdateDisplayName(t *testing.T) {
	repo, pool := newTestRepository(t)
	ctx := context.Background()

	updated, err := repo.UpdateDisplayName(ctx, testPublicUUID, "Alvin")
	if err != nil {
		t.Fatalf("UpdateDisplayName: %v", err)
	}
	want := Profile{Email: "admin@localhost", DisplayName: "Alvin"}
	if updated != want {
		t.Fatalf("returned %+v, want %+v", updated, want)
	}
	if stored, err := repo.GetProfileByPublicUUID(ctx, testPublicUUID); err != nil || stored != want {
		t.Fatalf("stored %+v, %v; want %+v", stored, err, want)
	}

	for _, id := range []string{unknownPublicUUID, "not-a-uuid"} {
		if _, err := repo.UpdateDisplayName(ctx, id, "x"); !errors.Is(err, ErrUserNotFound) {
			t.Fatalf("%q: err = %v, want ErrUserNotFound", id, err)
		}
	}

	softDeleteAdmin(t, pool)
	if _, err := repo.UpdateDisplayName(ctx, testPublicUUID, "Ghost"); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("soft-deleted user: err = %v, want ErrUserNotFound", err)
	}
}
