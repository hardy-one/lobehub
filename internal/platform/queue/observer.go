package queue

import (
	"context"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

// Observer receives job lifecycle callbacks. Implementations must be safe for
// concurrent use and must not block; use it to feed metrics or tracing.
type Observer interface {
	// JobStarted runs when a worker begins handling a job.
	JobStarted(ctx context.Context, job *JobRow)
	// JobFinished runs when a worker returns from a job attempt. err is the
	// worker error, nil when the attempt succeeded.
	JobFinished(ctx context.Context, job *JobRow, duration time.Duration, err error)
}

// NopObserver is a no-op Observer.
type NopObserver struct{}

// JobStarted implements Observer.
func (NopObserver) JobStarted(context.Context, *JobRow) {}

// JobFinished implements Observer.
func (NopObserver) JobFinished(context.Context, *JobRow, time.Duration, error) {}

// observerMiddleware adapts an Observer to River worker middleware.
type observerMiddleware struct {
	river.MiddlewareDefaults
	observer Observer
}

// Work implements rivertype.WorkerMiddleware.
func (m *observerMiddleware) Work(
	ctx context.Context,
	job *rivertype.JobRow,
	doInner func(context.Context) error,
) error {
	start := time.Now()
	m.observer.JobStarted(ctx, job)
	err := doInner(ctx)
	m.observer.JobFinished(ctx, job, time.Since(start), err)
	return err
}
