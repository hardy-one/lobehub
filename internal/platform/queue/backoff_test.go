package queue

import (
	"math"
	"testing"
	"time"

	"github.com/riverqueue/river/rivertype"
)

func TestBackoffDelayForAttempt(t *testing.T) {
	b := Backoff{Base: 100 * time.Millisecond, Max: time.Second, Multiplier: 2}
	want := []time.Duration{
		100 * time.Millisecond,
		200 * time.Millisecond,
		400 * time.Millisecond,
		800 * time.Millisecond,
		time.Second,
		time.Second,
	}
	for i, expected := range want {
		if got := b.DelayForAttempt(i + 1); got != expected {
			t.Errorf("attempt %d delay = %s, want %s", i+1, got, expected)
		}
	}
	if got := b.DelayForAttempt(0); got != b.Base {
		t.Errorf("attempt 0 delay = %s, want base %s", got, b.Base)
	}

	// Zero Multiplier defaults to 2.
	defaultMult := Backoff{Base: time.Second}
	if got := defaultMult.DelayForAttempt(3); got != 4*time.Second {
		t.Errorf("default multiplier attempt 3 delay = %s, want 4s", got)
	}
	// Zero Base yields 0.
	if got := (Backoff{}).DelayForAttempt(1); got != 0 {
		t.Errorf("zero base delay = %s, want 0", got)
	}
	// Unbounded Max is capped only by the maximum duration.
	huge := Backoff{Base: time.Hour, Multiplier: 10}
	if got := huge.DelayForAttempt(20); got != maxDuration {
		t.Errorf("huge delay = %s, want %s", got, maxDuration)
	}
	// Jitter stays within [1-Jitter, 1+Jitter] bounds and is deterministic.
	jittered := Backoff{Base: time.Second, Max: time.Minute, Multiplier: 2, Jitter: 0.2}
	for attempt := 1; attempt <= 10; attempt++ {
		first := jittered.DelayForAttempt(attempt)
		second := jittered.DelayForAttempt(attempt)
		if first != second {
			t.Errorf("jitter not deterministic for attempt %d: %s vs %s", attempt, first, second)
		}
		if math.Abs(float64(first-second)) > 0 {
			t.Errorf("jitter differs for attempt %d", attempt)
		}
	}
}

func TestBackoffNextRetryUsesErrorCount(t *testing.T) {
	now := time.Date(2026, 12, 22, 6, 0, 0, 0, time.UTC)
	b := Backoff{
		Base:       time.Second,
		Max:        time.Minute,
		Multiplier: 2,
		Now:        func() time.Time { return now },
	}
	cases := []struct {
		name       string
		errorCount int
		wantDelay  time.Duration
	}{
		{"first failure", 0, time.Second},
		{"second failure", 1, 2 * time.Second},
		{"third failure", 2, 4 * time.Second},
		{"capped", 10, time.Minute},
	}
	for _, tc := range cases {
		job := &JobRow{Errors: make([]rivertype.AttemptError, tc.errorCount)}
		got := b.NextRetry(job)
		if want := now.Add(tc.wantDelay); !got.Equal(want) {
			t.Errorf("%s: NextRetry = %s, want %s", tc.name, got, want)
		}
	}
	if got := b.NextRetry(nil); !got.Equal(now.Add(time.Second)) {
		t.Errorf("NextRetry(nil) = %s, want %s", got, now.Add(time.Second))
	}
}

func TestBackoffZeroValueNextRetryIsNow(t *testing.T) {
	now := time.Date(2026, 12, 22, 6, 0, 0, 0, time.UTC)
	b := Backoff{Now: func() time.Time { return now }}
	if got := b.NextRetry(nil); !got.Equal(now) {
		t.Fatalf("zero backoff NextRetry = %s, want %s", got, now)
	}
}
