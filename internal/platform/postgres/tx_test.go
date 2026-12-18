package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/hardy-one/lobehub-native/internal/platform/postgres"
)

func TestTxManagerCommitRollbackPanic(t *testing.T) {
	ctx := context.Background()
	resetFixtures(t)
	txm := postgres.NewTxManager(testPool)

	t.Run("commit persists rows", func(t *testing.T) {
		if postgres.InTx(ctx) {
			t.Fatal("InTx before WithTx = true, want false")
		}
		err := txm.WithTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			if !postgres.InTx(ctx) {
				return errors.New("InTx inside callback = false, want true")
			}
			ctxTx, ok := postgres.TxFromContext(ctx)
			if !ok || ctxTx != tx {
				return errors.New("TxFromContext did not return the active transaction")
			}
			return insertTxProbe(ctx, tx, "committed")
		})
		if err != nil {
			t.Fatalf("WithTx: %v", err)
		}
		if postgres.InTx(ctx) {
			t.Fatal("InTx after WithTx = true, want false")
		}
		if !txProbeExists(t, "committed") {
			t.Fatal("committed row missing after commit")
		}
	})

	t.Run("callback error rolls back and propagates", func(t *testing.T) {
		sentinel := errors.New("force rollback")
		err := txm.WithTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			if err := insertTxProbe(ctx, tx, "error_rollback"); err != nil {
				return err
			}
			return sentinel
		})
		if !errors.Is(err, sentinel) {
			t.Fatalf("WithTx error = %v, want %v", err, sentinel)
		}
		if txProbeExists(t, "error_rollback") {
			t.Fatal("error_rollback row persisted after rollback")
		}
	})

	t.Run("panic rolls back and re-panics original value", func(t *testing.T) {
		const panicValue = "tx-manager-panic"
		var recovered any
		func() {
			defer func() { recovered = recover() }()
			err := txm.WithTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
				if err := insertTxProbe(ctx, tx, "panic_rollback"); err != nil {
					return err
				}
				panic(panicValue)
			})
			if err != nil {
				t.Errorf("WithTx returned %v, want panic", err)
			}
		}()
		if recovered != panicValue {
			t.Fatalf("recovered = %#v, want %q", recovered, panicValue)
		}
		if txProbeExists(t, "panic_rollback") {
			t.Fatal("panic_rollback row persisted after panic rollback")
		}
	})

	t.Run("nil callback is rejected", func(t *testing.T) {
		if err := txm.WithTx(ctx, nil); !errors.Is(err, postgres.ErrNilTxFunc) {
			t.Fatalf("err = %v, want ErrNilTxFunc", err)
		}
	})
}

