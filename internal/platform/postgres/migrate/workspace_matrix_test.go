package migrate_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/hardy-one/lobehub-native/internal/platform/postgres"
)

const (
	matrixTeamWorkspace  = "ws_team"
	matrixOtherWorkspace = "ws_other"
)

type workspaceMatrixRow struct {
	ID          string
	WorkspaceID *string
	UserID      string
	Visibility  *string
	IsDeleted   *bool
}

type visibilityMatrixCase struct {
	name  string
	value *string
}

type deleteMatrixCase struct {
	name  string
	value *bool
}

func TestWorkspaceVisibilityMatrixRealSchema(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	pool := newMigratedPool(t, "workspace_matrix", 5*time.Minute)

	if !slices.Contains(trashAwareTables, "topics") {
		t.Fatal("topics is missing from TRASH_AWARE_TABLES")
	}
	assertTopicsWorkspaceColumns(t, ctx, pool)

	rows := buildWorkspaceMatrixRows()
	seedWorkspaceMatrix(t, ctx, pool, rows)

	t.Run("real workspace_members status", func(t *testing.T) {
		cases := []struct {
			user string
			want bool
		}{
			{user: "member_user", want: true},
			{user: "other_user", want: true},
			{user: "outsider_user", want: false},
			{user: "removed_user", want: false},
		}
		for _, tc := range cases {
			got, err := postgres.HasActiveWorkspaceMembership(ctx, pool, matrixTeamWorkspace, tc.user)
			if err != nil {
				t.Fatalf("HasActiveWorkspaceMembership(%s): %v", tc.user, err)
			}
			if got != tc.want {
				t.Fatalf("HasActiveWorkspaceMembership(%s) = %v, want %v", tc.user, got, tc.want)
			}
			t.Logf("workspace_members status for %s in %s: active=%v", tc.user, matrixTeamWorkspace, got)
		}
	})

	cols := postgres.WorkspaceColumns{
		WorkspaceID: postgres.ColumnWorkspaceID,
		UserID:      postgres.ColumnUserID,
		Visibility:  postgres.ColumnVisibility,
		IsDeleted:   postgres.ColumnIsDeleted,
	}
	topicsRelation := pgx.Identifier{"public", "topics"}.Sanitize()
	teamWorkspace := stringPointer(matrixTeamWorkspace)

	cases := []struct {
		name       string
		scope      postgres.WorkspaceScope
		useResolve bool
		wantErr    error
		wantIDs    func([]workspaceMatrixRow) []string
	}{
		{
			name:       "personal active member ignores visibility and excludes trashed",
			scope:      postgres.WorkspaceScope{UserID: "member_user"},
			useResolve: true,
			wantIDs: func(rows []workspaceMatrixRow) []string {
				return matrixIDs(rows, func(row workspaceMatrixRow) bool {
					return row.WorkspaceID == nil && row.UserID == "member_user" && matrixRowLive(row)
				})
			},
		},
		{
			name:       "personal non-member reads own rows without membership query",
			scope:      postgres.WorkspaceScope{UserID: "outsider_user"},
			useResolve: true,
			wantIDs: func(rows []workspaceMatrixRow) []string {
				return matrixIDs(rows, func(row workspaceMatrixRow) bool {
					return row.WorkspaceID == nil && row.UserID == "outsider_user" && matrixRowLive(row)
				})
			},
		},
		{
			name:       "personal removed member still reads own rows",
			scope:      postgres.WorkspaceScope{UserID: "removed_user"},
			useResolve: true,
			wantIDs: func(rows []workspaceMatrixRow) []string {
				return matrixIDs(rows, func(row workspaceMatrixRow) bool {
					return row.WorkspaceID == nil && row.UserID == "removed_user" && matrixRowLive(row)
				})
			},
		},
		{
			name: "team active member via ResolveWorkspaceWhere",
			scope: postgres.WorkspaceScope{
				UserID:      "member_user",
				WorkspaceID: teamWorkspace,
			},
			useResolve: true,
			wantIDs: func(rows []workspaceMatrixRow) []string {
				return matrixExpectedTeamStandard(rows, "member_user")
			},
		},
		{
			name: "team active member via WorkspaceWhere direct predicate",
			scope: postgres.WorkspaceScope{
				UserID:      "member_user",
				WorkspaceID: teamWorkspace,
			},
			useResolve: false,
			wantIDs: func(rows []workspaceMatrixRow) []string {
				return matrixExpectedTeamStandard(rows, "member_user")
			},
		},
		{
			name: "team active member public agent sees only NULL and public rows",
			scope: postgres.WorkspaceScope{
				UserID:                "member_user",
				WorkspaceID:           teamWorkspace,
				CallerAgentVisibility: postgres.CallerAgentVisibilityPublic,
			},
			useResolve: true,
			wantIDs: func(rows []workspaceMatrixRow) []string {
				return matrixExpectedTeamPublicAgent(rows)
			},
		},
		{
			name: "team second active member sees own private and owner rows",
			scope: postgres.WorkspaceScope{
				UserID:      "other_user",
				WorkspaceID: teamWorkspace,
			},
			useResolve: true,
			wantIDs: func(rows []workspaceMatrixRow) []string {
				return matrixExpectedTeamStandard(rows, "other_user")
			},
		},
		{
			name: "team non-member rejected by membership check",
			scope: postgres.WorkspaceScope{
				UserID:      "outsider_user",
				WorkspaceID: teamWorkspace,
			},
			useResolve: true,
			wantErr:    postgres.ErrNotActiveWorkspaceMember,
		},
		{
			name: "team removed member rejected by membership check",
			scope: postgres.WorkspaceScope{
				UserID:      "removed_user",
				WorkspaceID: teamWorkspace,
			},
			useResolve: true,
			wantErr:    postgres.ErrNotActiveWorkspaceMember,
		},
		{
			name: "team removed member public agent still rejected by membership",
			scope: postgres.WorkspaceScope{
				UserID:                "removed_user",
				WorkspaceID:           teamWorkspace,
				CallerAgentVisibility: postgres.CallerAgentVisibilityPublic,
			},
			useResolve: true,
			wantErr:    postgres.ErrNotActiveWorkspaceMember,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var (
				predicate postgres.Predicate
				err       error
			)
			if tc.useResolve {
				predicate, err = postgres.ResolveWorkspaceWhere(ctx, pool, tc.scope, cols)
			} else {
				predicate, err = postgres.WorkspaceWhere(tc.scope, cols)
			}

			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("scope %s error = %v, want %v", matrixScopeLabel(tc.scope), err, tc.wantErr)
				}
				t.Logf("scope=%s rejected with %v", matrixScopeLabel(tc.scope), err)
				return
			}
			if err != nil {
				t.Fatalf("build predicate for %s: %v", matrixScopeLabel(tc.scope), err)
			}

			got, err := queryIDs(ctx, pool, topicsRelation, predicate.SQL, predicate.Args...)
			if err != nil {
				t.Fatalf("query real topics table: %v", err)
			}
			want := tc.wantIDs(rows)
			assertSortedIDs(t, tc.name, got, want)
			t.Logf(
				"scope=%s useResolve=%v predicate=%s args=%v returned %d real topics ids: %v",
				matrixScopeLabel(tc.scope), tc.useResolve, predicate.SQL, predicate.Args, len(got), got,
			)
		})
	}

	t.Logf(
		"workspace matrix summary on real public.topics: seeded %d synthetic rows across personal/team scopes, active/removed/non-member statuses, visibility NULL/public/private/owner, public-agent tightening, and is_deleted NULL/FALSE/TRUE",
		len(rows),
	)
}

