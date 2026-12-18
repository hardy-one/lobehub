package managedcredentialrun_test

import (
	"context"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/platform/redis/managedcredentialrun"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func strPtr(v string) *string { return &v }

func TestManagedCredentialRunRealRedis(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := managedcredentialrun.New(env.Manager)

	// Workspace device with separate runWorkspaceId.
	wsID := "ws-dev"
	runWsID := "ws-run"
	input := managedcredentialrun.Input{
		DeviceID:       "dev-ws-1",
		OperationID:    "op-run-1",
		RunWorkspaceID: strPtr(runWsID),
		UserID:         "u1",
		WorkspaceID:    strPtr(wsID),
	}

	ticket, ok, err := store.Issue(ctx, input)
	if err != nil || !ok || len(ticket) != 43 {
		t.Fatalf("Issue failed: ticket=%q ok=%v err=%v", ticket, ok, err)
	}

	// Personal principal with same id as workspace must NOT match (pool kind matters!).
	if _, ok, err := store.Consume(ctx, ticket, managedcredentialrun.DeviceIdentity{
		DeviceID:    "dev-ws-1",
		Sub:         wsID,
		WorkspaceID: nil,
	}); err != nil || ok {
		t.Fatalf("personal principal must not match workspace ticket")
	}

	// Exact workspace principal redeems once via GETDEL.
	consumed, ok, err := store.Consume(ctx, ticket, managedcredentialrun.DeviceIdentity{
		DeviceID:    "dev-ws-1",
		Sub:         wsID,
		WorkspaceID: strPtr(wsID),
	})
	if err != nil || !ok || consumed.Grant.OperationID != "op-run-1" || consumed.Grant.RunWorkspaceID == nil || *consumed.Grant.RunWorkspaceID != runWsID {
		t.Fatalf("Consume failed: %+v ok=%v err=%v", consumed, ok, err)
	}

	// Replay fails.
	if _, ok, err := store.Consume(ctx, ticket, managedcredentialrun.DeviceIdentity{
		DeviceID:    "dev-ws-1",
		Sub:         wsID,
		WorkspaceID: strPtr(wsID),
	}); err != nil || ok {
		t.Fatalf("replay consume must fail")
	}
}
