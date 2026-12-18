package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/hardy-one/lobehub-native/internal/platform/postgres"
)

func TestWorkspaceWhereSQL(t *testing.T) {
	userA := "user_a"
	workspaceOne := "ws_1"
	blank := "   "
	teamScope := postgres.WorkspaceScope{UserID: userA, WorkspaceID: &workspaceOne}

	cases := []struct {
		name     string
		scope    postgres.WorkspaceScope
		cols     postgres.WorkspaceColumns
		wantSQL  string
		wantArgs []any
	}{
		{
			name:     "personal",
			scope:    postgres.WorkspaceScope{UserID: userA},
			wantSQL:  "(workspace_id IS NULL AND user_id = $1)",
			wantArgs: []any{userA},
		},
		{
			name:     "personal ignores visibility and applies is_deleted",
			scope:    postgres.WorkspaceScope{UserID: userA},
			cols:     postgres.WorkspaceColumns{Visibility: postgres.ColumnVisibility, IsDeleted: postgres.ColumnIsDeleted},
			wantSQL:  "(workspace_id IS NULL AND user_id = $1 AND is_deleted IS NOT TRUE)",
			wantArgs: []any{userA},
		},
		{
			name: "personal ignores public-agent tightening",
			scope: postgres.WorkspaceScope{
				UserID:                userA,
				CallerAgentVisibility: postgres.CallerAgentVisibilityPublic,
			},
			cols:     postgres.WorkspaceColumns{Visibility: postgres.ColumnVisibility, IsDeleted: postgres.ColumnIsDeleted},
			wantSQL:  "(workspace_id IS NULL AND user_id = $1 AND is_deleted IS NOT TRUE)",
			wantArgs: []any{userA},
		},
		{
			name:     "blank workspace is personal",
			scope:    postgres.WorkspaceScope{UserID: userA, WorkspaceID: &blank},
			wantSQL:  "(workspace_id IS NULL AND user_id = $1)",
			wantArgs: []any{userA},
		},
		{
			name:     "team",
			scope:    teamScope,
			wantSQL:  "(workspace_id = $1)",
			wantArgs: []any{workspaceOne},
		},
		{
			name:     "team with visibility",
			scope:    teamScope,
			cols:     postgres.WorkspaceColumns{Visibility: postgres.ColumnVisibility},
			wantSQL:  "(workspace_id = $1 AND (visibility IS NULL OR visibility = 'public' OR (visibility IN ('private', 'owner') AND user_id = $2)))",
			wantArgs: []any{workspaceOne, userA},
		},
		{
			name:     "team with visibility and is_deleted",
			scope:    teamScope,
			cols:     postgres.WorkspaceColumns{Visibility: postgres.ColumnVisibility, IsDeleted: postgres.ColumnIsDeleted},
			wantSQL:  "(workspace_id = $1 AND (visibility IS NULL OR visibility = 'public' OR (visibility IN ('private', 'owner') AND user_id = $2)) AND is_deleted IS NOT TRUE)",
			wantArgs: []any{workspaceOne, userA},
		},
		{
			name: "team public agent with visibility and is_deleted",
			scope: postgres.WorkspaceScope{
				UserID:                userA,
				WorkspaceID:           &workspaceOne,
				CallerAgentVisibility: postgres.CallerAgentVisibilityPublic,
			},
			cols:     postgres.WorkspaceColumns{Visibility: postgres.ColumnVisibility, IsDeleted: postgres.ColumnIsDeleted},
			wantSQL:  "(workspace_id = $1 AND (visibility IS NULL OR visibility = 'public') AND is_deleted IS NOT TRUE)",
			wantArgs: []any{workspaceOne},
		},
		{
			name:  "qualified columns",
			scope: teamScope,
			cols: postgres.WorkspaceColumns{
				WorkspaceID: "i.workspace_id",
				UserID:      "i.user_id",
				Visibility:  "i.visibility",
				IsDeleted:   "i.is_deleted",
			},
			wantSQL:  "(i.workspace_id = $1 AND (i.visibility IS NULL OR i.visibility = 'public' OR (i.visibility IN ('private', 'owner') AND i.user_id = $2)) AND i.is_deleted IS NOT TRUE)",
			wantArgs: []any{workspaceOne, userA},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := postgres.WorkspaceWhere(tc.scope, tc.cols)
			if err != nil {
				t.Fatalf("WorkspaceWhere: %v", err)
			}
			if got.SQL != tc.wantSQL {
				t.Fatalf("SQL = %q, want %q", got.SQL, tc.wantSQL)
			}
			if !reflect.DeepEqual(got.Args, tc.wantArgs) {
				t.Fatalf("Args = %#v, want %#v", got.Args, tc.wantArgs)
			}
		})
	}
}

