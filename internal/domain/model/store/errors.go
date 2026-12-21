package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
)

var (
	// ErrInvalidInput marks a caller-supplied value the store rejected.
	ErrInvalidInput = errors.New("model/store: invalid input")
	// ErrNotFound marks a missing row inside the caller's scope.
	ErrNotFound = errors.New("model/store: not found")
	// ErrConflict marks a unique-key collision.
	ErrConflict = errors.New("model/store: conflict")
	// ErrScopeRequired marks an operation without a verified user scope.
	ErrScopeRequired = errors.New("model/store: user scope is required")
)

func checkContext(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	return ctx.Err()
}

func mapDBError(op string, err error) error {
	if err == nil {
		return nil
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return fmt.Errorf("%w: %s: %v", ErrConflict, op, err)
	}
	return fmt.Errorf("model/store: %s: %w", op, err)
}
