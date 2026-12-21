package database

import (
	"context"
	"net"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// A database that is waking up or recovering refuses or drops new connections for a few
// seconds. Retrying the dial lets a request that arrives in that window succeed instead of
// failing on the first attempt. Only connection setup is retried, never a statement, so
// nothing can run twice.
const (
	DialAttempts = 4
	DialDelay    = time.Second
	DialTimeout  = 3 * time.Second
)

// retryDial wraps dial so each attempt is bounded by timeout and a failed attempt is retried
// after delay, up to attempts tries. It stops early when ctx ends.
func retryDial(dial pgconn.DialFunc, attempts int, delay, timeout time.Duration) pgconn.DialFunc {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		var err error
		for i := 1; i <= attempts; i++ {
			actx, cancel := context.WithTimeout(ctx, timeout)
			var conn net.Conn
			conn, err = dial(actx, network, addr)
			cancel()
			if err == nil {
				return conn, nil
			}
			if i == attempts || ctx.Err() != nil {
				break
			}
			select {
			case <-ctx.Done():
				return nil, err
			case <-time.After(delay):
			}
		}
		return nil, err
	}
}
