package linear_test

import (
	"context"
	"strings"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/linear"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestLinearIssueAndConsumeOAuthState(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := linear.New(env.Manager)

	ws := "ws_123"
	state, ok, err := store.IssueOAuthState(ctx, linear.OAuthStateInput{
		LobeUserID:  "user_1",
		ReturnTo:    "/settings/integrations",
		WorkspaceID: &ws,
	})
	if err != nil || !ok || state == "" || strings.Contains(state, "-") {
		t.Fatalf("unexpected issued state: (%q, %v, %v)", state, ok, err)
	}

	// Verify key template and 600s TTL.
	physKey := env.FullKey(platformredis.ScopeIntegrations, "linear_oauth_state:v1:"+state)
	ttl, err := env.Raw.TTL(ctx, physKey).Result()
	if err != nil || ttl < 550*time.Second || ttl > linear.OAuthStateTTL {
		t.Fatalf("unexpected TTL %v (err=%v)", ttl, err)
	}

	// First consume succeeds and deletes key.
	got, ok, err := store.ConsumeOAuthState(ctx, state)
	if err != nil || !ok || got == nil {
		t.Fatalf("first consume failed: (%+v, %v, %v)", got, ok, err)
	}
	if got.LobeUserID != "user_1" || got.ReturnTo != "/settings/integrations" || got.WorkspaceID == nil || *got.WorkspaceID != ws || got.TS != env.Clock.Now().UnixMilli() {
		t.Fatalf("unexpected payload: %+v", got)
	}

	// Replay returns (nil, false, nil).
	got2, ok2, err2 := store.ConsumeOAuthState(ctx, state)
	if err2 != nil || ok2 || got2 != nil {
		t.Fatalf("expected second consume to miss, got (%+v, %v, %v)", got2, ok2, err2)
	}

	// Malformed JSON is deleted and returns (nil, false, nil).
	badKey := env.FullKey(platformredis.ScopeIntegrations, linear.OAuthStateKey("corrupt-state"))
	if err := env.Raw.Set(ctx, badKey, "{bad", time.Minute).Err(); err != nil {
		t.Fatalf("seed corrupt: %v", err)
	}
	gotBad, okBad, errBad := store.ConsumeOAuthState(ctx, "corrupt-state")
	if errBad != nil || okBad || gotBad != nil {
		t.Fatalf("expected corrupt consume to return miss, got (%+v, %v, %v)", gotBad, okBad, errBad)
	}
	if exists, err := env.Raw.Exists(ctx, badKey).Result(); err != nil || exists != 0 {
		t.Fatalf("expected corrupt key to be deleted, exists=%d err=%v", exists, err)
	}

	// Disabled Redis returns ok=false, err=nil.
	disabled := linear.New(platformredis.NewManager(platformredis.Config{Disabled: true}))
	if _, ok, err := disabled.IssueOAuthState(ctx, linear.OAuthStateInput{LobeUserID: "u1"}); err != nil || ok {
		t.Fatalf("expected disabled IssueOAuthState to return ok=false, got (%v, %v)", ok, err)
	}
}