func TestTxManagerNestedSavepoints(t *testing.T) {
	ctx := context.Background()
	resetFixtures(t)
	txm := postgres.NewTxManager(testPool)

	t.Run("nested success releases savepoints", func(t *testing.T) {
		err := txm.WithTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			if err := insertTxProbe(ctx, tx, "nested_outer"); err != nil {
				return err
			}
			return txm.WithTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
				if err := insertTxProbe(ctx, tx, "nested_first"); err != nil {
					return err
				}
				return txm.WithTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
					return insertTxProbe(ctx, tx, "nested_second")
				})
			})
		})
		if err != nil {
			t.Fatalf("WithTx: %v", err)
		}
		for _, id := range []string{"nested_outer", "nested_first", "nested_second"} {
			if !txProbeExists(t, id) {
				t.Fatalf("%s row missing after nested commit", id)
			}
		}
	})

	t.Run("inner error rolls back only savepoint", func(t *testing.T) {
		innerErr := errors.New("inner callback failed")
		err := txm.WithTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			if err := insertTxProbe(ctx, tx, "outer_before_inner_error"); err != nil {
				return err
			}
			err := txm.WithTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
				if err := insertTxProbe(ctx, tx, "inner_error_row"); err != nil {
					return err
				}
				return innerErr
			})
			if !errors.Is(err, innerErr) {
				return fmt.Errorf("inner error = %v, want %v", err, innerErr)
			}
			return insertTxProbe(ctx, tx, "outer_after_inner_error")
		})
		if err != nil {
			t.Fatalf("WithTx: %v", err)
		}
		if !txProbeExists(t, "outer_before_inner_error") || !txProbeExists(t, "outer_after_inner_error") {
			t.Fatal("outer rows missing after inner error")
		}
		if txProbeExists(t, "inner_error_row") {
			t.Fatal("inner_error_row persisted after savepoint rollback")
		}
	})

	t.Run("inner SQL error recovers savepoint", func(t *testing.T) {
		err := txm.WithTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			if err := insertTxProbe(ctx, tx, "outer_before_sql_error"); err != nil {
				return err
			}
			innerErr := txm.WithTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
				if err := insertTxProbe(ctx, tx, "inner_duplicate"); err != nil {
					return err
				}
				// Duplicate primary key aborts the transaction until the
				// savepoint is rolled back.
				return insertTxProbe(ctx, tx, "inner_duplicate")
			})
			if innerErr == nil {
				return errors.New("duplicate insert unexpectedly succeeded")
			}
			return insertTxProbe(ctx, tx, "outer_after_sql_error")
		})
		if err != nil {
			t.Fatalf("WithTx: %v", err)
		}
		if !txProbeExists(t, "outer_before_sql_error") || !txProbeExists(t, "outer_after_sql_error") {
			t.Fatal("outer rows missing after inner SQL error")
		}
		if txProbeExists(t, "inner_duplicate") {
			t.Fatal("inner_duplicate persisted after savepoint rollback")
		}
	})

	t.Run("outer rollback discards released inner work", func(t *testing.T) {
		outerErr := errors.New("rollback outer")
		err := txm.WithTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			if err := insertTxProbe(ctx, tx, "outer_rollback_row"); err != nil {
				return err
			}
			if err := txm.WithTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
				return insertTxProbe(ctx, tx, "inner_released_row")
			}); err != nil {
				return err
			}
			return outerErr
		})
		if !errors.Is(err, outerErr) {
			t.Fatalf("WithTx error = %v, want %v", err, outerErr)
		}
		if txProbeExists(t, "outer_rollback_row") || txProbeExists(t, "inner_released_row") {
			t.Fatal("rows persisted after outer rollback")
		}
	})

	t.Run("inner panic rolls back savepoint and outer commits", func(t *testing.T) {
		const nestedPanic = "nested-panic"
		var recovered any
		err := txm.WithTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			if err := insertTxProbe(ctx, tx, "outer_before_inner_panic"); err != nil {
				return err
			}
			func() {
				defer func() { recovered = recover() }()
				if err := txm.WithTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
					if err := insertTxProbe(ctx, tx, "inner_panic_row"); err != nil {
						return err
					}
					panic(nestedPanic)
				}); err != nil {
					t.Errorf("inner WithTx returned %v, want panic", err)
				}
			}()
			if recovered != nestedPanic {
				return fmt.Errorf("recovered = %#v, want %q", recovered, nestedPanic)
			}
			return insertTxProbe(ctx, tx, "outer_after_inner_panic")
		})
		if err != nil {
			t.Fatalf("WithTx: %v", err)
		}
		if !txProbeExists(t, "outer_before_inner_panic") || !txProbeExists(t, "outer_after_inner_panic") {
			t.Fatal("outer rows missing after inner panic")
		}
		if txProbeExists(t, "inner_panic_row") {
			t.Fatal("inner_panic_row persisted after savepoint panic rollback")
		}
	})
}

func insertTxProbe(ctx context.Context, tx pgx.Tx, id string) error {
	_, err := tx.Exec(ctx, "INSERT INTO tx_probe (id) VALUES ($1)", id)
	return err
}

func txProbeExists(t *testing.T, id string) bool {
	t.Helper()
	var exists bool
	if err := testPool.QueryRow(context.Background(),
		"SELECT EXISTS (SELECT 1 FROM tx_probe WHERE id = $1)", id).Scan(&exists); err != nil {
		t.Fatalf("check tx_probe %q: %v", id, err)
	}
	return exists
}
