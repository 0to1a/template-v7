package database_test

import (
	"context"
	"io/fs"
	"testing"

	dbfs "project/db"
	"project/internal/platform/database"
	"project/internal/platform/dbtest"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

// The server migrates on every start, so a restart must be a no-op: no error,
// and the seed row is not inserted twice
func TestMigrate_RerunIsNoOp(t *testing.T) {
	pool := dbtest.Pool(t) // already migrated once
	migrations, err := fs.Sub(dbfs.Migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(context.Background(), pool, migrations); err != nil {
		t.Fatalf("second Migrate: %v", err)
	}

	var admins int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM users WHERE email = 'admin@localhost'").Scan(&admins); err != nil {
		t.Fatal(err)
	}
	if admins != 1 {
		t.Fatalf("admin rows = %d, want 1", admins)
	}
}
