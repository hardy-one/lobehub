package queue

import (
	"errors"
	"fmt"
	"time"

	"github.com/riverqueue/river"
	"github.com/robfig/cron/v3"
)

// PeriodicJob describes a leader-elected recurring job. Schedule may be built
// with PeriodicInterval, CronSchedule, or any River PeriodicSchedule; NewArgs is
// invoked on each schedule tick to build the job args and insert options.
type PeriodicJob struct {
	ID         string
	Schedule   PeriodicSchedule
	RunOnStart bool
	NewArgs    func() (JobArgs, *InsertOpts)
}

// NewPeriodicJob builds a periodic job definition. ID must be unique across
// the client's periodic jobs and within River's periodic job constraints.
func NewPeriodicJob(
	id string,
	schedule PeriodicSchedule,
	newArgs func() (JobArgs, *InsertOpts),
	runOnStart bool,
) PeriodicJob {
	return PeriodicJob{ID: id, Schedule: schedule, RunOnStart: runOnStart, NewArgs: newArgs}
}

// PeriodicInterval returns a schedule that runs every interval.
func PeriodicInterval(interval time.Duration) PeriodicSchedule {
	return river.PeriodicInterval(interval)
}

type cronSchedule struct {
	schedule cron.Schedule
}

// Next implements PeriodicSchedule.
func (s cronSchedule) Next(t time.Time) time.Time { return s.schedule.Next(t) }

// CronSchedule parses a standard 5-field cron expression (minute hour
// day-of-month month day-of-week) into a River periodic schedule.
func CronSchedule(spec string) (PeriodicSchedule, error) {
	parsed, err := cron.ParseStandard(spec)
	if err != nil {
		return nil, fmt.Errorf("queue: parse cron schedule %q: %w", spec, err)
	}
	return cronSchedule{schedule: parsed}, nil
}

func (p PeriodicJob) toRiver() (*river.PeriodicJob, error) {
	if p.ID == "" {
		return nil, errors.New("queue: periodic job ID is empty")
	}
	if p.Schedule == nil {
		return nil, fmt.Errorf("queue: periodic job %q has no schedule", p.ID)
	}
	if p.NewArgs == nil {
		return nil, fmt.Errorf("queue: periodic job %q has no constructor", p.ID)
	}
	newArgs := p.NewArgs
	constructor := func() (river.JobArgs, *river.InsertOpts) {
		args, opts := newArgs()
		return args, opts.toRiver()
	}
	return river.NewPeriodicJob(
		p.Schedule,
		constructor,
		&river.PeriodicJobOpts{ID: p.ID, RunOnStart: p.RunOnStart},
	), nil
}

func buildPeriodicJobs(jobs []PeriodicJob) ([]*river.PeriodicJob, error) {
	if len(jobs) == 0 {
		return nil, nil
	}
	seen := make(map[string]struct{}, len(jobs))
	built := make([]*river.PeriodicJob, 0, len(jobs))
	for _, job := range jobs {
		if _, exists := seen[job.ID]; exists && job.ID != "" {
			return nil, fmt.Errorf("queue: duplicate periodic job ID %q", job.ID)
		}
		seen[job.ID] = struct{}{}
		riverJob, err := job.toRiver()
		if err != nil {
			return nil, err
		}
		built = append(built, riverJob)
	}
	return built, nil
}