func TestWorkspaceWhereRejectsInvalidInput(t *testing.T) {
	workspaceOne := "ws_1"

	if _, err := postgres.WorkspaceWhere(postgres.WorkspaceScope{}, postgres.WorkspaceColumns{}); !errors.Is(err, postgres.ErrEmptyUserID) {
		t.Fatalf("empty user error = %v, want ErrEmptyUserID", err)
	}
	if _, err := postgres.WorkspaceWhere(
		postgres.WorkspaceScope{UserID: "user_a", WorkspaceID: &workspaceOne},
		postgres.WorkspaceColumns{WorkspaceID: "workspace_id; DROP TABLE fixture_items"},
	); !errors.Is(err, postgres.ErrInvalidColumn) {
		t.Fatalf("invalid column error = %v, want ErrInvalidColumn", err)
	}
	if _, err := postgres.IsNotDeleted("is_deleted = false"); !errors.Is(err, postgres.ErrInvalidColumn) {
		t.Fatalf("invalid is_deleted column error = %v, want ErrInvalidColumn", err)
	}
}

func TestIsNotDeletedSQL(t *testing.T) {
	pred, err := postgres.IsNotDeleted(postgres.ColumnIsDeleted)
	if err != nil {
		t.Fatalf("IsNotDeleted: %v", err)
	}
	if pred.SQL != "is_deleted IS NOT TRUE" {
		t.Fatalf("SQL = %q, want is_deleted IS NOT TRUE", pred.SQL)
	}
	lower := strings.ToLower(pred.SQL)
	if strings.Contains(lower, "= false") || strings.Contains(lower, "=false") {
		t.Fatalf("predicate %q must never compare is_deleted to false", pred.SQL)
	}
	if len(pred.Args) != 0 {
		t.Fatalf("Args = %#v, want none", pred.Args)
	}

	defaultPred, err := postgres.IsNotDeleted("")
	if err != nil {
		t.Fatalf("IsNotDeleted default column: %v", err)
	}
	if defaultPred.SQL != pred.SQL {
		t.Fatalf("default column SQL = %q, want %q", defaultPred.SQL, pred.SQL)
	}

	qualified, err := postgres.IsNotDeleted("i.is_deleted")
	if err != nil {
		t.Fatalf("IsNotDeleted qualified: %v", err)
	}
	if qualified.SQL != "i.is_deleted IS NOT TRUE" {
		t.Fatalf("qualified SQL = %q, want i.is_deleted IS NOT TRUE", qualified.SQL)
	}
}

