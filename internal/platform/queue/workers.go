package queue

import (
	"errors"
	"fmt"
	"time"

	"github.com/riverqueue/river"
)

// ErrNilWorkers is returned when a worker is registered on a nil registry.
var ErrNilWorkers = errors.New("queue: nil workers registry")

// Workers is a registry of job workers. Register workers with AddWorker before
// passing the registry to New.
type Workers struct {
	river *river.Workers
}

// NewWorkers creates an empty worker registry.
func NewWorkers() *Workers {
	return &Workers{river: river.NewWorkers()}
}

// River returns the underlying River worker registry for advanced setup.
func (w *Workers) River() *river.Workers {
	if w == nil {
		return nil
	}
	return w.river
}

// WorkerOptions customizes a registered worker.
type WorkerOptions struct {
	// Timeout overrides the client-level JobTimeout for jobs handled by this
	// worker. Zero keeps River's default resolution (worker Timeout method,
	// then client JobTimeout); a negative value disables the timeout.
	Timeout time.Duration
}

// timeoutWorker delegates to the wrapped worker but returns a fixed timeout.
type timeoutWorker[T JobArgs] struct {
	Worker[T]
	timeout time.Duration
}

// Timeout implements Worker.
func (w *timeoutWorker[T]) Timeout(*Job[T]) time.Duration { return w.timeout }

// AddWorker registers worker for its JobArgs kind. When opts is supplied with a
// non-zero Timeout, the worker's timeout is overridden while all other River
// worker behavior (Middleware, NextRetry, Work) is delegated unchanged.
func AddWorker[T JobArgs](workers *Workers, worker Worker[T], opts ...WorkerOptions) error {
	if workers == nil || workers.river == nil {
		return ErrNilWorkers
	}
	if worker == nil {
		return errors.New("queue: nil worker")
	}
	var registered Worker[T] = worker
	if len(opts) > 0 && opts[0].Timeout != 0 {
		registered = &timeoutWorker[T]{Worker: worker, timeout: opts[0].Timeout}
	}
	if err := river.AddWorkerSafely(workers.river, registered); err != nil {
		return fmt.Errorf("queue: register worker: %w", err)
	}
	return nil
}
