package store_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/edge/authn/store"
)

func boolRowsResult(value bool) func(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return func(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
		return &staticRows{
			columns: []string{"exists"},
			rows:    [][]driver.Value{{value}},
		}, nil
	}
}

func requireWorkspaceAccess(t *testing.T, db *sql.DB) *store.WorkspaceAccess {
	t.Helper()
	wa, err := store.NewWorkspaceAccess(db)
	if err != nil {
		t.Fatalf("NewWorkspaceAccess: %v", err)
	}
	return wa
}

func TestNewWorkspaceAccessNilDB(t *testing.T) {
	wa, err := store.NewWorkspaceAccess(nil)
	if !errors.Is(err, store.ErrNilDB) || wa != nil {
		t.Fatalf("NewWorkspaceAccess(nil) = (%+v, %v), want ErrNilDB", wa, err)
	}
}

func TestWorkspaceAccessMembershipParameterizedQuery(t *testing.T) {
	for _, want := range []bool{true, false} {
		state := &fakeDBState{queryFn: boolRowsResult(want)}
		wa := requireWorkspaceAccess(t, newFakeDB(t, state))

		got, err := wa.HasActiveWorkspaceMembership(context.Background(), "user_1", "ws_1")
		if err != nil {
			t.Fatalf("HasActiveWorkspaceMembership: %v", err)
		}
		if got != want {
			t.Fatalf("HasActiveWorkspaceMembership = %v, want %v", got, want)
		}

		queries := state.recordedQueries()
		if len(queries) != 1 {
			t.Fatalf("queries = %d, want 1", len(queries))
		}
		q := queries[0]
		for _, fragment := range []string{
			"SELECT EXISTS (",
			"FROM workspace_members AS wm",
			"INNER JOIN workspaces AS w ON w.id = wm.workspace_id",
			"wm.user_id = $1",
			"wm.workspace_id = $2",
			"wm.deleted_at IS NULL",
		} {
			if !strings.Contains(q.query, fragment) {
				t.Fatalf("query = %q, want fragment %q", q.query, fragment)
			}
		}
		if strings.Contains(q.query, "user_1") || strings.Contains(q.query, "ws_1") {
			t.Fatalf("query interpolated IDs: %q", q.query)
		}
		if len(q.args) != 2 {
			t.Fatalf("args = %#v, want 2", q.args)
		}
		if q.args[0] != "user_1" || q.args[1] != "ws_1" {
			t.Fatalf("args = %#v, want [user_1 ws_1] (user first, workspace second)", q.args)
		}
	}
}

func TestWorkspaceAccessMembershipBlankAndInjectionInputs(t *testing.T) {
	t.Run("blank inputs skip query", func(t *testing.T) {
		cases := []struct {
			name        string
			userID      string
			workspaceID string
		}{
			{name: "empty user", userID: "", workspaceID: "ws_1"},
			{name: "empty workspace", userID: "user_1", workspaceID: ""},
			{name: "blank user", userID: "   ", workspaceID: "ws_1"},
			{name: "blank workspace", userID: "user_1", workspaceID: "\t\n"},
			{name: "both blank", userID: " ", workspaceID: " "},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				state := &fakeDBState{queryFn: boolRowsResult(true)}
				wa := requireWorkspaceAccess(t, newFakeDB(t, state))

				got, err := wa.HasActiveWorkspaceMembership(context.Background(), tc.userID, tc.workspaceID)
				if err != nil || got {
					t.Fatalf("HasActiveWorkspaceMembership(%q, %q) = (%v, %v), want (false, nil)",
						tc.userID, tc.workspaceID, got, err)
				}
				if queries := state.recordedQueries(); len(queries) != 0 {
					t.Fatalf("blank input queried database: %+v", queries)
				}
			})
		}
	})

	t.Run("injection shaped ids stay bind arguments", func(t *testing.T) {
		userID := "user_1' OR '1'='1"
		workspaceID := "ws_1'; DROP TABLE workspace_members; --"
		state := &fakeDBState{queryFn: boolRowsResult(true)}
		wa := requireWorkspaceAccess(t, newFakeDB(t, state))

		got, err := wa.HasActiveWorkspaceMembership(context.Background(), userID, workspaceID)
		if err != nil || !got {
			t.Fatalf("HasActiveWorkspaceMembership = (%v, %v), want (true, nil)", got, err)
		}
		queries := state.recordedQueries()
		if len(queries) != 1 {
			t.Fatalf("queries = %d, want 1", len(queries))
		}
		q := queries[0]
		if strings.Contains(q.query, userID) || strings.Contains(q.query, workspaceID) ||
			strings.Contains(q.query, "DROP TABLE") {
			t.Fatalf("query interpolated injection input: %q", q.query)
		}
		if len(q.args) != 2 || q.args[0] != userID || q.args[1] != workspaceID {
			t.Fatalf("args = %#v, want original bound values", q.args)
		}
	})
}

