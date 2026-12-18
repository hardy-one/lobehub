package postgres

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	txCleanupTimeout = 5 * time.Second
	savepointPrefix  = "lobehub_sp_"
)

var (
	// ErrNilTxFunc is returned when WithTx is called without a callback.
	ErrNilTxFunc = errors.New("postgres: nil transaction callback")
	// ErrNilBeginner is returned when TxManager has no pool or beginner.
	ErrNilBeginner = errors.New("postgres: nil transaction beginner")
)

// Beginner is the subset of pgxpool.Pool used by TxManager. Both
// *pgxpool.Pool and *Pool satisfy it.
type Beginner interface {
	BeginTx(ctx context.Context, txOptions pgx.TxOptions) (pgx.Tx, error)
}

// TxManager runs callbacks inside PostgreSQL transactions.
//
// WithTx starts a transaction when ctx does not already carry one. Nested
// calls that reuse the ctx passed to the outer callback run inside PostgreSQL
// savepoints: a successful inner call releases its savepoint, an inner error
// rolls back to the savepoint (recovering the outer transaction from an
// aborted state) and returns the callback error, and a panic rolls back to the
// savepoint and re-panics with the original value. The outer callback decides
// whether to continue, commit or roll back.
type TxManager struct {
	db Beginner
}

// NewTxManager creates a transaction manager over db (a *pgxpool.Pool, a
// *Pool, or another Beginner).
func NewTxManager(db Beginner) *TxManager {
	return &TxManager{db: db}
}

type txState struct {
	tx    pgx.Tx
	level int
}

type txStateKey struct{}

// WithTx runs fn inside a transaction. The callback receives a context that
// carries the active transaction (see TxFromContext), so nested WithTx calls
// use savepoints instead of opening another transaction.
//
// Top-level behavior:
//   - fn returns nil -> tx.Commit; a commit error is returned.
//   - fn returns err -> tx.Rollback; the callback error is returned (joined
//     with a rollback error if rollback also fails).
//   - fn panics -> best-effort rollback, then the original panic value is
//     re-panicked.
//
// Nested calls must pass the callback context; passing a context that does not
// carry the outer transaction starts a separate top-level transaction.
func (m *TxManager) WithTx(ctx context.Context, fn func(ctx context.Context, tx pgx.Tx) error) (err error) {
	if fn == nil {
		return ErrNilTxFunc
	}
	if m == nil || m.db == nil {
		return ErrNilBeginner
	}
	if state, ok := txStateFromContext(ctx); ok {
		return withSavepoint(ctx, state, fn)
	}

	tx, err := m.db.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("postgres: begin transaction: %w", err)
	}

	txCtx := context.WithValue(ctx, txStateKey{}, &txState{tx: tx, level: 0})
	open := true
	defer func() {
		if r := recover(); r != nil {
			if open {
				// Preserve the original panic value; rollback is best-effort.
				_ = rollbackTx(ctx, tx)
			}
			panic(r)
		}
		if open && err != nil {
			if rbErr := rollbackTx(ctx, tx); rbErr != nil {
				err = errors.Join(err, rbErr)
			}
		}
	}()

	if err = fn(txCtx, tx); err != nil {
		return err
	}
	open = false
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("postgres: commit transaction: %w", err)
	}
	return nil
}

// TxFromContext returns the transaction carried by ctx, if any.
func TxFromContext(ctx context.Context) (pgx.Tx, bool) {
	state, ok := txStateFromContext(ctx)
	if !ok {
		return nil, false
	}
	return state.tx, true
}

// InTx reports whether ctx carries an active transaction managed by TxManager.
func InTx(ctx context.Context) bool {
	_, ok := TxFromContext(ctx)
	return ok
}

func txStateFromContext(ctx context.Context) (*txState, bool) {
	if ctx == nil {
		return nil, false
	}
	state, ok := ctx.Value(txStateKey{}).(*txState)
	if !ok || state == nil || state.tx == nil {
		return nil, false
	}
	return state, true
}

func withSavepoint(ctx context.Context, parent *txState, fn func(ctx context.Context, tx pgx.Tx) error) (err error) {
	level := parent.level + 1
	name := savepointPrefix + strconv.Itoa(level)
	if _, err := parent.tx.Exec(ctx, "SAVEPOINT "+name); err != nil {
		return fmt.Errorf("postgres: create savepoint %s: %w", name, err)
	}

	open := true
	defer func() {
		if r := recover(); r != nil {
			if open {
				_ = rollbackToSavepoint(ctx, parent.tx, name)
			}
			panic(r)
		}
		if open && err != nil {
			if rbErr := rollbackToSavepoint(ctx, parent.tx, name); rbErr != nil {
				err = errors.Join(err, rbErr)
			}
		}
	}()

	childCtx := context.WithValue(ctx, txStateKey{}, &txState{tx: parent.tx, level: level})
	if err = fn(childCtx, parent.tx); err != nil {
		return err
	}
	open = false
	if _, err = parent.tx.Exec(ctx, "RELEASE SAVEPOINT "+name); err != nil {
		return fmt.Errorf("postgres: release savepoint %s: %w", name, err)
	}
	return nil
}

func rollbackTx(ctx context.Context, tx pgx.Tx) error {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), txCleanupTimeout)
	defer cancel()
	if err := tx.Rollback(cleanupCtx); err != nil {
		return fmt.Errorf("postgres: rollback transaction: %w", err)
	}
	return nil
}

func rollbackToSavepoint(ctx context.Context, tx pgx.Tx, name string) error {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), txCleanupTimeout)
	defer cancel()
	if _, err := tx.Exec(cleanupCtx, "ROLLBACK TO SAVEPOINT "+name); err != nil {
		return fmt.Errorf("postgres: rollback to savepoint %s: %w", name, err)
	}
	if _, err := tx.Exec(cleanupCtx, "RELEASE SAVEPOINT "+name); err != nil {
		return fmt.Errorf("postgres: release savepoint %s: %w", name, err)
	}
	return nil
}
