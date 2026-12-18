package botwake_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/botwake"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func strPtr(s string) *string { return &s }

func TestBotWakeRealRedis(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := botwake.New(env.Manager)

	t.Run("channel fields, bot spoke window isolation, silent wakes, wake author, stand down, owner spoke", func(t *testing.T) {
		keys := []string{"discord:app:g:c1", "discord:app:g:c1:t1"}
		store.RecordWakeAuthor(ctx, keys[1], "u1")
		store.RecordBotSpoke(ctx, keys, 1_000, 300_000)

		ch, ok := store.ReadChannel(ctx, keys)
		if !ok || ch == nil || ch.BotLastSpokeAt == nil || *ch.BotLastSpokeAt != 1_000 ||
			ch.FollowupUntil == nil || *ch.FollowupUntil != 301_000 ||
			ch.FollowupAuthorID == nil || *ch.FollowupAuthorID != "u1" || ch.SilentWakes != 0 {
			t.Fatalf("unexpected merged channel: %+v ok=%v", ch, ok)
		}
		// Parent channel alone must NOT have followupUntil.
		parentOnly, ok := store.ReadChannel(ctx, []string{keys[0]})
		if !ok || parentOnly.FollowupUntil != nil {
			t.Fatalf("parent channel should not get thread followup window: %+v", parentOnly)
		}

		// Silent wakes increment on all keys and reset on RecordBotSpoke.
		if n, ok := store.RecordSilentWake(ctx, keys); !ok || n != 1 {
			t.Fatalf("silent wake 1: (%d, %v)", n, ok)
		}
		if n, ok := store.RecordSilentWake(ctx, keys); !ok || n != 2 {
			t.Fatalf("silent wake 2: (%d, %v)", n, ok)
		}
		store.RecordBotSpoke(ctx, keys, 5_000, 60_000)
		chAfter, _ := store.ReadChannel(ctx, keys)
		if chAfter.SilentWakes != 0 {
			t.Fatalf("expected silentWakes reset to 0, got %d", chAfter.SilentWakes)
		}

		// StandDown and OwnerSpoke.
		store.RecordStandDown(ctx, keys[1], 1_801_000)
		store.RecordOwnerSpoke(ctx, keys, 9_000)
		ch2, _ := store.ReadChannel(ctx, keys)
		if ch2.StandDownUntil == nil || *ch2.StandDownUntil != 1_801_000 || ch2.OwnerLastSpokeAt == nil || *ch2.OwnerLastSpokeAt != 9_000 {
			t.Fatalf("unexpected standDown/ownerSpoke: %+v", ch2)
		}
	})

	t.Run("classifier calls, initiation, and edit wake claim/engage", func(t *testing.T) {
		c1, ok := store.CountClassifierCall(ctx, "app-x", "2026-10-24T06")
		c2, _ := store.CountClassifierCall(ctx, "app-x", "2026-10-24T06")
		c3, _ := store.CountClassifierCall(ctx, "app-x", "2026-10-24T07")
		if !ok || c1 != 1 || c2 != 2 || c3 != 1 {
			t.Fatalf("unexpected classifier counts: %d, %d, %d", c1, c2, c3)
		}

		store.RememberInitiation(ctx, "app-x", "m1", "duty:triage")
		if v, ok := store.ReadInitiation(ctx, "app-x", "m1"); !ok || v != "duty:triage" {
			t.Fatalf("unexpected initiation: (%q, %v)", v, ok)
		}

		if !store.ClaimEditWake(ctx, "app-x", "fresh") {
			t.Fatalf("first ClaimEditWake must win")
		}
		if store.ClaimEditWake(ctx, "app-x", "fresh") {
			t.Fatalf("second ClaimEditWake must fail")
		}
		if !store.ClaimEditWake(ctx, "other-app", "fresh") {
			t.Fatalf("different app must be independent")
		}
		store.MarkEditWakeEngaged(ctx, "app-x", []string{"answered", "answered", "merged"})
		if store.ClaimEditWake(ctx, "app-x", "answered") || store.ClaimEditWake(ctx, "app-x", "merged") {
			t.Fatalf("engaged messages must not be claimable")
		}
	})

	t.Run("conversation log ordering, dedup, 200-cap, junk resilience", func(t *testing.T) {
		mkLine := func(n int) botwake.ConversationLine {
			return botwake.ConversationLine{
				At:         int64(n) * 1_000,
				AuthorID:   strPtr(fmt.Sprintf("u%d", n%3)),
				AuthorName: strPtr(fmt.Sprintf("User %d", n%3)),
				ID:         fmt.Sprintf("m%d", n),
				IsBot:      false,
				Text:       fmt.Sprintf("message %d", n),
			}
		}

		key := "discord:g:log1"
		store.RememberMessages(ctx, []string{key}, []botwake.ConversationLine{mkLine(3), mkLine(1), mkLine(2), mkLine(4)})
		// Dedup duplicate m2.
		store.RememberMessages(ctx, []string{key}, []botwake.ConversationLine{mkLine(2)})

		recent, ok := store.ReadRecentMessages(ctx, key, 10, "m4")
		if !ok || len(recent) != 3 || recent[0].ID != "m1" || recent[1].ID != "m2" || recent[2].ID != "m3" {
			t.Fatalf("unexpected recent messages: %+v ok=%v", recent, ok)
		}

		// 200-line cap.
		capKey := "discord:g:log-cap"
		batch := make([]botwake.ConversationLine, 215)
		for i := range batch {
			batch[i] = mkLine(i + 1)
		}
		store.RememberMessages(ctx, []string{capKey}, batch)
		all, ok := store.ReadRecentMessages(ctx, capKey, 500, "")
		if !ok || len(all) != 200 || all[0].ID != "m16" || all[199].ID != "m215" {
			t.Fatalf("expected 200 lines m16..m215, got len=%d first=%v last=%v", len(all), all[0].ID, all[len(all)-1].ID)
		}

		// Malformed member is ignored.
		junkKey := "discord:g:junk"
		rawLogKey := env.FullKey(platformredis.ScopeBotWake, botwake.ConversationLogKey(junkKey))
		_ = env.Raw.ZAdd(ctx, rawLogKey, goredis.Z{Score: 1, Member: "not json"}).Err()
		store.RememberMessages(ctx, []string{junkKey}, []botwake.ConversationLine{mkLine(2)})
		clean, ok := store.ReadRecentMessages(ctx, junkKey, 5, "")
		if !ok || len(clean) != 1 || clean[0].ID != "m2" {
			t.Fatalf("expected junk ignored and m2 returned, got %+v ok=%v", clean, ok)
		}
	})

	t.Run("MutateScheduler serializes concurrent writers and degrades when lock held", func(t *testing.T) {
		type schedState struct {
			Count int `json:"count"`
		}

		var wg sync.WaitGroup
		const writers = 8
		results := make([]int, writers)
		for i := range writers {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				res, ok := botwake.MutateScheduler(ctx, store, "chan-serial", func(st *schedState) (schedState, int) {
					n := 1
					if st != nil {
						n = st.Count + 1
					}
					return schedState{Count: n}, n
				})
				if !ok {
					t.Errorf("writer %d failed to acquire scheduler lock", idx)
					return
				}
				results[idx] = res
			}(i)
		}
		wg.Wait()

		seen := make(map[int]bool)
		for _, r := range results {
			seen[r] = true
		}
		if len(seen) != writers {
			t.Fatalf("expected %d distinct serialized increments, got %v", writers, results)
		}

		// Lock held elsewhere -> MutateScheduler returns (_, false) without throwing.
		lockKey := env.FullKey(platformredis.ScopeBotWake, botwake.SchedulerLockKey("chan-locked"))
		_ = env.Raw.Set(ctx, lockKey, "someone-else", 5*time.Second).Err()
		shortCtx, cancel := context.WithTimeout(ctx, 120*time.Millisecond)
		defer cancel()
		if _, ok := botwake.MutateScheduler(shortCtx, store, "chan-locked", func(st *schedState) (schedState, string) {
			return schedState{Count: 1}, "ran"
		}); ok {
			t.Fatalf("expected ok=false when lock is held elsewhere")
		}
	})
}
