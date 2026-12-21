package database

import (
	"context"
	"fmt"
	"net"

	"github.com/jackc/pgx/v5/pgxpool"
)

// pgxpool connects lazily; startup never needs DB up
func Connect(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("database: parsing config: %w", err)
	}
	// Retry connection setup so a request during a database wake-up does not fail at once.
	base := cfg.ConnConfig.DialFunc
	if base == nil {
		base = (&net.Dialer{}).DialContext
	}
	cfg.ConnConfig.DialFunc = retryDial(base, DialAttempts, DialDelay, DialTimeout)
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("database: creating pool: %w", err)
	}
	return pool, nil
}
