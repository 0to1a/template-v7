package database

import (
	"context"
	"fmt"
	"log"
	"time"
)

// Startup waits for the database instead of exiting at the first refused connection.
const (
	WaitAttempts = 10
	WaitDelay    = 1500 * time.Millisecond
)

// WaitReady retries ping until it succeeds, up to attempts tries with delay between them.
// A database that is waking up or recovering refuses connections for a few seconds; exiting
// there makes the platform count it as a crash.
func WaitReady(ctx context.Context, ping func(context.Context) error, attempts int, delay time.Duration) error {
	var err error
	for i := 1; i <= attempts; i++ {
		if err = ping(ctx); err == nil {
			return nil
		}
		if i == attempts {
			break
		}
		log.Printf("database: not ready (attempt %d/%d), retrying in %s", i, attempts, delay)
		select {
		case <-ctx.Done():
			return fmt.Errorf("database: waiting for readiness: %w", ctx.Err())
		case <-time.After(delay):
		}
	}
	return fmt.Errorf("database: not ready after %d attempts: %w", attempts, err)
}
