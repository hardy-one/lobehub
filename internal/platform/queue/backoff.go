package queue

import (
	"time"
)

// Backoff is an exponential retry schedule that implements River's
// ClientRetryPolicy and can also be used by workers via NextRetry.
//
// Attempt n (1-based) waits Base * Multiplier^(n-1), capped at Max. Jitter is
// an optional fraction in [0, 1) applied deterministically per attempt as a
// multiplier in [1-Jitter, 1+Jitter] using a seeded hash so tests remain
// reproducible. When Max is zero the delay is unbounded (capped only by the
// maximum time.Duration). When Multiplier is zero it defaults to 2.
type Backoff struct {
	Base       time.Duration
	Max        time.Duration
	Multiplier float64
	Jitter     float64

	// Now returns the clock used by NextRetry. Nil defaults to time.Now().UTC().
	// Tests inject a fixed clock to assert exact retry timestamps.
	Now func() time.Time
}

// DelayForAttempt computes the retry delay for a failed attempt (1-based).
// Attempt values below 1 are treated as attempt 1.
func (b Backoff) DelayForAttempt(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if b.Base <= 0 {
		return 0
	}
	multiplier := b.Multiplier
	if multiplier <= 0 {
		multiplier = 2
	}

	delay := float64(b.Base)
	for i := 1; i < attempt; i++ {
		if b.Max > 0 && delay >= float64(b.Max) {
			delay = float64(b.Max)
			break
		}
		next := delay * multiplier
		if b.Max > 0 && next >= float64(b.Max) {
			delay = float64(b.Max)
			break
		}
		delay = next
		if delay > float64(maxDuration) {
			delay = float64(maxDuration)
			break
		}
	}
	if b.Max > 0 && delay > float64(b.Max) {
		delay = float64(b.Max)
	}
	if b.Jitter > 0 {
		// Deterministic pseudo-jitter in [-Jitter, +Jitter] based on attempt.
		jitterFraction := float64((attempt*2654435761)%1000)/1000*2 - 1
		delay *= 1 + jitterFraction*b.Jitter
		if delay < 0 {
			delay = 0
		}
	}
	if delay >= float64(maxDuration) {
		return maxDuration
	}
	d := time.Duration(delay)
	if d <= 0 && b.Base > 0 {
		d = b.Base
	}
	return d
}

const maxDuration = time.Duration(1<<63 - 1)

// NextRetry implements River's ClientRetryPolicy. River passes the job row
// after the failed attempt; len(job.Errors)+1 is the 1-based error count (the
// same convention as River's default retry policy).
func (b Backoff) NextRetry(job *JobRow) time.Time {
	now := time.Now().UTC()
	if b.Now != nil {
		now = b.Now().UTC()
	}
	attempt := 1
	if job != nil {
		attempt = len(job.Errors) + 1
		if attempt < 1 {
			attempt = 1
		}
	}
	return now.Add(b.DelayForAttempt(attempt))
}

// Compile-time assertion that Backoff satisfies River's retry policy contract.
var _ ClientRetryPolicy = Backoff{}
