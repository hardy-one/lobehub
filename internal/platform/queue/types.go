package queue

import (
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

// River type aliases keep workflow code focused on this package while still
// using River's job/worker contracts.
type (
	// JobArgs is implemented by every job payload (Kind() string).
	JobArgs = river.JobArgs
	// Job is the job handle passed to a worker.
	Job[T JobArgs] = river.Job[T]
	// Worker performs jobs for a JobArgs type.
	Worker[T JobArgs] = river.Worker[T]
	// WorkerDefaults provides default Worker methods; embed it in workers.
	WorkerDefaults[T JobArgs] = river.WorkerDefaults[T]
	// PeriodicSchedule computes the next run time for a periodic job.
	PeriodicSchedule = river.PeriodicSchedule
	// ClientRetryPolicy computes when a failed job is retried.
	ClientRetryPolicy = river.ClientRetryPolicy
	// ErrorHandler observes job errors and panics.
	ErrorHandler = river.ErrorHandler
	// ErrorHandlerResult is returned by ErrorHandler callbacks.
	ErrorHandlerResult = river.ErrorHandlerResult
	// Hook is a River lifecycle hook.
	Hook = rivertype.Hook
	// JobState is a River job state.
	JobState = rivertype.JobState
	// JobRow is the persisted River job row.
	JobRow = rivertype.JobRow
	// JobCancelError is returned by workers that call JobCancel.
	JobCancelError = rivertype.JobCancelError
	// JobSnoozeError is returned by workers that call JobSnooze.
	JobSnoozeError = rivertype.JobSnoozeError
)

// JobCancel wraps err so a worker can cancel its job without retrying.
func JobCancel(err error) error { return river.JobCancel(err) }

// JobSnooze reschedules the current job after duration without consuming an
// attempt.
func JobSnooze(duration time.Duration) error { return river.JobSnooze(duration) }

// River constants re-exported for callers that configure queues and jobs.
const (
	// QueueDefault is River's default queue name.
	QueueDefault = river.QueueDefault
	// PriorityDefault is River's default job priority (1 is highest, 4 lowest).
	PriorityDefault = river.PriorityDefault
	// MaxAttemptsDefault is River's default retry budget.
	MaxAttemptsDefault = river.MaxAttemptsDefault
	// JobTimeoutDefault is River's default per-attempt timeout.
	JobTimeoutDefault = river.JobTimeoutDefault

	// JobStateAvailable means the job is ready to be fetched.
	JobStateAvailable = rivertype.JobStateAvailable
	// JobStateCancelled means the job was cancelled.
	JobStateCancelled = rivertype.JobStateCancelled
	// JobStateCompleted means the job finished successfully.
	JobStateCompleted = rivertype.JobStateCompleted
	// JobStateDiscarded means the job exhausted its attempts.
	JobStateDiscarded = rivertype.JobStateDiscarded
	// JobStatePending means the job is parked until explicitly scheduled.
	JobStatePending = rivertype.JobStatePending
	// JobStateRetryable means the job failed and waits for its retry time.
	JobStateRetryable = rivertype.JobStateRetryable
	// JobStateRunning means a worker is executing the job.
	JobStateRunning = rivertype.JobStateRunning
	// JobStateScheduled means the job waits for its scheduled_at time.
	JobStateScheduled = rivertype.JobStateScheduled
)
