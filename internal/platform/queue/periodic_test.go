package queue

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestPeriodicSchedules(t *testing.T) {
	base := time.Date(2026, 12, 19, 8, 30, 0, 0, time.UTC)

	cronSchedule, err := CronSchedule("0 9 * * *")
	if err != nil {
		t.Fatalf("CronSchedule: %v", err)
	}
	wantNext := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	if next := cronSchedule.Next(base); !next.Equal(wantNext) {
		t.Fatalf("cron next = %s, want %s", next, wantNext)
	}

	if _, err := CronSchedule("not a cron expression"); err == nil {
		t.Fatal("CronSchedule accepted an invalid expression")
	}

	interval := PeriodicInterval(time.Minute)
	if next := interval.Next(base); !next.Equal(base.Add(time.Minute)) {
		t.Fatalf("interval next = %s, want %s", next, base.Add(time.Minute))
	}
}

func TestPeriodicJobValidationAndConfig(t *testing.T) {
	worker := &runtimeWorker{completed: make(chan runtimeJobArgs, 1)}
	workers := NewWorkers()
	if err := AddWorker(workers, worker); err != nil {
		t.Fatalf("AddWorker: %v", err)
	}
	constructor := func() (JobArgs, *InsertOpts) {
		return runtimeJobArgs{Value: "periodic"}, &InsertOpts{Queue: QueueDefault, Priority: 3}
	}

	valid := NewPeriodicJob("widget-refresh", PeriodicInterval(time.Minute), constructor, true)
	client, err := New(Config{
		Pool:         testPool,
		Queues:       map[string]QueueConfig{QueueDefault: {MaxWorkers: 1}},
		Workers:      workers,
		PeriodicJobs: []PeriodicJob{valid},
	})
	if err != nil {
		t.Fatalf("New with valid periodic job: %v", err)
	}
	if client == nil {
		t.Fatal("New returned nil client")
	}

	cases := []struct {
		name   string
		config Config
		want   string
	}{
		{
			name:   "nil pool",
			config: Config{},
			want:   ErrNilPool.Error(),
		},
		{
			name: "empty periodic id",
			config: Config{
				Pool:         testPool,
				Queues:       map[string]QueueConfig{QueueDefault: {MaxWorkers: 1}},
				Workers:      workers,
				PeriodicJobs: []PeriodicJob{NewPeriodicJob("", PeriodicInterval(time.Minute), constructor, false)},
			},
			want: "periodic job ID is empty",
		},
		{
			name: "nil periodic schedule",
			config: Config{
				Pool:         testPool,
				Queues:       map[string]QueueConfig{QueueDefault: {MaxWorkers: 1}},
				Workers:      workers,
				PeriodicJobs: []PeriodicJob{NewPeriodicJob("no-schedule", nil, constructor, false)},
			},
			want: "has no schedule",
		},
		{
			name: "nil periodic constructor",
			config: Config{
				Pool:         testPool,
				Queues:       map[string]QueueConfig{QueueDefault: {MaxWorkers: 1}},
				Workers:      workers,
				PeriodicJobs: []PeriodicJob{NewPeriodicJob("no-constructor", PeriodicInterval(time.Minute), nil, false)},
			},
			want: "has no constructor",
		},
		{
			name: "duplicate periodic ids",
			config: Config{
				Pool:         testPool,
				Queues:       map[string]QueueConfig{QueueDefault: {MaxWorkers: 1}},
				Workers:      workers,
				PeriodicJobs: []PeriodicJob{valid, valid},
			},
			want: "duplicate periodic job ID",
		},
		{
			name: "periodic jobs require leader election",
			config: Config{
				Pool:                   testPool,
				Queues:                 map[string]QueueConfig{QueueDefault: {MaxWorkers: 1}},
				Workers:                workers,
				PeriodicJobs:           []PeriodicJob{valid},
				LeaderElectionDisabled: true,
			},
			want: "PeriodicJobs must be empty when LeaderElectionDisabled is true",
		},
	}
	for _, tc := range cases {
		client, err := New(tc.config)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: New error = %v, want contains %q", tc.name, err, tc.want)
		}
		if client != nil {
			t.Errorf("%s: New returned non-nil client on error", tc.name)
		}
	}
}

func TestWorkersAndTimeoutWrapper(t *testing.T) {
	if err := AddWorker[runtimeJobArgs](nil, &runtimeWorker{}); !errors.Is(err, ErrNilWorkers) {
		t.Fatalf("AddWorker nil registry error = %v, want ErrNilWorkers", err)
	}
	workers := NewWorkers()
	if err := AddWorker[runtimeJobArgs](workers, nil); err == nil || !strings.Contains(err.Error(), "nil worker") {
		t.Fatalf("AddWorker nil worker error = %v", err)
	}
	if err := AddWorker(workers, &runtimeWorker{}); err != nil {
		t.Fatalf("AddWorker: %v", err)
	}
	if err := AddWorker(workers, &runtimeWorker{}); err == nil || !strings.Contains(err.Error(), "already registered") {
		t.Fatalf("duplicate AddWorker error = %v", err)
	}

	wrapped := &timeoutWorker[retryJobArgs]{
		Worker:  &flakyWorker{},
		timeout: 250 * time.Millisecond,
	}
	if got := wrapped.Timeout(nil); got != 250*time.Millisecond {
		t.Fatalf("timeoutWorker.Timeout = %s, want 250ms", got)
	}
}

func TestInsertOptsToRiver(t *testing.T) {
	var nilOpts *InsertOpts
	if got := nilOpts.toRiver(); got != nil {
		t.Fatalf("nil InsertOpts.toRiver = %+v, want nil", got)
	}

	scheduledAt := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	states := []JobState{JobStateAvailable, JobStatePending, JobStateRunning, JobStateScheduled, JobStateCompleted}
	opts := &InsertOpts{
		MaxAttempts: 5,
		Priority:    3,
		Queue:       "critical",
		ScheduledAt: scheduledAt,
		Tags:        []string{"alpha", "beta"},
		Unique: &UniqueOpts{
			ByArgs:      true,
			ByPeriod:    time.Hour,
			ByQueue:     true,
			ByState:     states,
			ExcludeKind: true,
		},
	}
	got := opts.toRiver()
	if got.MaxAttempts != 5 || got.Priority != 3 || got.Queue != "critical" ||
		!got.ScheduledAt.Equal(scheduledAt) || !reflect.DeepEqual(got.Tags, []string{"alpha", "beta"}) {
		t.Fatalf("river InsertOpts = %+v", got)
	}
	wantUnique := riverUniqueOpts{ByArgs: true, ByPeriod: time.Hour, ByQueue: true, ByState: states, ExcludeKind: true}
	if !reflect.DeepEqual(riverUniqueOpts(got.UniqueOpts), wantUnique) {
		t.Fatalf("river UniqueOpts = %+v, want %+v", got.UniqueOpts, wantUnique)
	}
}
