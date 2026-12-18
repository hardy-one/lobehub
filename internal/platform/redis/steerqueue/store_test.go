package steerqueue_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/steerqueue"
)

func boolPtr(v bool) *bool { return &v }

func entryIDs(entries []steerqueue.Entry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.ID
	}
	return out
}

func assertIDs(t *testing.T, got []steerqueue.Entry, want ...string) {
	t.Helper()
	ids := entryIDs(got)
	if len(ids) != len(want) {
		t.Fatalf("ids = %v, want %v", ids, want)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("ids = %v, want %v", ids, want)
		}
	}
}

func TestSteerQueueRealRedis(t *testing.T) {
	ctx := context.Background()

	t.Run("append idempotency, max entries, taken rejection, drain/renew/settle", func(t *testing.T) {
		env := redistest.NewEnv(t)
		q := steerqueue.New(env.Manager)
		scope := steerqueue.Scope{UserID: "u1", TopicID: "tpc-1"}

		// Append + idempotent retry.
		res, err := q.Append(ctx, scope, steerqueue.Entry{ID: "e1", CreatedAt: 1}, "op-1")
		if err != nil || res.Status != steerqueue.AppendQueued || res.Length != 1 {
			t.Fatalf("append e1: %+v err=%v", res, err)
		}
		resDup, err := q.Append(ctx, scope, steerqueue.Entry{ID: "e1", CreatedAt: 1}, "op-1")
		if err != nil || resDup.Status != steerqueue.AppendQueued || resDup.Length != 1 {
			t.Fatalf("idempotent append e1: %+v err=%v", resDup, err)
		}

		// Drain moves to drained batch & records in taken set.
		drained, err := q.Drain(ctx, scope, "op-1", nil, "drain-1")
		if err != nil {
			t.Fatalf("drain: %v", err)
		}
		assertIDs(t, drained, "e1")

		// Same drainId retry returns the same batch idempotently.
		drainedRetry, err := q.Drain(ctx, scope, "op-1", nil, "drain-1")
		if err != nil {
			t.Fatalf("drain retry: %v", err)
		}
		assertIDs(t, drainedRetry, "e1")

		// Retrying append of an already-taken id returns AppendTaken (-2).
		takenRes, err := q.Append(ctx, scope, steerqueue.Entry{ID: "e1", CreatedAt: 1}, "op-1")
		if err != nil || takenRes.Status != steerqueue.AppendTaken {
			t.Fatalf("expected AppendTaken, got %+v err=%v", takenRes, err)
		}

		// Renew extends batch expiry.
		drainedKey := env.FullKey(platformredis.ScopeAgentSteer, steerqueue.DrainedFollowUpsKey(scope))
		batchBefore, _ := env.Raw.HGet(ctx, drainedKey, "drain-1").Result()
		expBefore, _ := strconv.ParseInt(strings.Split(batchBefore, string(rune(30)))[0], 10, 64)

		env.Clock.Advance(2 * time.Second)
		renewed, err := q.Renew(ctx, scope, "drain-1")
		if err != nil || !renewed {
			t.Fatalf("renew: (%v, %v)", renewed, err)
		}
		batchAfter, _ := env.Raw.HGet(ctx, drainedKey, "drain-1").Result()
		expAfter, _ := strconv.ParseInt(strings.Split(batchAfter, string(rune(30)))[0], 10, 64)
		if expAfter <= expBefore {
			t.Fatalf("expected renewed expiry %d > %d", expAfter, expBefore)
		}

		// MaxEntries counts both waiting and in-flight drained entries (1 already in-flight).
		for i := 2; i <= steerqueue.MaxEntries; i++ {
			r, err := q.Append(ctx, scope, steerqueue.Entry{ID: fmt.Sprintf("e%d", i), CreatedAt: int64(i)}, "op-1")
			if err != nil || r.Status != steerqueue.AppendQueued {
				t.Fatalf("append e%d: %+v err=%v", i, r, err)
			}
		}
		fullRes, err := q.Append(ctx, scope, steerqueue.Entry{ID: "overflow", CreatedAt: 99}, "op-1")
		if err != nil || fullRes.Status != steerqueue.AppendFull {
			t.Fatalf("expected AppendFull at %d entries, got %+v err=%v", steerqueue.MaxEntries, fullRes, err)
		}

		// Settle acknowledges batch; subsequent renew returns false.
		if err := q.Settle(ctx, scope, "drain-1"); err != nil {
			t.Fatalf("settle: %v", err)
		}
		renewedAfter, err := q.Renew(ctx, scope, "drain-1")
		if err != nil || renewedAfter {
			t.Fatalf("expected renew=false after settle, got (%v, %v)", renewedAfter, err)
		}
	})

	t.Run("join-only entries, settle returns, lapsed batch reclaim, peek/length/snapshot/entryState/remove", func(t *testing.T) {
		env := redistest.NewEnv(t)
		q := steerqueue.New(env.Manager)
		scope := steerqueue.Scope{UserID: "u1", TopicID: "tpc-2", ThreadID: "thd-9"}

		steer := steerqueue.Entry{ID: "steer", CreatedAt: 1, JoinOnly: true}
		typed := steerqueue.Entry{ID: "typed", CreatedAt: 2}
		later := steerqueue.Entry{ID: "later", CreatedAt: 3}
		other := steerqueue.Entry{ID: "other", CreatedAt: 4}

		_, _ = q.Append(ctx, scope, steer, "op-1")
		_, _ = q.Append(ctx, scope, typed, "op-1")

		// BoundOperations excludes join-only held entries from OperationIDs but counts them in Total.
		bound, err := q.BoundOperations(ctx, scope)
		if err != nil || bound.Total != 2 || len(bound.OperationIDs) != 1 || bound.OperationIDs[0] != "op-1" {
			t.Fatalf("unexpected bound ops: %+v err=%v", bound, err)
		}

		// Drain with IncludeJoinOnly=false takes only typed.
		got, err := q.Drain(ctx, scope, "op-1", nil, "hand-back", steerqueue.DrainOptions{IncludeJoinOnly: boolPtr(false)})
		if err != nil {
			t.Fatalf("drain hand-back: %v", err)
		}
		assertIDs(t, got, "typed")

		// Successor draining with op-1 in endedOperationIDs does NOT take join-only steer.
		succ, err := q.Drain(ctx, scope, "op-2", []string{"op-1"}, "successor")
		if err != nil {
			t.Fatalf("drain successor: %v", err)
		}
		assertIDs(t, succ)

		// Settle hand-back returning typed makes typed unbound.
		if err := q.Settle(ctx, scope, "hand-back", "typed"); err != nil {
			t.Fatalf("settle return: %v", err)
		}

		// Drain both with op-1 (IncludeJoinOnly default true).
		both, err := q.Drain(ctx, scope, "op-1", nil, "inject")
		if err != nil {
			t.Fatalf("drain inject: %v", err)
		}
		assertIDs(t, both, "typed", "steer")

		// Add later (op-1) and other (op-2).
		_, _ = q.Append(ctx, scope, later, "op-1")
		_, _ = q.Append(ctx, scope, other, "op-2")

		// While inject batch is leased, snapshot reports waiting vs delivering.
		snap, err := q.Snapshot(ctx, scope)
		if err != nil {
			t.Fatalf("snapshot: %v", err)
		}
		assertIDs(t, snap.Waiting, "later", "other")
		assertIDs(t, snap.Delivering, "typed", "steer")

		// EntryState checks.
		st, ok, err := q.EntryState(ctx, scope, "steer", false)
		if err != nil || !ok || st != steerqueue.EntryStateDelivering {
			t.Fatalf("expected steer delivering, got (%q, %v, %v)", st, ok, err)
		}
		st, ok, err = q.EntryState(ctx, scope, "later", false)
		if err != nil || !ok || st != steerqueue.EntryStateQueued {
			t.Fatalf("expected later queued, got (%q, %v, %v)", st, ok, err)
		}
		st, ok, err = q.EntryState(ctx, scope, "missing", false)
		if err != nil || !ok || st != steerqueue.EntryStateAbsent {
			t.Fatalf("expected missing absent, got (%q, %v, %v)", st, ok, err)
		}

		// Advance clock past 5m processing lease -> inject batch lapses!
		env.Clock.Advance(steerqueue.ProcessingLease + time.Second)

		// Length/Peek see lapsed batch: typed is unbound (anyone's), steer stays held by op-1.
		lenOp2, _ := q.Length(ctx, scope, "op-2")
		lenOp1, _ := q.Length(ctx, scope, "op-1")
		if lenOp2 != 2 || lenOp1 != 3 {
			t.Fatalf("expected lengths op-2=2 op-1=3, got op-2=%d op-1=%d", lenOp2, lenOp1)
		}
		peekOp2, _ := q.Peek(ctx, scope, "op-2")
		assertIDs(t, peekOp2, "typed", "other")
		peekOp1, _ := q.Peek(ctx, scope, "op-1")
		assertIDs(t, peekOp1, "typed", "steer", "later")

		// EntryState with remove=true reclaims lapsed batch first, then removes steer.
		st, ok, err = q.EntryState(ctx, scope, "steer", true)
		if err != nil || !ok || st != steerqueue.EntryStateRemoved {
			t.Fatalf("expected steer removed after lapse, got (%q, %v, %v)", st, ok, err)
		}

		// Remove waiting entry vs missing entry.
		removed, err := q.Remove(ctx, scope, "later")
		if err != nil || !removed {
			t.Fatalf("expected Remove(later)=true, got (%v, %v)", removed, err)
		}
		removedAgain, err := q.Remove(ctx, scope, "later")
		if err != nil || removedAgain {
			t.Fatalf("expected second Remove(later)=false, got (%v, %v)", removedAgain, err)
		}

		// List remaining waiting entries.
		remaining, err := q.List(ctx, scope)
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		assertIDs(t, remaining, "typed", "other")
	})

	t.Run("hetero deliveries and seal/unseal", func(t *testing.T) {
		env := redistest.NewEnv(t)
		q := steerqueue.New(env.Manager)

		if err := q.PutHeteroDelivery(ctx, "op-h1", "msg-1", map[string]string{"drainId": "d1"}); err != nil {
			t.Fatalf("PutHeteroDelivery: %v", err)
		}
		if err := q.PutHeteroDelivery(ctx, "op-h1", "msg-2", map[string]string{"drainId": "d2"}); err != nil {
			t.Fatalf("PutHeteroDelivery: %v", err)
		}

		list, err := q.ListHeteroDeliveries(ctx, "op-h1")
		if err != nil || len(list) != 2 {
			t.Fatalf("ListHeteroDeliveries: %v err=%v", list, err)
		}
		var d1 map[string]string
		if err := json.Unmarshal(list["msg-1"], &d1); err != nil || d1["drainId"] != "d1" {
			t.Fatalf("unexpected msg-1 payload: %s", list["msg-1"])
		}
		ttl, _ := env.Raw.TTL(ctx, env.FullKey(platformredis.ScopeAgentSteer, steerqueue.HeteroDeliveriesKey("op-h1"))).Result()
		if ttl <= 0 {
			t.Fatalf("expected positive TTL on hetero_deliveries, got %v", ttl)
		}

		if err := q.RemoveHeteroDelivery(ctx, "op-h1", "msg-1"); err != nil {
			t.Fatalf("RemoveHeteroDelivery: %v", err)
		}
		list2, _ := q.ListHeteroDeliveries(ctx, "op-h1")
		if len(list2) != 1 || list2["msg-2"] == nil {
			t.Fatalf("expected only msg-2 left, got %v", list2)
		}

		// Seal / Unseal / IsSealed.
		sealed, known, err := q.IsSealed(ctx, "op-s1")
		if err != nil || !known || sealed {
			t.Fatalf("expected unsealed initially, got (%v, %v, %v)", sealed, known, err)
		}
		if err := q.Seal(ctx, "op-s1"); err != nil {
			t.Fatalf("Seal: %v", err)
		}
		sealed, known, err = q.IsSealed(ctx, "op-s1")
		if err != nil || !known || !sealed {
			t.Fatalf("expected sealed=true, got (%v, %v, %v)", sealed, known, err)
		}
		if err := q.Unseal(ctx, "op-s1"); err != nil {
			t.Fatalf("Unseal: %v", err)
		}
		sealed, known, err = q.IsSealed(ctx, "op-s1")
		if err != nil || !known || sealed {
			t.Fatalf("expected sealed=false after unseal, got (%v, %v, %v)", sealed, known, err)
		}
	})

	t.Run("unavailable semantics", func(t *testing.T) {
		disabled := steerqueue.New(platformredis.NewManager(platformredis.Config{Disabled: true}))
		scope := steerqueue.Scope{UserID: "u1", TopicID: "tpc-1"}

		res, err := disabled.Append(ctx, scope, steerqueue.Entry{ID: "e1", CreatedAt: 1}, "op-1")
		if err != nil || res.Status != steerqueue.AppendUnavailable {
			t.Fatalf("expected AppendUnavailable, got (%+v, %v)", res, err)
		}
		var unavail *steerqueue.UnavailableError
		if _, err := disabled.Drain(ctx, scope, "op-1", nil, "d1"); !errors.As(err, &unavail) {
			t.Fatalf("expected UnavailableError on Drain, got %v", err)
		}
		if err := disabled.Settle(ctx, scope, "d1"); !errors.As(err, &unavail) {
			t.Fatalf("expected UnavailableError on Settle, got %v", err)
		}
		if _, err := disabled.Renew(ctx, scope, "d1"); !errors.As(err, &unavail) {
			t.Fatalf("expected UnavailableError on Renew, got %v", err)
		}
		if _, err := disabled.Snapshot(ctx, scope); !errors.As(err, &unavail) {
			t.Fatalf("expected UnavailableError on Snapshot, got %v", err)
		}
		if _, known, err := disabled.IsSealed(ctx, "op-1"); err != nil || known {
			t.Fatalf("expected known=false on disabled IsSealed")
		}
		if _, known, err := disabled.EntryState(ctx, scope, "e1", false); err != nil || known {
			t.Fatalf("expected known=false on disabled EntryState")
		}
	})
}