func assertTopicsWorkspaceColumns(t *testing.T, ctx context.Context, pool *postgres.Pool) {
	t.Helper()
	rows, err := pool.Query(ctx, `
SELECT column_name, data_type, is_nullable
FROM information_schema.columns
WHERE table_schema = 'public' AND table_name = 'topics'`)
	if err != nil {
		t.Fatalf("inspect public.topics columns: %v", err)
	}
	defer rows.Close()

	type columnState struct {
		dataType string
		nullable string
	}
	found := map[string]columnState{}
	for rows.Next() {
		var name string
		var state columnState
		if err := rows.Scan(&name, &state.dataType, &state.nullable); err != nil {
			t.Fatalf("scan public.topics column: %v", err)
		}
		found[name] = state
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate public.topics columns: %v", err)
	}

	for _, column := range []string{
		postgres.ColumnWorkspaceID,
		postgres.ColumnUserID,
		postgres.ColumnVisibility,
		postgres.ColumnIsDeleted,
	} {
		if _, ok := found[column]; !ok {
			t.Fatalf("real table public.topics is missing required column %s", column)
		}
	}
	if found[postgres.ColumnVisibility].nullable != "YES" {
		t.Fatalf("public.topics.%s is nullable=%s, want YES so the visibility NULL case is real",
			postgres.ColumnVisibility, found[postgres.ColumnVisibility].nullable)
	}
	if found[postgres.ColumnIsDeleted].dataType != "boolean" || found[postgres.ColumnIsDeleted].nullable != "YES" {
		t.Fatalf("public.topics.%s = data_type %s nullable=%s, want nullable boolean",
			postgres.ColumnIsDeleted,
			found[postgres.ColumnIsDeleted].dataType,
			found[postgres.ColumnIsDeleted].nullable,
		)
	}
	t.Logf("using real table public.topics: workspace_id, user_id, nullable visibility, nullable boolean is_deleted")
}

