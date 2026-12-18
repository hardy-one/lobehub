package heterocontrol_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/heterocontrol"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func makeMsg(id, cmd string) heterocontrol.Message {
	return heterocontrol.Message{
		ID:        id,
		Command:   cmd,
		CreatedAt: 1,
		Params:    json.RawMessage(`{"taskId":"t-1"}`),
	}
}

func TestHeteroControlRealRedis(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	q := heterocontrol.New(env.Manager)

	t.Run("hands queued messages out FIFO then nil", func(t *testing.T) {
		op := "op-fifo"
		exp := env.Clock.Now().Add(time.Minute).UnixMilli()
		if err := q.Enqueue(ctx, op, makeMsg("c1", "test_command"), exp); err != nil {
			t.Fatalf("enqueue c1: %v", err)
		}
		if err := q.Enqueue(ctx, op, makeMsg("c2", "other"), exp); err != nil {
			t.Fatalf("enqueue c2: %v", err)
		}

		st, err := q.Read(ctx, op, "c1")
		if err != nil || st == nil || st.Status != heterocontrol.StatusPending {
			t.Fatalf("expected pending, got (%+v, %v)", st, err)
		}
		m1, err := q.Claim(ctx, op)
		if err != nil || m1 == nil || m1.ID != "c1" {
			t.Fatalf("expected c1, got (%+v, %v)", m1, err)
		}
		m2, err := q.Claim(ctx, op)
		if err != nil || m2 == nil || m2.ID != "c2" || m2.Command != "other" {
			t.Fatalf("expected c2, got (%+v, %v)", m2, err)
		}
		m3, err := q.Claim(ctx, op)
		if err != nil || m3 != nil {
			t.Fatalf("expected nil on empty queue, got (%+v, %v)", m3, err)
		}
	})

	t.Run("claims a message at most once under concurrency", func(t *testing.T) {
		op := "op-once"
		exp := env.Clock.Now().Add(time.Minute).UnixMilli()
		_ = q.Enqueue(ctx, op, makeMsg("c1", "stop"), exp)

		var wg sync.WaitGroup
		var mu sync.Mutex
		claimed := 0
		for range 5 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				m, err := q.Claim(ctx, op)
				if err == nil && m != nil {
					mu.Lock()
					claimed++
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		if claimed != 1 {
			t.Fatalf("expected exactly 1 claim winner, got %d", claimed)
		}
		st, _ := q.Read(ctx, op, "c1")
		if st == nil || st.Status != heterocontrol.StatusClaimed {
			t.Fatalf("expected claimed state, got %+v", st)
		}
	})

	t.Run("lazy expiry on Read and drop expired on Claim; claimed survives past expiry", func(t *testing.T) {
		op := "op-exp"
		now := env.Clock.Now()
		_ = q.Enqueue(ctx, op, makeMsg("c1", "a"), now.Add(time.Second).UnixMilli())
		_ = q.Enqueue(ctx, op, makeMsg("c2", "b"), now.Add(time.Minute).UnixMilli())
		_ = q.Enqueue(ctx, op, makeMsg("c3", "c"), now.Add(2*time.Second).UnixMilli())

		// Claim c3 before expiry? First advance 1s -> c1 expires, c2 claimed.
		env.Clock.Advance(time.Second)
		st1, _ := q.Read(ctx, op, "c1")
		if st1 == nil || st1.Status != heterocontrol.StatusExpired {
			t.Fatalf("expected c1 expired on Read, got %+v", st1)
		}
		got, _ := q.Claim(ctx, op)
		if got == nil || got.ID != "c2" {
			t.Fatalf("expected Claim to skip expired c1 and return c2, got %+v", got)
		}
		// Advance past c2 and c3 expiry: c2 stays claimed, c3 dropped on claim.
		env.Clock.Advance(2 * time.Minute)
		st2, _ := q.Read(ctx, op, "c2")
		if st2 == nil || st2.Status != heterocontrol.StatusClaimed {
			t.Fatalf("claimed message must stay claimed past expiry, got %+v", st2)
		}
		got2, _ := q.Claim(ctx, op)
		if got2 != nil {
			t.Fatalf("expected expired c3 dropped on Claim, got %+v", got2)
		}
		st3, _ := q.Read(ctx, op, "c3")
		if st3 == nil || st3.Status != heterocontrol.StatusExpired {
			t.Fatalf("expected c3 expired, got %+v", st3)
		}
		outcome, err := q.Report(ctx, op, "c3", heterocontrol.Report{Status: heterocontrol.StatusOK})
		if err != nil || outcome != heterocontrol.ReportExpired {
			t.Fatalf("expected ReportExpired on c3, got (%q, %v)", outcome, err)
		}
	})

	t.Run("records first report of claimed message only", func(t *testing.T) {
		op := "op-report"
		exp := env.Clock.Now().Add(time.Minute).UnixMilli()
		for _, id := range []string{"c1", "c2", "c3", "c4"} {
			_ = q.Enqueue(ctx, op, makeMsg(id, "cmd"), exp)
		}

		// Pending cannot be reported.
		if out, err := q.Report(ctx, op, "c1", heterocontrol.Report{Status: heterocontrol.StatusOK}); err != nil || out != heterocontrol.ReportPending {
			t.Fatalf("expected pending, got (%q, %v)", out, err)
		}

		for range 4 {
			_, _ = q.Claim(ctx, op)
		}

		if out, err := q.Report(ctx, op, "c1", heterocontrol.Report{Status: heterocontrol.StatusOK, Data: json.RawMessage(`{"stopped":true}`)}); err != nil || out != heterocontrol.ReportRecorded {
			t.Fatalf("report c1: (%q, %v)", out, err)
		}
		if out, err := q.Report(ctx, op, "c2", heterocontrol.Report{Status: heterocontrol.StatusUnsupported}); err != nil || out != heterocontrol.ReportRecorded {
			t.Fatalf("report c2: (%q, %v)", out, err)
		}
		if out, err := q.Report(ctx, op, "c3", heterocontrol.Report{Status: heterocontrol.StatusError, Error: "boom"}); err != nil || out != heterocontrol.ReportRecorded {
			t.Fatalf("report c3: (%q, %v)", out, err)
		}
		// Late duplicate report returns previous status 'ok'.
		if out, err := q.Report(ctx, op, "c1", heterocontrol.Report{Status: heterocontrol.StatusError, Error: "late"}); err != nil || out != heterocontrol.ReportOK {
			t.Fatalf("late report c1: (%q, %v)", out, err)
		}
		if out, err := q.Report(ctx, op, "missing", heterocontrol.Report{Status: heterocontrol.StatusOK}); err != nil || out != heterocontrol.ReportAbsent {
			t.Fatalf("missing report: (%q, %v)", out, err)
		}

		s1, _ := q.Read(ctx, op, "c1")
		if s1 == nil || s1.Status != heterocontrol.StatusOK || string(s1.Data) != `{"stopped":true}` {
			t.Fatalf("unexpected s1: %+v", s1)
		}
		s2, _ := q.Read(ctx, op, "c2")
		if s2 == nil || s2.Status != heterocontrol.StatusUnsupported {
			t.Fatalf("unexpected s2: %+v", s2)
		}
		s3, _ := q.Read(ctx, op, "c3")
		if s3 == nil || s3.Status != heterocontrol.StatusError || s3.Error != "boom" {
			t.Fatalf("unexpected s3: %+v", s3)
		}
		s4, _ := q.Read(ctx, op, "c4")
		if s4 == nil || s4.Status != heterocontrol.StatusClaimed {
			t.Fatalf("unexpected s4: %+v", s4)
		}
	})

	t.Run("unavailable throws on writes and returns nil on reads", func(t *testing.T) {
		disabled := heterocontrol.New(platformredis.NewManager(platformredis.Config{Disabled: true}))
		if err := disabled.Enqueue(ctx, "op", makeMsg("c1", "x"), 100); !errors.Is(err, heterocontrol.ErrUnavailableEnqueue) {
			t.Fatalf("expected ErrUnavailableEnqueue, got %v", err)
		}
		if _, err := disabled.Report(ctx, "op", "c1", heterocontrol.Report{Status: heterocontrol.StatusOK}); !errors.Is(err, heterocontrol.ErrUnavailableReport) {
			t.Fatalf("expected ErrUnavailableReport, got %v", err)
		}
		if m, err := disabled.Claim(ctx, "op"); err != nil || m != nil {
			t.Fatalf("expected (nil, nil) on disabled Claim, got (%+v, %v)", m, err)
		}
		if st, err := disabled.Read(ctx, "op", "c1"); err != nil || st != nil {
			t.Fatalf("expected (nil, nil) on disabled Read, got (%+v, %v)", st, err)
		}
	})
}
