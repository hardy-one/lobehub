package kernel_test

import (
	"context"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func TestActorContextContextPropagation(t *testing.T) {
	if _, ok := kernel.ActorContextFrom(context.Background()); ok {
		t.Fatal("empty context must not carry an actor")
	}
	if _, ok := kernel.ActorContextFrom(nil); ok {
		t.Fatal("nil context must not carry an actor")
	}
	if ctx := kernel.WithActorContext(context.Background(), nil); ctx == nil {
		t.Fatal("WithActorContext(nil actor) dropped the context")
	} else if _, ok := kernel.ActorContextFrom(ctx); ok {
		t.Fatal("WithActorContext(nil actor) must not inject an actor")
	}

	principal, err := kernel.NewBrowserSessionPrincipal("user_1", "ws_1")
	if err != nil {
		t.Fatalf("NewBrowserSessionPrincipal: %v", err)
	}
	actor, err := kernel.NewActorContext(principal)
	if err != nil {
		t.Fatalf("NewActorContext: %v", err)
	}
	ctx := kernel.WithActorContext(context.Background(), actor)
	got, ok := kernel.ActorContextFrom(ctx)
	if !ok || got != actor {
		t.Fatalf("ActorContextFrom = (%v, %v), want injected actor", got, ok)
	}
	if got.UserID() != "user_1" || got.WorkspaceID() != "ws_1" {
		t.Fatalf("actor = user %q workspace %q", got.UserID(), got.WorkspaceID())
	}
	// The key type is unexported, so a plain string key cannot spoof it.
	spoofed := context.WithValue(context.Background(), "actor", actor)
	if _, ok := kernel.ActorContextFrom(spoofed); ok {
		t.Fatal("plain string context key spoofed the actor context")
	}
}