func TestPredicateWithOffset(t *testing.T) {
	workspaceOne := "ws_1"
	pred, err := postgres.WorkspaceWhere(
		postgres.WorkspaceScope{UserID: "user_a", WorkspaceID: &workspaceOne},
		postgres.WorkspaceColumns{Visibility: postgres.ColumnVisibility, IsDeleted: postgres.ColumnIsDeleted},
	)
	if err != nil {
		t.Fatalf("WorkspaceWhere: %v", err)
	}

	shifted := pred.WithOffset(2)
	wantSQL := "(workspace_id = $3 AND (visibility IS NULL OR visibility = 'public' OR (visibility IN ('private', 'owner') AND user_id = $4)) AND is_deleted IS NOT TRUE)"
	if shifted.SQL != wantSQL {
		t.Fatalf("shifted SQL = %q, want %q", shifted.SQL, wantSQL)
	}
	if !reflect.DeepEqual(shifted.Args, []any{workspaceOne, "user_a"}) {
		t.Fatalf("shifted Args = %#v", shifted.Args)
	}
	if pred.SQL != "(workspace_id = $1 AND (visibility IS NULL OR visibility = 'public' OR (visibility IN ('private', 'owner') AND user_id = $2)) AND is_deleted IS NOT TRUE)" {
		t.Fatalf("original predicate mutated: %q", pred.SQL)
	}
	if pred.WithOffset(0).SQL != pred.SQL {
		t.Fatalf("WithOffset(0) changed SQL: %q", pred.WithOffset(0).SQL)
	}
}

func TestNormalizeWorkspaceID(t *testing.T) {
	if got := postgres.NormalizeWorkspaceID(nil); got != nil {
		t.Fatalf("nil normalized to %#v, want nil", got)
	}
	empty := ""
	if got := postgres.NormalizeWorkspaceID(&empty); got != nil {
		t.Fatalf("empty normalized to %#v, want nil", got)
	}
	blank := " \t "
	if got := postgres.NormalizeWorkspaceID(&blank); got != nil {
		t.Fatalf("blank normalized to %#v, want nil", got)
	}
	padded := "  ws_1  "
	got := postgres.NormalizeWorkspaceID(&padded)
	if got == nil || *got != "ws_1" {
		t.Fatalf("padded normalized to %#v, want ws_1", got)
	}
}

