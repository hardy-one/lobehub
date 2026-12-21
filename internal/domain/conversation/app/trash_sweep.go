package app

import (
	"context"
	"time"
)

// DefaultSweepLimit bounds roots attempted in one Tick.
const DefaultSweepLimit = 200

// TrashSweepResult reports one sweep tick. Failed roots stay listed for the
// next tick; Pruned counts orphan registry rows removed after the purge pass.
type TrashSweepResult struct {
	Failed  int
	HasMore bool
	Pruned  int
	Purged  int
}

// TrashSweepOption customizes the background sweep worker.
type TrashSweepOption func(*TrashSweepWorker)

// WithSweepClock injects the clock used for expiry selection and the time
// budget. Nil defaults to time.Now.
func WithSweepClock(clock func() time.Time) TrashSweepOption {
	return func(w *TrashSweepWorker) {
		if clock != nil {
			w.now = clock
		}
	}
}

// WithSweepLimit bounds the number of expired roots attempted per Tick.
func WithSweepLimit(limit int) TrashSweepOption {
	return func(w *TrashSweepWorker) {
		if limit > 0 {
			w.limit = limit
		}
	}
}

// WithSweepTimeBudget stops starting new roots once at least one root has been
// purged and the budget elapsed, matching the baseline purge time budget.
func WithSweepTimeBudget(budget time.Duration) TrashSweepOption {
	return func(w *TrashSweepWorker) {
		if budget >= 0 {
			w.budget = budget
		}
	}
}

// WithSweepResourceTypes restricts the sweep to these resource kinds. Nil
// means every kind supported by the service factory.
func WithSweepResourceTypes(resourceTypes []string) TrashSweepOption {
	return func(w *TrashSweepWorker) {
		w.resourceTypes = append([]string(nil), resourceTypes...)
	}
}

// TrashSweepWorker purges expired recycle-bin roots across every user and
// workspace. It is an injectable port: callers can invoke Tick from a River
// job or cron without this package depending on either.
type TrashSweepWorker struct {
	repo          TrashSweepRepository
	factory       SweepScopeFactory
	now           func() time.Time
	limit         int
	budget        time.Duration
	resourceTypes []string
}

// NewTrashSweepWorker builds a sweep worker over the global registry port and
// a per-root service factory.
func NewTrashSweepWorker(
	repo TrashSweepRepository,
	factory SweepScopeFactory,
	opts ...TrashSweepOption,
) *TrashSweepWorker {
	worker := &TrashSweepWorker{
		repo:    repo,
		factory: factory,
		now:     time.Now,
		limit:   DefaultSweepLimit,
		budget:  0,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(worker)
		}
	}
	return worker
}

// Tick purges one bounded batch of expired roots and prunes orphan registry
// rows. A failing root is counted and left in the bin for the next tick; one
// poisoned row never stalls the sweep.
func (w *TrashSweepWorker) Tick(ctx context.Context) (TrashSweepResult, error) {
	result := TrashSweepResult{}
	if w == nil || w.repo == nil || w.factory == nil {
		return result, nil
	}
	now := w.now()
	limit := w.limit
	if limit <= 0 {
		limit = DefaultSweepLimit
	}
	roots, err := w.repo.ListExpiredRoots(ctx, now, limit+1, w.resourceTypes)
	if err != nil {
		return result, err
	}
	hasMore := len(roots) > limit
	if hasMore {
		roots = roots[:limit]
	}
	started := time.Now()
	stopped := false
	for _, root := range roots {
		if w.budget > 0 && result.Purged > 0 && time.Since(started) >= w.budget {
			stopped = true
			break
		}
		service, serviceErr := w.factory.ForRoot(root)
		if serviceErr != nil || service == nil {
			result.Failed++
			continue
		}
		repo, repoErr := service.repository()
		if repoErr != nil {
			result.Failed++
			continue
		}
		_, failure, purgeErr := service.purgeOne(ctx, repo, root)
		if purgeErr != nil {
			if ctx.Err() != nil {
				return result, purgeErr
			}
			result.Failed++
			continue
		}
		if failure.ItemID != "" {
			result.Failed++
			continue
		}
		result.Purged++
	}
	result.HasMore = hasMore || stopped
	pruned, pruneErr := w.repo.PruneOrphans(ctx, w.resourceTypes)
	result.Pruned = int(pruned)
	if pruneErr != nil {
		return result, pruneErr
	}
	return result, nil
}
