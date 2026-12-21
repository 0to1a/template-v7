package database

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

func TestRetryDialRecovers(t *testing.T) {
	calls := 0
	dial := func(context.Context, string, string) (net.Conn, error) {
		calls++
		if calls < 3 {
			return nil, errors.New("connection refused")
		}
		c, _ := net.Pipe()
		return c, nil
	}
	conn, err := retryDial(dial, 4, time.Millisecond, time.Second)(context.Background(), "tcp", "x")
	if err != nil || conn == nil {
		t.Fatalf("want conn, got %v", err)
	}
	conn.Close()
	if calls != 3 {
		t.Fatalf("want 3 calls, got %d", calls)
	}
}

func TestRetryDialGivesUp(t *testing.T) {
	calls := 0
	dial := func(context.Context, string, string) (net.Conn, error) {
		calls++
		return nil, errors.New("connection refused")
	}
	if _, err := retryDial(dial, 3, time.Millisecond, time.Second)(context.Background(), "tcp", "x"); err == nil {
		t.Fatal("want error")
	}
	if calls != 3 {
		t.Fatalf("want 3 calls, got %d", calls)
	}
}

func TestRetryDialBoundsEachAttempt(t *testing.T) {
	calls := 0
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		calls++
		<-ctx.Done() // a dropped packet: hangs until the attempt timeout
		return nil, ctx.Err()
	}
	start := time.Now()
	if _, err := retryDial(dial, 2, time.Millisecond, 20*time.Millisecond)(context.Background(), "tcp", "x"); err == nil {
		t.Fatal("want error")
	}
	if calls != 2 || time.Since(start) > time.Second {
		t.Fatalf("calls=%d elapsed=%s", calls, time.Since(start))
	}
}

func TestRetryDialStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	calls := 0
	dial := func(context.Context, string, string) (net.Conn, error) {
		calls++
		return nil, errors.New("connection refused")
	}
	if _, err := retryDial(dial, 5, time.Hour, time.Second)(ctx, "tcp", "x"); err == nil {
		t.Fatal("want error")
	}
	if calls != 1 {
		t.Fatalf("want 1 call, got %d", calls)
	}
}
