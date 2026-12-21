package database

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestWaitReadyRetriesUntilUp(t *testing.T) {
	calls := 0
	ping := func(context.Context) error {
		calls++
		if calls < 3 {
			return errors.New("connection refused")
		}
		return nil
	}
	if err := WaitReady(context.Background(), ping, 5, time.Millisecond); err != nil {
		t.Fatalf("want nil, got %v", err)
	}
	if calls != 3 {
		t.Fatalf("want 3 calls, got %d", calls)
	}
}

func TestWaitReadyGivesUp(t *testing.T) {
	calls := 0
	ping := func(context.Context) error { calls++; return errors.New("connection refused") }
	if err := WaitReady(context.Background(), ping, 3, time.Millisecond); err == nil {
		t.Fatal("want error")
	}
	if calls != 3 {
		t.Fatalf("want 3 calls, got %d", calls)
	}
}

func TestWaitReadyStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ping := func(context.Context) error { return errors.New("down") }
	if err := WaitReady(ctx, ping, 5, time.Hour); err == nil {
		t.Fatal("want error")
	}
}
