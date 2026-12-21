package queue

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// WithAdvisoryLock runs fn while holding a PostgreSQL session-level advisory
// lock named name. The lock is acquired on a dedicated pooled connection and
// released before the connection returns to the pool, so it survives across
// statements inside fn and is automatically released by PostgreSQL if the
// connection drops.
//
// acquired is false (and err is nil) when another session already holds the
// lock; fn is not called in that case. Use it for global (multi-instance)
// mutual exclusion around periodic sweeps and other singleton maintenance.
func WithAdvisoryLock(
	ctx context.Context,
	pool *pgxpool.Pool,
	name string,
	fn func(ctx context.Context) error,
) (acquired bool, err error) {
	if pool == nil {
		return false, ErrNilPool
	}
	if name == "" {
		return false, errors.New("queue: empty advisory lock name")
	}
	if fn == nil {
		return false, errors.New("queue: nil advisory lock callback")
	}

	conn, err := pool.Acquire(ctx)
	if err != nil {
		return false, fmt.Errorf("queue: acquire connection for advisory lock %q: %w", name, err)
	}
	defer conn.Release()

	var locked bool
	if err := conn.QueryRow(ctx,
		"SELECT pg_try_advisory_lock(hashtextextended($1, 0))", name,
	).Scan(&locked); err != nil {
		return false, fmt.Errorf("queue: try advisory lock %q: %w", name, err)
	}
	if !locked {
		return false, nil
	}

	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var unlocked bool
		if unlockErr := conn.QueryRow(unlockCtx,
			"SELECT pg_advisory_unlock(hashtextextended($1, 0))", name,
		).Scan(&unlocked); unlockErr != nil {
			err = errors.Join(err, fmt.Errorf("queue: unlock advisory lock %q: %w", name, unlockErr))
		}
	}()

	err = fn(ctx)
	return true, err
}
