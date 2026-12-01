package health

import (
	"context"
	"testing"

	"project/internal/platform/dbtest"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

// TC-001-1: /health answers with zero dependencies — nil pool proves it never
// touches the database the check-database cron uses
func TestGetHealth_TC001_1(t *testing.T) {
	resp, err := NewService(nil).GetHealth(context.Background(), nil)
	if err != nil {
		t.Fatalf("GetHealth: %v", err)
	}
	if resp.Status != "ok" {
		t.Fatalf("status = %q, want %q", resp.Status, "ok")
	}
}

func TestCheckDatabase(t *testing.T) {
	pool := dbtest.Pool(t)
	if err := NewService(pool).CheckDatabase(context.Background()); err != nil {
		t.Fatalf("reachable database: %v", err)
	}

	pool.Close()
	if err := NewService(pool).CheckDatabase(context.Background()); err == nil {
		t.Fatal("closed pool: want error, got nil")
	}
}