func buildWorkspaceMatrixRows() []workspaceMatrixRow {
	visibilities := []visibilityMatrixCase{
		{name: "null", value: nil},
		{name: "public", value: stringPointer("public")},
		{name: "private", value: stringPointer("private")},
		{name: "owner", value: stringPointer("owner")},
	}
	deleteStates := []deleteMatrixCase{
		{name: "null", value: nil},
		{name: "false", value: boolPointer(false)},
		{name: "true", value: boolPointer(true)},
	}
	users := []string{"member_user", "other_user", "outsider_user", "removed_user"}

	rows := make([]workspaceMatrixRow, 0, len(users)*len(visibilities)*len(deleteStates)*2+1)
	for _, user := range users {
		for _, visibility := range visibilities {
			for _, deleted := range deleteStates {
				rows = append(rows, workspaceMatrixRow{
					ID:         fmt.Sprintf("personal_%s_%s_%s", user, visibility.name, deleted.name),
					UserID:     user,
					Visibility: visibility.value,
					IsDeleted:  deleted.value,
				})
			}
		}
	}

	teamWorkspace := stringPointer(matrixTeamWorkspace)
	for _, user := range users {
		for _, visibility := range visibilities {
			for _, deleted := range deleteStates {
				rows = append(rows, workspaceMatrixRow{
					ID:          fmt.Sprintf("team_%s_%s_%s", user, visibility.name, deleted.name),
					WorkspaceID: teamWorkspace,
					UserID:      user,
					Visibility:  visibility.value,
					IsDeleted:   deleted.value,
				})
			}
		}
	}

	rows = append(rows, workspaceMatrixRow{
		ID:          "team_other_workspace_member_public_null",
		WorkspaceID: stringPointer(matrixOtherWorkspace),
		UserID:      "member_user",
		Visibility:  stringPointer("public"),
	})
	return rows
}

func seedWorkspaceMatrix(
	t *testing.T,
	ctx context.Context,
	pool *postgres.Pool,
	rows []workspaceMatrixRow,
) {
	t.Helper()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin workspace matrix seed: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, "SET LOCAL session_replication_role = replica"); err != nil {
		t.Fatalf("disable workspace matrix triggers: %v", err)
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO public.workspaces (id, slug, name, primary_owner_id) VALUES
  ('ws_team', 'ws-team', 'Layer 1 Team', 'member_user'),
  ('ws_other', 'ws-other', 'Other Team', 'other_user')`); err != nil {
		t.Fatalf("seed workspaces: %v", err)
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO public.workspace_members (workspace_id, user_id, role, deleted_at) VALUES
  ('ws_team', 'member_user', 'owner', NULL),
  ('ws_team', 'other_user', 'member', NULL),
  ('ws_team', 'removed_user', 'member', NOW())`); err != nil {
		t.Fatalf("seed workspace_members: %v", err)
	}

	const insertTopic = `
INSERT INTO public.topics (id, workspace_id, user_id, visibility, is_deleted)
VALUES ($1, $2, $3, $4, $5)`
	for _, row := range rows {
		if _, err := tx.Exec(
			ctx,
			insertTopic,
			row.ID,
			row.WorkspaceID,
			row.UserID,
			row.Visibility,
			row.IsDeleted,
		); err != nil {
			t.Fatalf("seed real topics row %s: %v", row.ID, err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit workspace matrix seed: %v", err)
	}
}

func matrixRowLive(row workspaceMatrixRow) bool {
	return row.IsDeleted == nil || !*row.IsDeleted
}

func matrixRowVisibility(row workspaceMatrixRow) string {
	if row.Visibility == nil {
		return ""
	}
	return *row.Visibility
}

func matrixRowInWorkspace(row workspaceMatrixRow, workspaceID string) bool {
	return row.WorkspaceID != nil && *row.WorkspaceID == workspaceID
}

func matrixExpectedTeamStandard(rows []workspaceMatrixRow, userID string) []string {
	return matrixIDs(rows, func(row workspaceMatrixRow) bool {
		if !matrixRowInWorkspace(row, matrixTeamWorkspace) || !matrixRowLive(row) {
			return false
		}
		visibility := matrixRowVisibility(row)
		return visibility == "" ||
			visibility == "public" ||
			((visibility == "private" || visibility == "owner") && row.UserID == userID)
	})
}

func matrixExpectedTeamPublicAgent(rows []workspaceMatrixRow) []string {
	return matrixIDs(rows, func(row workspaceMatrixRow) bool {
		if !matrixRowInWorkspace(row, matrixTeamWorkspace) || !matrixRowLive(row) {
			return false
		}
		visibility := matrixRowVisibility(row)
		return visibility == "" || visibility == "public"
	})
}

func matrixIDs(rows []workspaceMatrixRow, keep func(workspaceMatrixRow) bool) []string {
	ids := make([]string, 0)
	for _, row := range rows {
		if keep(row) {
			ids = append(ids, row.ID)
		}
	}
	slices.Sort(ids)
	return ids
}

func matrixScopeLabel(scope postgres.WorkspaceScope) string {
	workspace := "personal"
	if workspaceID := postgres.NormalizeWorkspaceID(scope.WorkspaceID); workspaceID != nil {
		workspace = "team:" + *workspaceID
	}
	return fmt.Sprintf(
		"user=%s workspace=%s callerAgentVisibility=%q",
		scope.UserID, workspace, scope.CallerAgentVisibility,
	)
}