func TestWorkspaceWhereRows(t *testing.T) {
	ctx := context.Background()
	resetFixtures(t)

	const seedSQL = `
INSERT INTO fixture_items (id, workspace_id, user_id, visibility, is_deleted) VALUES
  ('p_a_null', NULL, 'user_a', NULL, NULL),
  ('p_a_false', NULL, 'user_a', 'private', FALSE),
  ('p_a_deleted', NULL, 'user_a', NULL, TRUE),
  ('p_b_null', NULL, 'user_b', NULL, NULL),
  ('t1_a_public_null', 'ws_1', 'user_a', 'public', NULL),
  ('t1_b_public_false', 'ws_1', 'user_b', 'public', FALSE),
  ('t1_a_private_null', 'ws_1', 'user_a', 'private', NULL),
  ('t1_b_private_false', 'ws_1', 'user_b', 'private', FALSE),
  ('t1_a_private_deleted', 'ws_1', 'user_a', 'private', TRUE),
  ('t1_a_public_deleted', 'ws_1', 'user_a', 'public', TRUE),
  ('t1_a_null_null', 'ws_1', 'user_a', NULL, NULL),
  ('t1_b_null_false', 'ws_1', 'user_b', NULL, FALSE),
  ('t1_a_owner_null', 'ws_1', 'user_a', 'owner', NULL),
  ('t1_b_owner_false', 'ws_1', 'user_b', 'owner', FALSE),
  ('t1_a_owner_deleted', 'ws_1', 'user_a', 'owner', TRUE),
  ('t2_a_public_null', 'ws_2', 'user_a', 'public', NULL),
  ('t2_b_private_null', 'ws_2', 'user_b', 'private', NULL)`
	if _, err := testPool.Exec(ctx, seedSQL); err != nil {
		t.Fatalf("seed fixture_items: %v", err)
	}

	visibilityAndTrash := postgres.WorkspaceColumns{
		Visibility: postgres.ColumnVisibility,
		IsDeleted:  postgres.ColumnIsDeleted,
	}

	cases := []struct {
		name  string
		scope postgres.WorkspaceScope
		cols  postgres.WorkspaceColumns
		want  []string
	}{
		{
			name:  "personal filters workspace and user and excludes trashed",
			scope: postgres.WorkspaceScope{UserID: "user_a"},
			cols:  visibilityAndTrash,
			want:  []string{"p_a_false", "p_a_null"},
		},
		{
			name:  "team user sees public and own private live rows",
			scope: postgres.WorkspaceScope{UserID: "user_a", WorkspaceID: stringPtr("ws_1")},
			cols:  visibilityAndTrash,
			want: []string{
				"t1_a_null_null",
				"t1_a_owner_null",
				"t1_a_private_null",
				"t1_a_public_null",
				"t1_b_null_false",
				"t1_b_public_false",
			},
		},
		{
			name:  "team member sees public and own private live rows",
			scope: postgres.WorkspaceScope{UserID: "user_b", WorkspaceID: stringPtr("ws_1")},
			cols:  visibilityAndTrash,
			want: []string{
				"t1_a_null_null",
				"t1_a_public_null",
				"t1_b_null_false",
				"t1_b_owner_false",
				"t1_b_private_false",
				"t1_b_public_false",
			},
		},
		{
			name: "team public agent drops creator private and owner rows",
			scope: postgres.WorkspaceScope{
				UserID:                "user_a",
				WorkspaceID:           stringPtr("ws_1"),
				CallerAgentVisibility: postgres.CallerAgentVisibilityPublic,
			},
			cols: visibilityAndTrash,
			want: []string{
				"t1_a_null_null",
				"t1_a_public_null",
				"t1_b_null_false",
				"t1_b_public_false",
			},
		},
		{
			name:  "team without visibility column includes all live rows",
			scope: postgres.WorkspaceScope{UserID: "user_a", WorkspaceID: stringPtr("ws_1")},
			cols:  postgres.WorkspaceColumns{IsDeleted: postgres.ColumnIsDeleted},
			want: []string{
				"t1_a_null_null",
				"t1_a_owner_null",
				"t1_a_private_null",
				"t1_a_public_null",
				"t1_b_null_false",
				"t1_b_owner_false",
				"t1_b_private_false",
				"t1_b_public_false",
			},
		},
		{
			name: "team public agent without visibility column does not tighten",
			scope: postgres.WorkspaceScope{
				UserID:                "user_a",
				WorkspaceID:           stringPtr("ws_1"),
				CallerAgentVisibility: postgres.CallerAgentVisibilityPublic,
			},
			cols: postgres.WorkspaceColumns{IsDeleted: postgres.ColumnIsDeleted},
			want: []string{
				"t1_a_null_null",
				"t1_a_owner_null",
				"t1_a_private_null",
				"t1_a_public_null",
				"t1_b_null_false",
				"t1_b_owner_false",
				"t1_b_private_false",
				"t1_b_public_false",
			},
		},
		{
			name:  "team without is_deleted keeps trashed rows",
			scope: postgres.WorkspaceScope{UserID: "user_a", WorkspaceID: stringPtr("ws_1")},
			cols:  postgres.WorkspaceColumns{Visibility: postgres.ColumnVisibility},
			want: []string{
				"t1_a_null_null",
				"t1_a_owner_deleted",
				"t1_a_owner_null",
				"t1_a_private_deleted",
				"t1_a_private_null",
				"t1_a_public_deleted",
				"t1_a_public_null",
				"t1_b_null_false",
				"t1_b_public_false",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pred, err := postgres.WorkspaceWhere(tc.scope, tc.cols)
			if err != nil {
				t.Fatalf("WorkspaceWhere: %v", err)
			}
			got := selectFixtureIDs(t, pred)
			assertIDs(t, got, tc.want)
			t.Logf("predicate %s args=%v returned %v", pred.SQL, pred.Args, got)
		})
	}
}

