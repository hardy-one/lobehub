package tweets_test

import (
	"context"
	"errors"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/tweets"
)

func TestTweetsRememberHitNullAndErrors(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := tweets.New(env.Manager)

	type tweetPayload struct {
		Author string `json:"author"`
		Text   string `json:"text"`
	}

	// 1. Non-null tweet cached for 30m wrapped as {"tweet":{...}}.
	calls := 0
	fetchHit := func(context.Context) (*tweetPayload, error) {
		calls++
		return &tweetPayload{Author: "lobehub", Text: "hello"}, nil
	}
	t1, err := tweets.Remember(ctx, store, "1001", fetchHit)
	if err != nil || t1 == nil || t1.Author != "lobehub" || calls != 1 {
		t.Fatalf("first read: (%+v, %v) calls=%d", t1, err, calls)
	}
	t2, err := tweets.Remember(ctx, store, "1001", fetchHit)
	if err != nil || t2 == nil || t2.Text != "hello" || calls != 1 {
		t.Fatalf("cached read: (%+v, %v) calls=%d", t2, err, calls)
	}
	physHit := env.FullKey(platformredis.ScopeIntegrations, "tweet:v1:1001")
	ttl, err := env.Raw.PTTL(ctx, physHit).Result()
	if err != nil || ttl < 29*time.Minute || ttl > tweets.TTL {
		t.Fatalf("unexpected TTL %v (err=%v)", ttl, err)
	}

	// 2. Nil (deleted/protected tweet) IS cached as {"tweet":null} so fetch runs only once.
	nullCalls := 0
	fetchNull := func(context.Context) (*tweetPayload, error) {
		nullCalls++
		return nil, nil
	}
	n1, err := tweets.Remember(ctx, store, "1002", fetchNull)
	if err != nil || n1 != nil || nullCalls != 1 {
		t.Fatalf("first null read: (%+v, %v) calls=%d", n1, err, nullCalls)
	}
	n2, err := tweets.Remember(ctx, store, "1002", fetchNull)
	if err != nil || n2 != nil || nullCalls != 1 {
		t.Fatalf("second null read should hit cache: (%+v, %v) calls=%d", n2, err, nullCalls)
	}
	rawNull, err := env.Raw.Get(ctx, env.FullKey(platformredis.ScopeIntegrations, "tweet:v1:1002")).Result()
	if err != nil || rawNull != `{"tweet":null}` {
		t.Fatalf("expected wire format {\"tweet\":null}, got (%q, %v)", rawNull, err)
	}

	// 3. Error from read is NOT cached.
	boom := errors.New("x api 503")
	if _, err := tweets.Remember(ctx, store, "1003", func(context.Context) (*tweetPayload, error) {
		return nil, boom
	}); !errors.Is(err, boom) {
		t.Fatalf("expected boom error, got %v", err)
	}
	if exists, err := env.Raw.Exists(ctx, env.FullKey(platformredis.ScopeIntegrations, "tweet:v1:1003")).Result(); err != nil || exists != 0 {
		t.Fatalf("error result must not be cached: exists=%d err=%v", exists, err)
	}
}
