package llmrelay_test

import (
	"context"
	"errors"
	"testing"
	"time"

	platformrelay "github.com/hardy-one/lobehub-native/internal/platform/redis/llmrelay"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestStoreClaimCancelAndStream(t *testing.T) {
	env := redistest.NewEnv(t)
	store, err := platformrelay.NewStore(env.Manager)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	ctx := context.Background()
	callID := "op:1:gen:1"
	if err := store.PrepareCall(ctx, callID, "user_1", []byte(`{"model":"local"}`), time.Minute); err != nil {
		t.Fatalf("PrepareCall: %v", err)
	}
	payload, owner, err := store.LoadPayload(ctx, callID)
	if err != nil || owner != "user_1" || string(payload) != `{"model":"local"}` {
		t.Fatalf("LoadPayload = %q %q %v", payload, owner, err)
	}
	ack, err := store.Append(ctx, callID, "client-a", 1, []byte(`{"seq":1}`))
	if err != nil || ack.AckSeq != 1 || ack.Cancel {
		t.Fatalf("Append client-a = %+v, %v", ack, err)
	}
	if _, err := store.Append(ctx, callID, "client-b", 1, []byte(`{}`)); !errors.Is(err, platformrelay.ErrClaimed) {
		t.Fatalf("second client err = %v, want ErrClaimed", err)
	}
	if err := env.Raw.Set(
		ctx,
		env.RuntimeFullKey("llm_relay:cancel:"+callID),
		"1",
		time.Minute,
	).Err(); err != nil {
		t.Fatalf("seed cancel marker: %v", err)
	}
	ack, err = store.Append(ctx, callID, "client-a", 2, []byte(`{"seq":2}`))
	if err != nil || !ack.Cancel || ack.AckSeq != 2 {
		t.Fatalf("cancelled Append = %+v, %v", ack, err)
	}
	entries, err := env.Raw.XRange(
		ctx,
		env.RuntimeFullKey("llm_relay:stream:"+callID),
		"-",
		"+",
	).Result()
	if err != nil || len(entries) != 2 {
		t.Fatalf("relay stream = %d entries, %v", len(entries), err)
	}
}

func TestStoreClosedCall(t *testing.T) {
	env := redistest.NewEnv(t)
	store, err := platformrelay.NewStore(env.Manager)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if _, _, err := store.LoadPayload(context.Background(), "missing"); !errors.Is(err, platformrelay.ErrClosed) {
		t.Fatalf("Load missing err = %v, want ErrClosed", err)
	}
}
