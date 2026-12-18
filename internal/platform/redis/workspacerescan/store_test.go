package workspacerescan_test

import (
	"context"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/workspacerescan"
)

func TestWorkspaceRescanClaimAndFallback(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := workspacerescan.New(env.Manager)

	personal := workspacerescan.Scope{
		UserID:   "u1",
		DeviceID: "dev1",
		CWD:      "/home/dev/project",
	}
	if !store.Claim(ctx, personal) {
		t.Fatalf("expected first claim to succeed")
	}
	if store.Claim(ctx, personal) {
		t.Fatalf("expected second claim within 45s to fail")
	}

	// Verify exact key with "personal" pool and 45s TTL.
	physKey := env.FullKey(platformredis.ScopeSendPathCache, "workspace_rescan_claim:v1:u1:personal:dev1:/home/dev/project")
	ttl, err := env.Raw.PTTL(ctx, physKey).Result()
	if err != nil || ttl < 40*time.Second || ttl > workspacerescan.ClaimTTL {
		t.Fatalf("unexpected TTL %v (err=%v)", ttl, err)
	}

	// Distinct workspace pool gets its own claim.
	ws := workspacerescan.Scope{
		UserID:      "u1",
		WorkspaceID: "ws_7",
		DeviceID:    "dev1",
		CWD:         "/home/dev/project",
	}
	if !store.Claim(ctx, ws) {
		t.Fatalf("expected workspace-scoped claim to succeed independently")
	}

	// Disabled Redis degrades to process-local claim and expires after 45s.
	disabledMgr := platformredis.NewManager(platformredis.Config{Disabled: true, Clock: env.Clock})
	disabled := workspacerescan.New(disabledMgr)
	if !disabled.Claim(ctx, personal) {
		t.Fatalf("expected first local claim to succeed")
	}
	if disabled.Claim(ctx, personal) {
		t.Fatalf("expected duplicate local claim to fail")
	}
	env.Clock.Advance(workspacerescan.ClaimTTL + time.Second)
	if !disabled.Claim(ctx, personal) {
		t.Fatalf("expected local claim after 45s expiry to succeed")
	}
}
