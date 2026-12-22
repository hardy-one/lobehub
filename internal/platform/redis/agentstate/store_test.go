package agentstate_test

import (
	"context"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/platform/redis/agentstate"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestAgentStateManagerSaveLoadAndMetadata(t *testing.T) {
	env := redistest.NewEnv(t)
	store := agentstate.New(env.Manager, agentstate.WithClock(env.Clock.Now))
	ctx := context.Background()
	operationID := "op_state_1"

	if _, ok, err := store.LoadState(ctx, operationID); err != nil || ok {
		t.Fatalf("initial LoadState = ok:%v err:%v, want miss", ok, err)
	}
	state := []byte(`{"operationId":"op_state_1","status":"running","stepCount":2}`)
	if err := store.SaveState(ctx, operationID, state, map[string]string{
		"status": "running", "userId": "u1",
	}); err != nil {
		t.Fatalf("SaveState: %v", err)
	}
	loaded, ok, err := store.LoadState(ctx, operationID)
	if err != nil || !ok || string(loaded) != string(state) {
		t.Fatalf("LoadState = %q ok:%v err:%v, want %q", loaded, ok, err, state)
	}
	metadata, ok, err := store.LoadMetadata(ctx, operationID)
	if err != nil || !ok {
		t.Fatalf("LoadMetadata ok:%v err:%v", ok, err)
	}
	if metadata["status"] != "running" || metadata["userId"] != "u1" ||
		metadata["createdAt"] == "" || metadata["lastActiveAt"] == "" {
		t.Fatalf("metadata = %#v", metadata)
	}
	ttl, err := env.Manager.AgentRuntimeClient(ctx).TTL(ctx, agentstate.StateKey(operationID))
	if err != nil || ttl <= 0 || ttl > agentstate.DefaultTTL {
		t.Fatalf("state ttl = %s err=%v", ttl, err)
	}
	if err := store.PatchMetadata(ctx, operationID, map[string]string{"status": "done"}); err != nil {
		t.Fatalf("PatchMetadata: %v", err)
	}
	metadata, _, _ = store.LoadMetadata(ctx, operationID)
	if metadata["status"] != "done" || metadata["userId"] != "u1" {
		t.Fatalf("patched metadata = %#v", metadata)
	}
	if err := store.Delete(ctx, operationID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, ok, err := store.LoadState(ctx, operationID); err != nil || ok {
		t.Fatalf("LoadState after Delete ok:%v err:%v", ok, err)
	}
}

func TestAgentStateManagerInterruptAndQueuedMessages(t *testing.T) {
	env := redistest.NewEnv(t)
	store := agentstate.New(env.Manager, agentstate.WithTTL(time.Minute))
	ctx := context.Background()
	operationID := "op_state_2"

	if err := store.SetInterrupt(ctx, operationID, []byte(`{"reason":"user"}`)); err != nil {
		t.Fatalf("SetInterrupt: %v", err)
	}
	payload, ok, err := store.GetInterrupt(ctx, operationID)
	if err != nil || !ok || string(payload) != `{"reason":"user"}` {
		t.Fatalf("GetInterrupt = %q ok:%v err=%v", payload, ok, err)
	}
	if err := store.ClearInterrupt(ctx, operationID); err != nil {
		t.Fatalf("ClearInterrupt: %v", err)
	}
	if _, ok, err := store.GetInterrupt(ctx, operationID); err != nil || ok {
		t.Fatalf("GetInterrupt after clear ok:%v err:%v", ok, err)
	}

	length, err := store.AppendQueuedMessage(ctx, operationID, []byte(`{"content":"second"}`))
	if err != nil || length != 1 {
		t.Fatalf("AppendQueuedMessage 1 = %d err=%v", length, err)
	}
	length, err = store.AppendQueuedMessage(ctx, operationID, []byte(`{"content":"third"}`))
	if err != nil || length != 2 {
		t.Fatalf("AppendQueuedMessage 2 = %d err=%v", length, err)
	}
	items, err := store.DrainQueuedMessages(ctx, operationID)
	if err != nil || len(items) != 2 || string(items[0]) != `{"content":"second"}` || string(items[1]) != `{"content":"third"}` {
		t.Fatalf("DrainQueuedMessages = %q err=%v", items, err)
	}
	items, err = store.DrainQueuedMessages(ctx, operationID)
	if err != nil || len(items) != 0 {
		t.Fatalf("DrainQueuedMessages second = %q err=%v", items, err)
	}
}

func TestAgentStateManagerUnavailable(t *testing.T) {
	store := agentstate.New(nil)
	if _, _, err := store.LoadState(context.Background(), "op"); err != agentstate.ErrUnavailable {
		t.Fatalf("LoadState err = %v, want ErrUnavailable", err)
	}
}
