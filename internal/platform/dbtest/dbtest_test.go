package dbtest_test

import (
	"testing"

	"project/internal/platform/dbtest"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

// Each Pool is its own migrated database: a write in one never shows in another
func TestPool_MigratedAndIsolated(t *testing.T) {
	first := dbtest.Pool(t)
	if _, err := first.Exec(t.Context(), "INSERT INTO users (email) VALUES ('first@example.com')"); err != nil {
		t.Fatalf("insert: %v", err)
	}

	var emails []string
	rows, err := dbtest.Pool(t).Query(t.Context(), "SELECT email FROM users ORDER BY id")
	if err != nil {
		t.Fatalf("select: %v", err)
	}
	for rows.Next() {
		var email string
		if err := rows.Scan(&email); err != nil {
			t.Fatalf("scan: %v", err)
		}
		emails = append(emails, email)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	if len(emails) != 1 || emails[0] != "admin@localhost" {
		t.Fatalf("second database users = %v, want only the migration seed admin@localhost", emails)
	}
}