func TestIsNotDeletedRows(t *testing.T) {
	ctx := context.Background()
	resetFixtures(t)
	const seedSQL = `
INSERT INTO fixture_items (id, workspace_id, user_id, visibility, is_deleted) VALUES
  ('del_false', NULL, 'user_a', NULL, FALSE),
  ('del_null', NULL, 'user_a', NULL, NULL),
  ('del_true', NULL, 'user_a', NULL, TRUE)`
	if _, err := testPool.Exec(ctx, seedSQL); err != nil {
		t.Fatalf("seed fixture_items: %v", err)
	}

	pred, err := postgres.IsNotDeleted(postgres.ColumnIsDeleted)
	if err != nil {
		t.Fatalf("IsNotDeleted: %v", err)
	}
	got := selectFixtureIDs(t, pred)
	assertIDs(t, got, []string{"del_false", "del_null"})
	t.Logf("is_deleted IS NOT TRUE kept NULL and FALSE rows: %v", got)
}

func TestActiveWorkspaceMembership(t *testing.T) {
	ctx := context.Background()
	resetFixtures(t)

	const seedSQL = `
INSERT INTO workspaces (id) VALUES ('ws_1'), ('ws_removed');
INSERT INTO workspace_members (workspace_id, user_id, deleted_at) VALUES
  ('ws_1', 'user_a', NULL),
  ('ws_1', 'user_b', NULL),
  ('ws_removed', 'user_a', NOW())`
	if _, err := testPool.Exec(ctx, seedSQL); err != nil {
		t.Fatalf("seed workspace fixtures: %v", err)
	}

	cases := []struct {
		name        string
		workspaceID string
		userID      string
		want        bool
	}{
		{name: "active member", workspaceID: "ws_1", userID: "user_a", want: true},
		{name: "second active member", workspaceID: "ws_1", userID: "user_b", want: true},
		{name: "deleted membership is inactive", workspaceID: "ws_removed", userID: "user_a", want: false},
		{name: "outsider is not a member", workspaceID: "ws_1", userID: "outsider", want: false},
		{name: "missing workspace has no member", workspaceID: "ws_missing", userID: "user_a", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := postgres.HasActiveWorkspaceMembership(ctx, testPool, tc.workspaceID, tc.userID)
			if err != nil {
				t.Fatalf("HasActiveWorkspaceMembership: %v", err)
			}
			if got != tc.want {
				t.Fatalf("HasActiveWorkspaceMembership = %v, want %v", got, tc.want)
			}

			err = postgres.RequireActiveWorkspaceMembership(ctx, testPool, tc.workspaceID, tc.userID)
			if tc.want {
				if err != nil {
					t.Fatalf("RequireActiveWorkspaceMembership: %v", err)
				}
			} else if !errors.Is(err, postgres.ErrNotActiveWorkspaceMember) {
				t.Fatalf("RequireActiveWorkspaceMembership error = %v, want ErrNotActiveWorkspaceMember", err)
			}
		})
	}

	t.Run("invalid arguments", func(t *testing.T) {
		if _, err := postgres.HasActiveWorkspaceMembership(ctx, nil, "ws_1", "user_a"); !errors.Is(err, postgres.ErrNilQueryRower) {
			t.Fatalf("nil executor error = %v, want ErrNilQueryRower", err)
		}
		if _, err := postgres.HasActiveWorkspaceMembership(ctx, testPool, "", "user_a"); !errors.Is(err, postgres.ErrEmptyWorkspaceID) {
			t.Fatalf("empty workspace error = %v, want ErrEmptyWorkspaceID", err)
		}
		if _, err := postgres.HasActiveWorkspaceMembership(ctx, testPool, "ws_1", ""); !errors.Is(err, postgres.ErrEmptyUserID) {
			t.Fatalf("empty user error = %v, want ErrEmptyUserID", err)
		}
	})

	teamCols := postgres.WorkspaceColumns{
		Visibility: postgres.ColumnVisibility,
		IsDeleted:  postgres.ColumnIsDeleted,
	}
	t.Run("resolve team predicate after membership check", func(t *testing.T) {
		scope := postgres.WorkspaceScope{UserID: "user_a", WorkspaceID: stringPtr("ws_1")}
		got, err := postgres.ResolveWorkspaceWhere(ctx, testPool, scope, teamCols)
		if err != nil {
			t.Fatalf("ResolveWorkspaceWhere: %v", err)
		}
		want, err := postgres.WorkspaceWhere(scope, teamCols)
		if err != nil {
			t.Fatalf("WorkspaceWhere: %v", err)
		}
		if got.SQL != want.SQL || !reflect.DeepEqual(got.Args, want.Args) {
			t.Fatalf("ResolveWorkspaceWhere = (%q, %#v), want (%q, %#v)", got.SQL, got.Args, want.SQL, want.Args)
		}
	})

	t.Run("resolve rejects inactive member", func(t *testing.T) {
		scope := postgres.WorkspaceScope{UserID: "user_a", WorkspaceID: stringPtr("ws_removed")}
		if _, err := postgres.ResolveWorkspaceWhere(ctx, testPool, scope, teamCols); !errors.Is(err, postgres.ErrNotActiveWorkspaceMember) {
			t.Fatalf("ResolveWorkspaceWhere error = %v, want ErrNotActiveWorkspaceMember", err)
		}
	})

	t.Run("resolve personal scope skips membership check", func(t *testing.T) {
		scope := postgres.WorkspaceScope{UserID: "outsider"}
		got, err := postgres.ResolveWorkspaceWhere(ctx, testPool, scope, teamCols)
		if err != nil {
			t.Fatalf("ResolveWorkspaceWhere personal: %v", err)
		}
		wantSQL := "(workspace_id IS NULL AND user_id = $1 AND is_deleted IS NOT TRUE)"
		if got.SQL != wantSQL || !reflect.DeepEqual(got.Args, []any{"outsider"}) {
			t.Fatalf("personal predicate = (%q, %#v), want (%q, [outsider])", got.SQL, got.Args, wantSQL)
		}
	})
}

