package agentabort_test

import (
	"context"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/platform/redis/agentabort"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestAbortPubSubPublishAndSubscribe(t *testing.T) {
	env := redistest.NewEnv(t)
	store := agentabort.New(env.Manager)
	ctx := context.Background()
	operationID := "op_abort_1"

	sub, err := store.Subscribe(ctx, operationID)
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	defer func() { _ = sub.Close() }()

	waitCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	received := make(chan agentabort.Signal, 1)
	errCh := make(chan error, 1)
	go func() {
		signal, waitErr := sub.Wait(waitCtx)
		if waitErr != nil {
			errCh <- waitErr
			return
		}
		received <- signal
	}()

	// Give the subscription a moment to settle before publishing.
	time.Sleep(50 * time.Millisecond)
	canResume := true
	subscribers, err := store.Publish(ctx, agentabort.Signal{
		OperationID: operationID,
		Reason:      "user_abort",
		CanResume:   &canResume,
		RequestedAt: time.Now().UTC(),
		Metadata:    map[string]any{"source": "api"},
	})
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if subscribers < 1 {
		t.Fatalf("Publish subscribers = %d, want >= 1", subscribers)
	}
	select {
	case signal := <-received:
		if signal.OperationID != operationID || signal.Reason != "user_abort" ||
			signal.CanResume == nil || !*signal.CanResume ||
			signal.Metadata["source"] != "api" {
			t.Fatalf("signal = %+v", signal)
		}
	case waitErr := <-errCh:
		t.Fatalf("Wait: %v", waitErr)
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for abort signal")
	}
	if store.SubscribeChannel(operationID) != env.Prefix+":"+agentabort.ChannelName(operationID) {
		t.Fatalf("SubscribeChannel = %q", store.SubscribeChannel(operationID))
	}
}
