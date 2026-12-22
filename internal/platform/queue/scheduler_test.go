package queue

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestWithAdvisoryLockMutualExclusion(t *testing.T) {
	ctx := testContext(t)
	lockName := "queue:test-advisory-lock"
	started := make(chan struct{})
	release := make(chan struct{})
	type result struct {
		acquired bool
		err      error
	}
	firstDone := make(chan result, 1)
	go func() {
		acquired, err := WithAdvisoryLock(ctx, testPool, lockName, func(context.Context) error {
			close(started)
			<-release
			return nil
		})
		firstDone <- result{acquired, err}
	}()
	<-started

	secondAcquired, err := WithAdvisoryLock(ctx, testPool, lockName, func(context.Context) error {
		t.Error("callback ran while lock was held")
		return nil
	})
	if err != nil {
		t.Fatalf("second WithAdvisoryLock error: %v", err)
	}
	if secondAcquired {
		t.Fatal("second caller acquired a held advisory lock")
	}

	close(release)
	first := <-firstDone
	if first.err != nil || !first.acquired {
		t.Fatalf("first WithAdvisoryLock = acquired %v err %v, want acquired", first.acquired, first.err)
	}

	// Lock is released after fn returns, so a later caller acquires it.
	thirdAcquired, err := WithAdvisoryLock(ctx, testPool, lockName, func(context.Context) error { return nil })
	if err != nil || !thirdAcquired {
		t.Fatalf("third WithAdvisoryLock = acquired %v err %v, want acquired", thirdAcquired, err)
	}

	// Lock is also released when fn errors.
	wantErr := errors.New("callback failed")
	acquired, err := WithAdvisoryLock(ctx, testPool, lockName, func(context.Context) error { return wantErr })
	if !acquired || !errors.Is(err, wantErr) {
		t.Fatalf("error callback WithAdvisoryLock = acquired %v err %v, want true/wantErr", acquired, err)
	}
	acquired, err = WithAdvisoryLock(ctx, testPool, lockName, func(context.Context) error { return nil })
	if err != nil || !acquired {
		t.Fatalf("lock not released after error callback: acquired %v err %v", acquired, err)
	}

	if _, err := WithAdvisoryLock(ctx, nil, lockName, func(context.Context) error { return nil }); !errors.Is(err, ErrNilPool) {
		t.Errorf("nil pool error = %v, want ErrNilPool", err)
	}
	if _, err := WithAdvisoryLock(ctx, testPool, "", func(context.Context) error { return nil }); err == nil {
		t.Error("empty lock name accepted")
	}
	if _, err := WithAdvisoryLock(ctx, testPool, lockName, nil); err == nil {
		t.Error("nil callback accepted")
	}
}

func TestRiverBackoffPolicySchedulesRetry(t *testing.T) {
	ctx := testContext(t)
	resetRiver(t)

	worker := &flakyWorker{failures: 100}
	workers := NewWorkers()
	if err := AddWorker(workers, worker); err != nil {
		t.Fatalf("register worker: %v", err)
	}
	backoff := Backoff{Base: time.Hour, Max: 2 * time.Hour, Multiplier: 2}
	client, err := New(Config{
		Pool:              testPool,
		Queues:            map[string]QueueConfig{QueueDefault: {MaxWorkers: 1}},
		Workers:           workers,
		Logger:            quietLogger(),
		RetryPolicy:       backoff,
		FetchCooldown:     10 * time.Millisecond,
		FetchPollInterval: 30 * time.Millisecond,
		JobTimeout:        5 * time.Second,
	})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	stopped := false
	t.Cleanup(func() {
		if stopped {
			return
		}
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = client.Stop(stopCtx)
	})
	if err := client.Start(ctx); err != nil {
		t.Fatalf("start client: %v", err)
	}

	result, err := client.Enqueue(ctx, retryJobArgs{Name: "backoff"}, &InsertOpts{MaxAttempts: 3})
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	job := waitForRiverJob(ctx, t, result.JobID, func(j riverJob) bool {
		return j.State == string(JobStateRetryable) && j.ErrorsCount == 1
	})
	delay := job.ScheduledAt.Sub(time.Now().UTC())
	if delay < 50*time.Minute || delay > 65*time.Minute {
		t.Fatalf("retry scheduled_at = %s (delay %s from now), want ~1h exponential backoff", job.ScheduledAt, delay)
	}
	if !strings.Contains(job.ErrorsText, "planned failure on attempt 1") {
		t.Fatalf("job errors = %s", job.ErrorsText)
	}
	if job.Attempt != 1 || job.MaxAttempts != 3 {
		t.Fatalf("retryable job attempt/max = %d/%d, want 1/3", job.Attempt, job.MaxAttempts)
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := client.Stop(stopCtx); err != nil {
		t.Fatalf("stop: %v", err)
	}
	stopped = true
	t.Logf("[backoff] job %d state=%s attempt=%d scheduled_at=%s (~1h from now)",
		result.JobID, job.State, job.Attempt, job.ScheduledAt.Format(time.RFC3339))
}