func TestWorkspaceAccessMembershipErrorsAndContext(t *testing.T) {
	driverErr := errors.New("driver failure")
	state := &fakeDBState{
		queryFn: func(ctx context.Context, _ string, _ []driver.NamedValue) (driver.Rows, error) {
			return nil, driverErr
		},
	}
	wa := requireWorkspaceAccess(t, newFakeDB(t, state))

	got, err := wa.HasActiveWorkspaceMembership(context.Background(), "user_secret_1", "ws_secret_1")
	if got || !errors.Is(err, driverErr) {
		t.Fatalf("HasActiveWorkspaceMembership = (%v, %v), want wrapped driver error", got, err)
	}
	if !strings.Contains(err.Error(), "query active workspace membership") {
		t.Fatalf("error = %v, want operation context", err)
	}
	if strings.Contains(err.Error(), "user_secret_1") || strings.Contains(err.Error(), "ws_secret_1") {
		t.Fatalf("error leaked id values: %v", err)
	}

	t.Run("canceled context propagates", func(t *testing.T) {
		state := &fakeDBState{
			queryFn: func(ctx context.Context, _ string, _ []driver.NamedValue) (driver.Rows, error) {
				return nil, ctx.Err()
			},
		}
		wa := requireWorkspaceAccess(t, newFakeDB(t, state))
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		got, err := wa.HasActiveWorkspaceMembership(ctx, "user_1", "ws_1")
		if got || !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled result = (%v, %v), want context.Canceled", got, err)
		}
	})

	t.Run("deadline exceeded propagates", func(t *testing.T) {
		state := &fakeDBState{
			queryFn: func(ctx context.Context, _ string, _ []driver.NamedValue) (driver.Rows, error) {
				return nil, ctx.Err()
			},
		}
		wa := requireWorkspaceAccess(t, newFakeDB(t, state))
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer cancel()
		got, err := wa.HasActiveWorkspaceMembership(ctx, "user_1", "ws_1")
		if got || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("deadline result = (%v, %v), want context.DeadlineExceeded", got, err)
		}
	})

	t.Run("nil receiver", func(t *testing.T) {
		var nilAccess *store.WorkspaceAccess
		got, err := nilAccess.HasActiveWorkspaceMembership(context.Background(), "user_1", "ws_1")
		if got || !errors.Is(err, store.ErrNilWorkspaceAccess) {
			t.Fatalf("nil receiver = (%v, %v), want ErrNilWorkspaceAccess", got, err)
		}
	})
}

func TestWorkspaceAccessCanUseWorkspaceAPIKeysAlwaysTrueWithoutQuery(t *testing.T) {
	state := &fakeDBState{queryFn: boolRowsResult(false)}
	wa := requireWorkspaceAccess(t, newFakeDB(t, state))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	workspaceIDs := []string{"", "   ", "ws_1", "missing", "ws_1' OR '1'='1"}
	for _, workspaceID := range workspaceIDs {
		allowed, err := wa.CanUseWorkspaceAPIKeys(ctx, workspaceID)
		if err != nil || !allowed {
			t.Fatalf("CanUseWorkspaceAPIKeys(%q) = (%v, %v), want (true, nil)", workspaceID, allowed, err)
		}
	}
	if queries := state.recordedQueries(); len(queries) != 0 {
		t.Fatalf("CanUseWorkspaceAPIKeys must not query database, got %+v", queries)
	}

	// Zero-value receiver also stays on the constant baseline without state.
	var zero store.WorkspaceAccess
	if allowed, err := zero.CanUseWorkspaceAPIKeys(context.Background(), "ws_1"); err != nil || !allowed {
		t.Fatalf("zero value CanUseWorkspaceAPIKeys = (%v, %v), want (true, nil)", allowed, err)
	}
}
