package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestMapDBErrorClassification(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		code       string
		constraint string
		kind       ErrorKind
		sentinels  []error
	}{
		{
			name:       "slug unique",
			code:       "23505",
			constraint: "workspaces_slug_idx",
			kind:       ErrorKindConflict,
			sentinels:  []error{ErrConflict, ErrSlugConflict},
		},
		{
			name:       "workspace id unique",
			code:       "23505",
			constraint: "workspaces_pkey",
			kind:       ErrorKindConflict,
			sentinels:  []error{ErrConflict, ErrWorkspaceIDConflict},
		},
		{
			name:       "active owner unique",
			code:       "23505",
			constraint: "workspace_members_unique_active_owner_idx",
			kind:       ErrorKindConflict,
			sentinels:  []error{ErrConflict, ErrActiveOwnerConflict},
		},
		{
			name:       "member primary key",
			code:       "23505",
			constraint: "workspace_members_workspace_id_user_id_pk",
			kind:       ErrorKindConflict,
			sentinels:  []error{ErrConflict, ErrMemberConflict},
		},
		{
			name:       "team identifier unique",
			code:       "23505",
			constraint: "workspace_teams_workspace_identifier_unique",
			kind:       ErrorKindConflict,
			sentinels:  []error{ErrConflict, ErrTeamIdentifierConflict},
		},
		{
			name:       "team primary key",
			code:       "23505",
			constraint: "workspace_teams_pkey",
			kind:       ErrorKindConflict,
			sentinels:  []error{ErrConflict, ErrTeamIDConflict},
		},
		{
			name:       "team id workspace unique",
			code:       "23505",
			constraint: "workspace_teams_id_workspace_unique",
			kind:       ErrorKindConflict,
			sentinels:  []error{ErrConflict, ErrTeamIDConflict},
		},
		{
			name:       "team member unique",
			code:       "23505",
			constraint: "workspace_team_members_team_user_unique",
			kind:       ErrorKindConflict,
			sentinels:  []error{ErrConflict, ErrTeamMemberConflict},
		},
		{
			name:       "invitation primary key",
			code:       "23505",
			constraint: "workspace_invitations_pkey",
			kind:       ErrorKindConflict,
			sentinels:  []error{ErrConflict, ErrInvitationIDConflict},
		},
		{
			name:       "invitation token unique",
			code:       "23505",
			constraint: "workspace_invitations_token_unique",
			kind:       ErrorKindConflict,
			sentinels:  []error{ErrConflict, ErrInvitationTokenConflict},
		},
		{
			name:       "user settings primary key",
			code:       "23505",
			constraint: "workspace_user_settings_pkey",
			kind:       ErrorKindConflict,
			sentinels:  []error{ErrConflict, ErrUserSettingsIDConflict},
		},
		{
			name:       "user settings unique pair",
			code:       "23505",
			constraint: "workspace_user_settings_workspace_id_user_id_unique",
			kind:       ErrorKindConflict,
			sentinels:  []error{ErrConflict, ErrUserSettingsConflict},
		},
		{
			name:       "other unique",
			code:       "23505",
			constraint: "other_unique_idx",
			kind:       ErrorKindConflict,
			sentinels:  []error{ErrConflict},
		},
		{
			name:      "foreign key",
			code:      "23503",
			kind:      ErrorKindReference,
			sentinels: []error{ErrReferenceViolation},
		},
		{
			name:      "not null",
			code:      "23502",
			kind:      ErrorKindInvalidInput,
			sentinels: []error{ErrInvalidInput},
		},
		{
			name:      "value too long",
			code:      "22001",
			kind:      ErrorKindInvalidInput,
			sentinels: []error{ErrInvalidInput},
		},
		{
			name:      "check",
			code:      "23514",
			kind:      ErrorKindInvalidInput,
			sentinels: []error{ErrInvalidInput},
		},
		{
			name:      "unclassified",
			code:      "40001",
			kind:      ErrorKindDatabase,
			sentinels: []error{ErrDatabase},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cause := &pgconn.PgError{
				Code:           tt.code,
				ConstraintName: tt.constraint,
				Message:        "duplicate key value violates unique constraint Key (slug)=(secret-slug) already exists.",
				Detail:         "Key (slug)=(secret-slug) already exists.",
			}
			err := mapDBError("write workspace", context.Background(), cause)
			var storeErr *Error
			if !errors.As(err, &storeErr) {
				t.Fatalf("error %T is not *Error", err)
			}
			if storeErr.Kind != tt.kind || storeErr.SQLState != tt.code || storeErr.Constraint != tt.constraint {
				t.Fatalf("classified error = %+v", storeErr)
			}
			if storeErr.Cause() != cause {
				t.Fatalf("Cause() did not return the driver error")
			}
			for _, sentinel := range tt.sentinels {
				if !errors.Is(err, sentinel) {
					t.Errorf("errors.Is(%v, %v) = false", err, sentinel)
				}
			}
			for _, leaked := range []string{"duplicate key", "secret-slug", "INSERT", "Key (slug)"} {
				if strings.Contains(err.Error(), leaked) {
					t.Errorf("error leaked %q: %q", leaked, err.Error())
				}
			}
		})
	}
}

func TestMapDBErrorContextPropagation(t *testing.T) {
	t.Parallel()

	err := mapDBError("read workspace", context.Background(), context.Canceled)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("context.Canceled error = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err = mapDBError("read workspace", ctx, errors.New("connection reset"))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled context error = %v", err)
	}
}
