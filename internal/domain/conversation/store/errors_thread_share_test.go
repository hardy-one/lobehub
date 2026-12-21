package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestConflictSentinelsThreadAndTopicShare(t *testing.T) {
	cases := []struct {
		constraint string
		want       error
	}{
		{"threads_pkey", ErrThreadIDConflict},
		{"threads_client_id_user_id_unique", ErrThreadClientIDConflict},
		{"topic_shares_pkey", ErrTopicShareIDConflict},
		{"topic_shares_topic_id_unique", ErrTopicShareTopicConflict},
	}
	for _, tc := range cases {
		sentinels := conflictSentinels(tc.constraint)
		if len(sentinels) < 2 {
			t.Fatalf("conflictSentinels(%q) = %v, want ErrConflict + sentinel", tc.constraint, sentinels)
		}
		foundConflict := false
		foundSpecific := false
		for _, sentinel := range sentinels {
			if sentinel == ErrConflict {
				foundConflict = true
			}
			if sentinel == tc.want {
				foundSpecific = true
			}
		}
		if !foundConflict || !foundSpecific {
			t.Fatalf("conflictSentinels(%q) = %v, want ErrConflict and %v", tc.constraint, sentinels, tc.want)
		}

		err := mapDBError("test op", context.Background(), &pgconn.PgError{
			Code:           "23505",
			ConstraintName: tc.constraint,
		})
		if !errors.Is(err, ErrConflict) || !errors.Is(err, tc.want) {
			t.Fatalf("mapDBError(%q) = %v", tc.constraint, err)
		}
		var typed *Error
		if !errors.As(err, &typed) || typed.Kind != ErrorKindConflict ||
			typed.Constraint != tc.constraint {
			t.Fatalf("typed error for %q = %#v", tc.constraint, typed)
		}
		if strings.Contains(err.Error(), "23505") || strings.Contains(err.Error(), "SELECT") {
			t.Fatalf("error leaked detail: %v", err)
		}
	}

	reference := mapDBError("test op", context.Background(), &pgconn.PgError{Code: "23503"})
	if !errors.Is(reference, ErrReferenceViolation) {
		t.Fatalf("FK error = %v, want ErrReferenceViolation", reference)
	}
	invalid := mapDBError("test op", context.Background(), &pgconn.PgError{Code: "22P02"})
	if !errors.Is(invalid, ErrInvalidInput) {
		t.Fatalf("invalid input error = %v, want ErrInvalidInput", invalid)
	}
}
