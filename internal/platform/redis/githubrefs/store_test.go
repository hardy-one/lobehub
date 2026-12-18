package githubrefs_test

import (
	"context"
	"errors"
	"testing"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/githubrefs"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestGitHubRefsRememberRecordAndRace(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := githubrefs.New(env.Manager)

	ref := githubrefs.Ref{Owner: "LobeHub", Repo: "Skills", Branch: "main"}
	calls := 0
	sha1, err := store.Remember(ctx, ref, func(context.Context) (string, error) {
		calls++
		return "aaaa1111", nil
	})
	if err != nil || sha1 != "aaaa1111" || calls != 1 {
		t.Fatalf("first Remember: sha=%q err=%v calls=%d", sha1, err, calls)
	}

	// Case-insensitive owner/repo hits the same cached key.
	sha2, err := store.Remember(ctx, githubrefs.Ref{Owner: "lobehub", Repo: "skills", Branch: "main"}, func(context.Context) (string, error) {
		calls++
		return "bbbb2222", nil
	})
	if err != nil || sha2 != "aaaa1111" || calls != 1 {
		t.Fatalf("cached Remember: sha=%q err=%v calls=%d", sha2, err, calls)
	}

	// Verify lowercase key template and 5m TTL.
	physKey := env.FullKey(platformredis.ScopeIntegrations, "github_ref_commit:v1:lobehub/skills:main")
	ttl, err := env.Raw.PTTL(ctx, physKey).Result()
	if err != nil || ttl <= 0 || ttl > githubrefs.TTL {
		t.Fatalf("unexpected TTL %v (err=%v)", ttl, err)
	}

	// Record overwrites existing value.
	store.Record(ctx, ref, "cccc3333")
	sha3, err := store.Remember(ctx, ref, func(context.Context) (string, error) {
		calls++
		return "dddd4444", nil
	})
	if err != nil || sha3 != "cccc3333" || calls != 1 {
		t.Fatalf("after Record: sha=%q err=%v calls=%d", sha3, err, calls)
	}

	// Concurrent Record during Remember's resolve: SET NX loses and returns the recorded commit.
	raceRef := githubrefs.Ref{Owner: "Org", Repo: "Repo", Branch: "dev"}
	raced, err := store.Remember(ctx, raceRef, func(ctx context.Context) (string, error) {
		store.Record(ctx, raceRef, "newer-from-import")
		return "older-from-github", nil
	})
	if err != nil || raced != "newer-from-import" {
		t.Fatalf("expected SET NX race to return recorded commit, got (%q, %v)", raced, err)
	}

	// Resolve error propagates without caching.
	boom := errors.New("github 403")
	errRef := githubrefs.Ref{Owner: "org", Repo: "err", Branch: "main"}
	if _, err := store.Remember(ctx, errRef, func(context.Context) (string, error) {
		return "", boom
	}); !errors.Is(err, boom) {
		t.Fatalf("expected boom error, got %v", err)
	}
}
