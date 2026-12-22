package store_test

import (
	"strings"
	"testing"

	authnstore "github.com/hardy-one/lobehub-native/internal/edge/authn/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func TestOperationLivenessStoreResolvesRunningOperation(t *testing.T) {
	ctx := testContext(t)
	resetDatabase(t)
	if _, err := testDB.ExecContext(ctx, `TRUNCATE TABLE agent_operations RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate agent_operations: %v", err)
	}
	insertUser(t, "user_1")
	insertWorkspace(t, "ws_1", "user_1")
	execSQL(t, `INSERT INTO agent_operations (id, user_id, workspace_id, status)
		VALUES ('op_live', 'user_1', 'ws_1', 'running')`)

	store, err := authnstore.NewOperationLivenessStore(testDB)
	if err != nil {
		t.Fatalf("NewOperationLivenessStore: %v", err)
	}
	principal, err := store.ResolveActiveHeteroOperation(ctx, "op_live", kernel.CapHeteroIngest)
	if err != nil {
		t.Fatalf("ResolveActiveHeteroOperation: %v", err)
	}
	if principal.UserID != "user_1" || principal.WorkspaceID != "ws_1" || principal.OperationID != "op_live" {
		t.Fatalf("principal = %+v", principal)
	}

	execSQL(t, `UPDATE agent_operations SET status = 'done' WHERE id = 'op_live'`)
	if _, err := store.ResolveActiveHeteroOperation(ctx, "op_live", kernel.CapHeteroIngest); err == nil ||
		!strings.Contains(err.Error(), "ended") {
		t.Fatalf("ended operation err = %v, want ended error", err)
	}
	if _, err := store.ResolveActiveHeteroOperation(ctx, "op_missing", kernel.CapHeteroIngest); err == nil {
		t.Fatal("missing operation resolved")
	}
	if _, err := store.ResolveActiveHeteroOperation(ctx, "op_live", kernel.HeteroOperationCapability("bogus")); err == nil {
		t.Fatal("invalid capability resolved")
	}
	if _, err := authnstore.NewOperationLivenessStore(nil); err == nil {
		t.Fatal("nil DB accepted")
	}
}
