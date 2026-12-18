package kernel

import "time"

// Clock provides the current time. Inject it into services instead of calling
// time.Now directly so tests can control time deterministically.
type Clock interface {
	Now() time.Time
}

// SystemClock is the production Clock backed by time.Now, normalized to UTC.
type SystemClock struct{}

// Now implements Clock.
func (SystemClock) Now() time.Time { return time.Now().UTC() }

// NewSystemClock returns the production clock.
func NewSystemClock() Clock { return SystemClock{} }

// DefaultClock is the package-level production clock.
var DefaultClock Clock = SystemClock{}

// FixedClock is a deterministic Clock for tests.
type FixedClock struct {
	t time.Time
}

// NewFixedClock returns a Clock that always reports t (normalized to UTC).
func NewFixedClock(t time.Time) *FixedClock {
	return &FixedClock{t: t.UTC()}
}

// Now implements Clock.
func (c *FixedClock) Now() time.Time { return c.t }

// Set advances/changes the fixed time.
func (c *FixedClock) Set(t time.Time) { c.t = t.UTC() }

// Advance moves the fixed time forward by d.
func (c *FixedClock) Advance(d time.Duration) { c.t = c.t.Add(d) }