func TestResolveWorkspaceWhereInsideTransaction(t *testing.T) {
	ctx := context.Background()
	resetFixtures(t)
	txm := postgres.NewTxManager(testPool)

	scope := postgres.WorkspaceScope{UserID: "user_tx", WorkspaceID: stringPtr("ws_tx")}
	cols := postgres.WorkspaceColumns{
		Visibility: postgres.ColumnVisibility,
		IsDeleted:  postgres.ColumnIsDeleted,
	}
	sentinel := errors.New("rollback membership fixture")

	err := txm.WithTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "INSERT INTO workspaces (id) VALUES ('ws_tx')"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			"INSERT INTO workspace_members (workspace_id, user_id) VALUES ('ws_tx', 'user_tx')"); err != nil {
			return err
		}
		predicate, err := postgres.ResolveWorkspaceWhere(ctx, tx, scope, cols)
		if err != nil {
			return err
		}
		wantSQL := "(workspace_id = $1 AND (visibility IS NULL OR visibility = 'public' OR (visibility IN ('private', 'owner') AND user_id = $2)) AND is_deleted IS NOT TRUE)"
		if predicate.SQL != wantSQL {
			return fmt.Errorf("predicate SQL = %q, want %q", predicate.SQL, wantSQL)
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("WithTx error = %v, want %v", err, sentinel)
	}

	active, err := postgres.HasActiveWorkspaceMembership(ctx, testPool, "ws_tx", "user_tx")
	if err != nil {
		t.Fatalf("HasActiveWorkspaceMembership after rollback: %v", err)
	}
	if active {
		t.Fatal("membership persisted after transaction rollback")
	}
}

func selectFixtureIDs(t *testing.T, predicate postgres.Predicate) []string {
	t.Helper()
	query := `SELECT id FROM fixture_items WHERE ` + predicate.SQL + ` ORDER BY id COLLATE "C"`
	rows, err := testPool.Query(context.Background(), query, predicate.Args...)
	if err != nil {
		t.Fatalf("query fixture_items with %s: %v", predicate.SQL, err)
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan id: %v", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate fixture_items: %v", err)
	}
	return ids
}

func assertIDs(t *testing.T, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("ids = %v, want %v", got, want)
	}
}

func stringPtr(value string) *string {
	return &value
}
