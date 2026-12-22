package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/runtime"
	"github.com/hardy-one/lobehub-native/internal/platform/queue"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/agentlease"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/agentstate"
)

var (
	// ErrOperationNotFound is returned when no runtime state exists.
	ErrOperationNotFound = errors.New("executor: operation not found")
	// ErrLeaseHeld is returned when another worker holds an active lease.
	ErrLeaseHeld = errors.New("executor: operation lease held by another owner")
	// ErrLeaseLost is returned when a stale owner/fencing token tries to mutate.
	ErrLeaseLost = errors.New("executor: operation lease lost")
	// ErrStateConflict is returned when the persisted step count does not match.
	ErrStateConflict = errors.New("executor: operation runtime state conflict")
)

// LeaseStore implements the PostgreSQL authoritative operation lease with a
// Redis fast-path lock. Fencing tokens increase monotonically on every
// takeover and are checked on every write.
type LeaseStore struct {
	pool  *pgxpool.Pool
	redis *agentlease.Store
	clock func() time.Time
	ttl   time.Duration
}

// NewLeaseStore creates a lease store over pool and optional Redis mirror.
func NewLeaseStore(
	pool *pgxpool.Pool,
	redis *agentlease.Store,
	clock func() time.Time,
	ttl time.Duration,
) *LeaseStore {
	if clock == nil {
		clock = time.Now
	}
	if ttl <= 0 {
		ttl = DefaultLeaseTTL
	}
	return &LeaseStore{pool: pool, redis: redis, clock: clock, ttl: ttl}
}

// AcquireLease atomically claims or takes over an expired lease.
func (l *LeaseStore) AcquireLease(ctx context.Context, request runtime.LeaseRequest) (runtime.Lease, error) {
	if l == nil || l.pool == nil {
		return runtime.Lease{}, errors.New("executor: lease pool is not configured")
	}
	owner := request.OwnerID
	if owner == "" {
		return runtime.Lease{}, errors.New("executor: lease owner is required")
	}
	if request.OperationID == "" {
		return runtime.Lease{}, errors.New("executor: lease operationId is required")
	}
	now := request.Now.UTC()
	if now.IsZero() {
		now = l.clock().UTC()
	}
	ttl := request.TTL
	if ttl <= 0 {
		ttl = l.ttl
	}
	expiresAt := now.Add(ttl)
	var fencing int64
	err := l.pool.QueryRow(ctx, `
		INSERT INTO operation_leases (
			operation_id, owner_id, fencing_token, expires_at,
			acquired_at, renewed_at, updated_at
		) VALUES ($1, $2, 1, $3, $4, $4, $4)
		ON CONFLICT (operation_id) DO UPDATE SET
			owner_id = EXCLUDED.owner_id,
			fencing_token = CASE
				WHEN operation_leases.owner_id = EXCLUDED.owner_id
					AND operation_leases.expires_at > EXCLUDED.updated_at
				THEN operation_leases.fencing_token
				ELSE operation_leases.fencing_token + 1
			END,
			expires_at = EXCLUDED.expires_at,
			acquired_at = CASE
				WHEN operation_leases.owner_id = EXCLUDED.owner_id
					AND operation_leases.expires_at > EXCLUDED.updated_at
				THEN operation_leases.acquired_at
				ELSE EXCLUDED.acquired_at
			END,
			renewed_at = EXCLUDED.renewed_at,
			updated_at = EXCLUDED.updated_at
		WHERE operation_leases.owner_id = EXCLUDED.owner_id
		   OR operation_leases.expires_at <= EXCLUDED.updated_at
		RETURNING fencing_token`,
		request.OperationID, owner, expiresAt, now,
	).Scan(&fencing)
	if errors.Is(err, pgx.ErrNoRows) {
		return runtime.Lease{}, ErrLeaseHeld
	}
	if err != nil {
		return runtime.Lease{}, fmt.Errorf("executor: acquire lease: %w", err)
	}
	lease := runtime.Lease{
		OperationID:  request.OperationID,
		OwnerID:      owner,
		FencingToken: fencing,
		ExpiresAt:    expiresAt,
	}
	if l.redis != nil {
		acquired, redisErr := l.redis.Acquire(ctx, request.OperationID, owner, fencing, ttl)
		if redisErr != nil || !acquired {
			_, _ = l.pool.Exec(ctx, `
				DELETE FROM operation_leases
				WHERE operation_id = $1 AND owner_id = $2 AND fencing_token = $3`,
				request.OperationID, owner, fencing,
			)
			if redisErr != nil {
				return runtime.Lease{}, fmt.Errorf("executor: acquire redis lease: %w", redisErr)
			}
			return runtime.Lease{}, ErrLeaseHeld
		}
	}
	return lease, nil
}

// ReleaseLease removes a lease only when owner and fencing token match.
func (l *LeaseStore) ReleaseLease(ctx context.Context, lease runtime.Lease) error {
	if l == nil || l.pool == nil {
		return errors.New("executor: lease pool is not configured")
	}
	tag, err := l.pool.Exec(ctx, `
		DELETE FROM operation_leases
		WHERE operation_id = $1 AND owner_id = $2 AND fencing_token = $3`,
		lease.OperationID, lease.OwnerID, lease.FencingToken,
	)
	if err != nil {
		return fmt.Errorf("executor: release lease: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrLeaseLost
	}
	if l.redis != nil {
		_, _ = l.redis.Release(ctx, lease.OperationID, lease.OwnerID, lease.FencingToken)
	}
	return nil
}

// RenewLease extends an active lease; expired or superseded leases fail with
// ErrLeaseLost.
func (l *LeaseStore) RenewLease(ctx context.Context, lease runtime.Lease, ttl time.Duration) (runtime.Lease, error) {
	if l == nil || l.pool == nil {
		return runtime.Lease{}, errors.New("executor: lease pool is not configured")
	}
	now := l.clock().UTC()
	if ttl <= 0 {
		ttl = l.ttl
	}
	expiresAt := now.Add(ttl)
	tag, err := l.pool.Exec(ctx, `
		UPDATE operation_leases
		SET expires_at = $4, renewed_at = $3, updated_at = $3
		WHERE operation_id = $1 AND owner_id = $2 AND fencing_token = $5
		  AND expires_at > $3`,
		lease.OperationID, lease.OwnerID, now, expiresAt, lease.FencingToken,
	)
	if err != nil {
		return runtime.Lease{}, fmt.Errorf("executor: renew lease: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return runtime.Lease{}, ErrLeaseLost
	}
	if l.redis != nil {
		renewed, redisErr := l.redis.Renew(ctx, lease.OperationID, lease.OwnerID, lease.FencingToken, ttl)
		if redisErr != nil {
			return runtime.Lease{}, redisErr
		}
		if !renewed {
			return runtime.Lease{}, ErrLeaseLost
		}
	}
	lease.ExpiresAt = expiresAt
	return lease, nil
}

// DeleteExpiredLeases removes expired lease rows and returns the deleted count.
func (l *LeaseStore) DeleteExpiredLeases(ctx context.Context, now time.Time) (int64, error) {
	if l == nil || l.pool == nil {
		return 0, errors.New("executor: lease pool is not configured")
	}
	if now.IsZero() {
		now = l.clock().UTC()
	}
	tag, err := l.pool.Exec(ctx, `DELETE FROM operation_leases WHERE expires_at <= $1`, now.UTC())
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// GetLease returns the current lease row for inspection/tests.
func (l *LeaseStore) GetLease(ctx context.Context, operationID string) (*runtime.Lease, error) {
	if l == nil || l.pool == nil {
		return nil, errors.New("executor: lease pool is not configured")
	}
	var lease runtime.Lease
	err := l.pool.QueryRow(ctx, `
		SELECT operation_id, owner_id, fencing_token, expires_at
		FROM operation_leases WHERE operation_id = $1`, operationID,
	).Scan(&lease.OperationID, &lease.OwnerID, &lease.FencingToken, &lease.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &lease, nil
}

// CommitStepInput is the atomic state + operation + intervention + next-job
// commit payload.
type CommitStepInput struct {
	OperationID       string
	Lease             runtime.Lease
	PreviousStepCount int
	State             runtime.AgentState
	CompletionReason  string
	Wait              *PendingWait
	Interventions     []InterventionPlan
	NextJob           *StepJobArgs
	TimeoutJob        *TimeoutJobArgs
	// TerminalInterventionStatus optionally overrides the status written to
	// pending interventions when the operation reaches a terminal state.
	TerminalInterventionStatus string
}

// PendingWait describes a suspension persisted alongside the state.
type PendingWait struct {
	Kind     string
	Token    string
	Deadline time.Time
}

// PGOperationStore implements runtime.OperationStore (state, messages, leases)
// plus atomic CommitStep against PostgreSQL, mirroring runtime state into the
// Redis AgentStateManager cache.
type PGOperationStore struct {
	pool            *pgxpool.Pool
	queue           *queue.Client
	leases          *LeaseStore
	stateManager    *agentstate.Store
	clock           func() time.Time
	logger          *slog.Logger
	leaseTTL        time.Duration
	humanTimeout    time.Duration
	deviceTimeout   time.Duration
	assertNoQueueTx bool
}

// NewPGOperationStore creates the durable operation store.
func NewPGOperationStore(
	pool *pgxpool.Pool,
	queueClient *queue.Client,
	leases *LeaseStore,
	stateManager *agentstate.Store,
	clock func() time.Time,
	logger *slog.Logger,
) *PGOperationStore {
	if clock == nil {
		clock = time.Now
	}
	if logger == nil {
		logger = slog.Default()
	}
	if leases == nil {
		leases = NewLeaseStore(pool, nil, clock, DefaultLeaseTTL)
	}
	return &PGOperationStore{
		pool:          pool,
		queue:         queueClient,
		leases:        leases,
		stateManager:  stateManager,
		clock:         clock,
		logger:        logger,
		leaseTTL:      DefaultLeaseTTL,
		humanTimeout:  DefaultHumanTimeout,
		deviceTimeout: DefaultDeviceTimeout,
	}
}

// Leases exposes the underlying lease store.
func (s *PGOperationStore) Leases() *LeaseStore { return s.leases }

// LoadState reads the durable AgentState from PostgreSQL, falling back to the
// Redis cache when the runtime row is missing.
func (s *PGOperationStore) LoadState(ctx context.Context, operationID string) (runtime.AgentState, error) {
	if s == nil || s.pool == nil {
		return runtime.AgentState{}, errors.New("executor: operation pool is not configured")
	}
	var raw []byte
	err := s.pool.QueryRow(ctx,
		`SELECT state FROM operation_runtime_states WHERE operation_id = $1`,
		operationID,
	).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		if s.stateManager != nil {
			if cached, ok, cacheErr := s.stateManager.LoadState(ctx, operationID); cacheErr == nil && ok {
				var state runtime.AgentState
				if unmarshalErr := json.Unmarshal(cached, &state); unmarshalErr == nil {
					return state, nil
				}
			}
		}
		return runtime.AgentState{}, ErrOperationNotFound
	}
	if err != nil {
		return runtime.AgentState{}, fmt.Errorf("executor: load state: %w", err)
	}
	var state runtime.AgentState
	if err := json.Unmarshal(raw, &state); err != nil {
		return runtime.AgentState{}, fmt.Errorf("executor: decode state: %w", err)
	}
	if s.stateManager != nil {
		if _, ok, cacheErr := s.stateManager.LoadState(ctx, operationID); cacheErr == nil && !ok {
			s.mirrorState(ctx, state)
		}
	}
	return state, nil
}

// LoadRuntimeMeta returns lease/wait metadata for the operation.
func (s *PGOperationStore) LoadRuntimeMeta(ctx context.Context, operationID string) (RuntimeMeta, error) {
	if s == nil || s.pool == nil {
		return RuntimeMeta{}, errors.New("executor: operation pool is not configured")
	}
	var meta RuntimeMeta
	var status string
	var waitKind, waitToken, leaseOwner string
	var fencing int64
	var timeoutAt *time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT operation_id, step_count, status,
		       COALESCE(wait_kind, ''), COALESCE(wait_token, ''),
		       timeout_at, COALESCE(lease_owner, ''), COALESCE(fencing_token, 0),
		       updated_at
		FROM operation_runtime_states WHERE operation_id = $1`, operationID,
	).Scan(
		&meta.OperationID, &meta.StepCount, &status, &waitKind, &waitToken,
		&timeoutAt, &leaseOwner, &fencing, &meta.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return RuntimeMeta{}, ErrOperationNotFound
	}
	if err != nil {
		return RuntimeMeta{}, err
	}
	meta.Status = runtime.Status(status)
	meta.WaitKind = waitKind
	meta.WaitToken = waitToken
	meta.TimeoutAt = timeoutAt
	meta.LeaseOwner = leaseOwner
	meta.Fencing = fencing
	return meta, nil
}

// SaveState implements runtime.OperationStore. It requires the expected step
// count to match so stale writers cannot overwrite newer state.
func (s *PGOperationStore) SaveState(
	ctx context.Context,
	state runtime.AgentState,
	expectedStepCount int,
) error {
	if s == nil || s.pool == nil {
		return errors.New("executor: operation pool is not configured")
	}
	now := s.clock().UTC()
	encoded, err := json.Marshal(state)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	tag, err := tx.Exec(ctx, `
		UPDATE operation_runtime_states
		SET state = $3::jsonb, step_count = $4, status = $5, updated_at = $6
		WHERE operation_id = $1 AND step_count = $2`,
		state.OperationID, expectedStepCount, string(encoded), state.StepCount, string(state.Status), now,
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		var exists bool
		if scanErr := tx.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM operation_runtime_states WHERE operation_id = $1)`,
			state.OperationID,
		).Scan(&exists); scanErr != nil {
			return scanErr
		}
		if !exists {
			return ErrOperationNotFound
		}
		return ErrStateConflict
	}
	if err := s.syncOperationRowTx(ctx, tx, state, "", now); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	s.mirrorState(ctx, state)
	return nil
}

// CommitStep atomically verifies lease fencing, persists the new state and
// operation summary, inserts interventions and enqueues the next step/timeout
// River job in one PostgreSQL transaction.
func (s *PGOperationStore) CommitStep(ctx context.Context, input CommitStepInput) error {
	if s == nil || s.pool == nil {
		return errors.New("executor: operation pool is not configured")
	}
	now := s.clock().UTC()
	state := input.State
	encoded, err := json.Marshal(state)
	if err != nil {
		return err
	}
	waitKind, waitToken := "", ""
	var timeoutAt *time.Time
	if input.Wait != nil {
		waitKind = input.Wait.Kind
		waitToken = input.Wait.Token
		if !input.Wait.Deadline.IsZero() {
			deadline := input.Wait.Deadline.UTC()
			timeoutAt = &deadline
		}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	// 1. Fence the lease owner and token.
	var ownerID string
	var fencingToken int64
	var expiresAt time.Time
	err = tx.QueryRow(ctx, `
		SELECT owner_id, fencing_token, expires_at
		FROM operation_leases WHERE operation_id = $1 FOR UPDATE`,
		input.OperationID,
	).Scan(&ownerID, &fencingToken, &expiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrLeaseLost
	}
	if err != nil {
		return fmt.Errorf("executor: lock lease: %w", err)
	}
	if ownerID != input.Lease.OwnerID || fencingToken != input.Lease.FencingToken {
		return ErrLeaseLost
	}
	if !expiresAt.After(now) {
		return ErrLeaseLost
	}

	// 2. Persist runtime state with optimistic step_count check.
	var existingStepCount int
	err = tx.QueryRow(ctx, `
		SELECT step_count FROM operation_runtime_states
		WHERE operation_id = $1 FOR UPDATE`, input.OperationID,
	).Scan(&existingStepCount)
	if errors.Is(err, pgx.ErrNoRows) {
		_, insertErr := tx.Exec(ctx, `
			INSERT INTO operation_runtime_states (
				operation_id, state, step_count, status, wait_kind, wait_token,
				timeout_at, lease_owner, fencing_token, created_at, updated_at
			) VALUES ($1, $2::jsonb, $3, $4, NULLIF($5, ''), NULLIF($6, ''),
				$7, $8, $9, $10, $10)`,
			input.OperationID, string(encoded), state.StepCount, string(state.Status),
			waitKind, waitToken, timeoutAt, input.Lease.OwnerID, input.Lease.FencingToken, now,
		)
		if insertErr != nil {
			return fmt.Errorf("executor: insert runtime state: %w", insertErr)
		}
	} else if err != nil {
		return fmt.Errorf("executor: load runtime state lock: %w", err)
	} else {
		if existingStepCount != input.PreviousStepCount {
			return ErrStateConflict
		}
		_, updateErr := tx.Exec(ctx, `
			UPDATE operation_runtime_states
			SET state = $2::jsonb, step_count = $3, status = $4,
			    wait_kind = NULLIF($5, ''), wait_token = NULLIF($6, ''),
			    timeout_at = $7, lease_owner = $8, fencing_token = $9, updated_at = $10
			WHERE operation_id = $1`,
			input.OperationID, string(encoded), state.StepCount, string(state.Status),
			waitKind, waitToken, timeoutAt, input.Lease.OwnerID, input.Lease.FencingToken, now,
		)
		if updateErr != nil {
			return fmt.Errorf("executor: update runtime state: %w", updateErr)
		}
	}

	// 3. Update agent_operations summary/status.
	completionReason := input.CompletionReason
	if completionReason == "" {
		completionReason = completionReasonForStatus(state.Status)
	}
	if err := s.syncOperationRowTx(ctx, tx, state, completionReason, now); err != nil {
		return err
	}

	// 4. Insert interventions atomically.
	for _, plan := range input.Interventions {
		adjusted := plan
		if adjusted.StepIndex == 0 && state.StepCount > 0 {
			adjusted.StepIndex = state.StepCount
		}
		if _, err := insertInterventionPlanTx(ctx, tx, input.OperationID, adjusted, now); err != nil {
			return err
		}
	}

	// 5. Close pending interventions when terminal.
	if state.Status.IsTerminal() {
		status := input.TerminalInterventionStatus
		if status == "" {
			status = "cancelled"
			if state.Status == runtime.StatusError && state.Error != nil && state.Error.Code == "timeout" {
				status = "timed_out"
			}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE agent_interventions
			SET status = $2, resolved_at = COALESCE(resolved_at, $3), updated_at = $3,
			    version = version + 1
			WHERE operation_id = $1 AND status IN ('pending', 'published', 'resolving')`,
			input.OperationID, status, now,
		); err != nil {
			return fmt.Errorf("executor: close interventions: %w", err)
		}
	}

	// 6. Atomically enqueue the next step and/or timeout job.
	if input.NextJob != nil {
		if s.queue == nil {
			return errors.New("executor: queue client is not configured")
		}
		if _, err := s.queue.EnqueueTx(ctx, tx, *input.NextJob, &queue.InsertOpts{
			MaxAttempts: 3,
			Tags:        []string{"agent_operation", string(input.NextJob.Input.Kind)},
			Unique:      &queue.UniqueOpts{ByArgs: true},
		}); err != nil {
			return fmt.Errorf("executor: enqueue next step: %w", err)
		}
	}
	if input.TimeoutJob != nil {
		if s.queue == nil {
			return errors.New("executor: queue client is not configured")
		}
		if _, err := s.queue.EnqueueTx(ctx, tx, *input.TimeoutJob, &queue.InsertOpts{
			MaxAttempts: 3,
			ScheduledAt: input.TimeoutJob.Deadline.UTC(),
			Tags:        []string{"agent_operation", "timeout"},
			Unique:      &queue.UniqueOpts{ByArgs: true},
		}); err != nil {
			return fmt.Errorf("executor: enqueue timeout: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("executor: commit step: %w", err)
	}
	s.mirrorState(ctx, state)
	return nil
}

// EnqueueStep inserts one step job, optionally clearing the persisted wait
// token atomically so stale timeout jobs are ignored.
func (s *PGOperationStore) EnqueueStep(
	ctx context.Context,
	args StepJobArgs,
	clearWait bool,
) (queue.InsertResult, error) {
	if s == nil || s.pool == nil {
		return queue.InsertResult{}, errors.New("executor: operation pool is not configured")
	}
	if s.queue == nil {
		return queue.InsertResult{}, errors.New("executor: queue client is not configured")
	}
	now := s.clock().UTC()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return queue.InsertResult{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if clearWait {
		if _, err := tx.Exec(ctx, `
			UPDATE operation_runtime_states
			SET wait_kind = NULL, wait_token = NULL, timeout_at = NULL, updated_at = $2
			WHERE operation_id = $1`, args.OperationID, now); err != nil {
			return queue.InsertResult{}, err
		}
	}
	result, err := s.queue.EnqueueTx(ctx, tx, args, &queue.InsertOpts{
		MaxAttempts: 3,
		Tags:        []string{"agent_operation", string(args.Input.Kind)},
		Unique:      &queue.UniqueOpts{ByArgs: true},
	})
	if err != nil {
		return queue.InsertResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return queue.InsertResult{}, err
	}
	return result, nil
}

// ExpiredWait describes one waiting operation whose timeout elapsed.
type ExpiredWait struct {
	OperationID string
	WaitKind    string
	WaitToken   string
	TimeoutAt   time.Time
}

// ListExpiredWaits returns waiting runtime states whose timeout_at <= now.
func (s *PGOperationStore) ListExpiredWaits(ctx context.Context, now time.Time, limit int) ([]ExpiredWait, error) {
	if s == nil || s.pool == nil {
		return nil, errors.New("executor: operation pool is not configured")
	}
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `
		SELECT operation_id, COALESCE(wait_kind, ''), COALESCE(wait_token, ''), timeout_at
		FROM operation_runtime_states
		WHERE status IN ('waiting_for_human', 'waiting_for_client', 'waiting_for_async_tool')
		  AND timeout_at IS NOT NULL AND timeout_at <= $1
		ORDER BY timeout_at ASC LIMIT $2`, now.UTC(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ExpiredWait, 0)
	for rows.Next() {
		var item ExpiredWait
		if err := rows.Scan(&item.OperationID, &item.WaitKind, &item.WaitToken, &item.TimeoutAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// StartOperation inserts the operation row/runtime state and atomically
// enqueues the initial init step job.
func (s *PGOperationStore) StartOperation(
	ctx context.Context,
	input StartOperationInput,
) (runtime.AgentState, error) {
	if s == nil || s.pool == nil {
		return runtime.AgentState{}, errors.New("executor: operation pool is not configured")
	}
	if input.OperationID == "" || input.UserID == "" {
		return runtime.AgentState{}, errors.New("executor: operationId and userId are required")
	}
	now := s.clock().UTC()
	state := runtime.NewState(input.OperationID, now)
	state.UserID = input.UserID
	state.WorkspaceID = input.WorkspaceID
	state.AgentID = input.AgentID
	state.TopicID = input.TopicID
	state.ThreadID = input.ThreadID
	state.Model = input.Model
	state.Provider = input.Provider
	state.MaxSteps = input.MaxSteps
	state.TimeLimit = input.TimeLimit
	state.CostLimit = input.CostLimit
	state.Metadata = input.Metadata
	encoded, err := json.Marshal(state)
	if err != nil {
		return runtime.AgentState{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return runtime.AgentState{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	// Idempotent replay: an existing runtime state wins and no operation row
	// or job is overwritten/re-enqueued.
	var existingRaw []byte
	loadErr := tx.QueryRow(ctx, `
		SELECT state FROM operation_runtime_states
		WHERE operation_id = $1 FOR UPDATE`, input.OperationID,
	).Scan(&existingRaw)
	if loadErr == nil {
		var existing runtime.AgentState
		if unmarshalErr := json.Unmarshal(existingRaw, &existing); unmarshalErr != nil {
			return runtime.AgentState{}, unmarshalErr
		}
		if err := tx.Commit(ctx); err != nil {
			return runtime.AgentState{}, err
		}
		return existing, nil
	}
	if !errors.Is(loadErr, pgx.ErrNoRows) {
		return runtime.AgentState{}, loadErr
	}

	// Ensure the agent_operations row exists without clobbering a row created
	// earlier by OperationService.CreateOperation.
	var agentID, topicID, threadID, modelName, provider, workspaceID any
	if input.AgentID != "" {
		agentID = input.AgentID
	}
	if input.TopicID != "" {
		topicID = input.TopicID
	}
	if input.ThreadID != "" {
		threadID = input.ThreadID
	}
	if input.Model != "" {
		modelName = input.Model
	}
	if input.Provider != "" {
		provider = input.Provider
	}
	if input.WorkspaceID != "" {
		workspaceID = input.WorkspaceID
	}
	metadataJSON, _ := json.Marshal(input.Metadata)
	if _, err := tx.Exec(ctx, `
		INSERT INTO agent_operations (
			id, user_id, agent_id, topic_id, thread_id, status, step_count,
			max_steps, currency, model, provider, metadata, accessed_at,
			created_at, updated_at, workspace_id
		) VALUES (
			$1, $2, $3, $4, $5, 'idle', 0,
			$6, 'USD', $7, $8, $9::jsonb, $10,
			$10, $10, $11
		)
		ON CONFLICT (id) DO NOTHING`,
		input.OperationID, input.UserID, agentID, topicID, threadID,
		state.MaxSteps, modelName, provider, string(metadataJSON), now, workspaceID,
	); err != nil {
		return runtime.AgentState{}, fmt.Errorf("executor: ensure agent_operations: %w", err)
	}
	var existingOwner string
	if err := tx.QueryRow(ctx,
		`SELECT user_id FROM agent_operations WHERE id = $1`, input.OperationID,
	).Scan(&existingOwner); err != nil {
		return runtime.AgentState{}, err
	}
	if existingOwner != input.UserID {
		return runtime.AgentState{}, errors.New("executor: operation id belongs to another user")
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO operation_runtime_states (
			operation_id, state, step_count, status, created_at, updated_at
		) VALUES ($1, $2::jsonb, $3, $4, $5, $5)`,
		input.OperationID, string(encoded), state.StepCount, string(state.Status), now,
	); err != nil {
		return runtime.AgentState{}, err
	}
	job := StepJobArgs{
		OperationID: input.OperationID,
		Input: runtime.StepInput{
			Kind:        runtime.StepInit,
			UserMessage: input.UserMessage,
		},
	}
	if s.queue == nil {
		return runtime.AgentState{}, errors.New("executor: queue client is not configured")
	}
	if _, err := s.queue.EnqueueTx(ctx, tx, job, &queue.InsertOpts{
		MaxAttempts: 3,
		Tags:        []string{"agent_operation", string(runtime.StepInit)},
		Unique:      &queue.UniqueOpts{ByArgs: true},
	}); err != nil {
		return runtime.AgentState{}, fmt.Errorf("executor: enqueue init step: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return runtime.AgentState{}, err
	}
	s.mirrorState(ctx, state)
	return state, nil
}

func (s *PGOperationStore) syncOperationRowTx(
	ctx context.Context,
	tx pgx.Tx,
	state runtime.AgentState,
	completionReason string,
	now time.Time,
) error {
	if state.UserID == "" {
		var userID string
		err := tx.QueryRow(ctx,
			`SELECT user_id FROM agent_operations WHERE id = $1`, state.OperationID,
		).Scan(&userID)
		if err != nil {
			return fmt.Errorf("executor: operation owner missing: %w", err)
		}
		state.UserID = userID
	}
	status := string(state.Status)
	if status == "" {
		status = string(runtime.StatusIdle)
	}
	if completionReason == "" {
		completionReason = completionReasonForStatus(state.Status)
	}
	var completionReasonArg any
	if completionReason != "" {
		completionReasonArg = completionReason
	}
	var startedAt any
	if state.Status != runtime.StatusIdle {
		startedAt = now
	}
	var completedAt any
	if state.Status.IsTerminal() {
		completedAt = now
	}
	var interruptionJSON, errorJSON any
	if state.Interruption != nil {
		if encoded, err := json.Marshal(state.Interruption); err == nil {
			interruptionJSON = string(encoded)
		}
	}
	if state.Error != nil {
		if encoded, err := json.Marshal(state.Error); err == nil {
			errorJSON = string(encoded)
		}
	}
	usageJSON, _ := json.Marshal(usageMap(state))
	costLimitJSON, _ := json.Marshal(state.CostLimit)
	metadataJSON, _ := json.Marshal(state.Metadata)
	totalCost := float64(state.Usage.CostMicroUSD) / 1_000_000
	humanInterventions := humanInterventionCount(state)
	var workspaceID any
	if state.WorkspaceID != "" {
		workspaceID = state.WorkspaceID
	}
	var agentID, topicID, threadID, model, provider any
	if state.AgentID != "" {
		agentID = state.AgentID
	}
	if state.TopicID != "" {
		topicID = state.TopicID
	}
	if state.ThreadID != "" {
		threadID = state.ThreadID
	}
	if state.Model != "" {
		model = state.Model
	}
	if state.Provider != "" {
		provider = state.Provider
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO agent_operations (
			id, user_id, agent_id, topic_id, thread_id, status, completion_reason,
			started_at, completed_at, step_count, max_steps, force_finish,
			interruption, error, total_cost, currency, total_input_tokens,
			total_output_tokens, total_tokens, llm_calls, tool_calls,
			human_interventions, usage, cost_limit, model, provider, metadata,
			accessed_at, created_at, updated_at, workspace_id
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7,
			$8, $9, $10, $11, $12,
			$13::jsonb, $14::jsonb, $15, 'USD', $16,
			$17, $18, $19, $20,
			$21, $22::jsonb, $23::jsonb, $24, $25, $26::jsonb,
			$27, $27, $27, $28
		)
		ON CONFLICT (id) DO UPDATE SET
			status = EXCLUDED.status,
			completion_reason = EXCLUDED.completion_reason,
			started_at = COALESCE(agent_operations.started_at, EXCLUDED.started_at),
			completed_at = EXCLUDED.completed_at,
			step_count = EXCLUDED.step_count,
			max_steps = EXCLUDED.max_steps,
			force_finish = EXCLUDED.force_finish,
			interruption = EXCLUDED.interruption,
			error = EXCLUDED.error,
			total_cost = EXCLUDED.total_cost,
			currency = EXCLUDED.currency,
			total_input_tokens = EXCLUDED.total_input_tokens,
			total_output_tokens = EXCLUDED.total_output_tokens,
			total_tokens = EXCLUDED.total_tokens,
			llm_calls = EXCLUDED.llm_calls,
			tool_calls = EXCLUDED.tool_calls,
			human_interventions = COALESCE(EXCLUDED.human_interventions, agent_operations.human_interventions),
			usage = EXCLUDED.usage,
			cost_limit = EXCLUDED.cost_limit,
			model = COALESCE(EXCLUDED.model, agent_operations.model),
			provider = COALESCE(EXCLUDED.provider, agent_operations.provider),
			metadata = CASE WHEN EXCLUDED.metadata = 'null'::jsonb THEN agent_operations.metadata ELSE EXCLUDED.metadata END,
			updated_at = EXCLUDED.updated_at,
			accessed_at = EXCLUDED.accessed_at`,
		state.OperationID, state.UserID, agentID, topicID, threadID, status,
		completionReasonArg, startedAt, completedAt, state.StepCount, state.MaxSteps,
		state.ForceFinish, interruptionJSON, errorJSON, totalCost,
		state.Usage.PromptTokens, state.Usage.CompletionTokens, state.Usage.TotalTokens,
		state.Usage.LLMCalls, state.Usage.ToolCalls, humanInterventions,
		string(usageJSON), string(costLimitJSON), model, provider, string(metadataJSON),
		now, workspaceID,
	)
	if err != nil {
		return fmt.Errorf("executor: sync agent_operations: %w", err)
	}
	return nil
}

func usageMap(state runtime.AgentState) map[string]any {
	return map[string]any{
		"llmCalls":         state.Usage.LLMCalls,
		"promptTokens":     state.Usage.PromptTokens,
		"completionTokens": state.Usage.CompletionTokens,
		"totalTokens":      state.Usage.TotalTokens,
		"cachedTokens":     state.Usage.CachedTokens,
		"reasoningTokens":  state.Usage.ReasoningTokens,
		"toolCalls":        state.Usage.ToolCalls,
		"subAgentCalls":    state.Usage.SubAgentCalls,
		"costMicroUsd":     state.Usage.CostMicroUSD,
	}
}

func humanInterventionCount(state runtime.AgentState) int {
	if state.Metadata == nil {
		return 0
	}
	switch value := state.Metadata["humanInterventions"].(type) {
	case int:
		return value
	case int64:
		return int(value)
	case float64:
		return int(value)
	default:
		return 0
	}
}

func completionReasonForStatus(status runtime.Status) string {
	switch status {
	case runtime.StatusDone:
		return "done"
	case runtime.StatusError:
		return "error"
	case runtime.StatusInterrupted:
		return "interrupted"
	case runtime.StatusWaitingForHuman:
		return "waiting_for_human"
	case runtime.StatusWaitingForAsyncTool:
		return "waiting_for_async_tool"
	case runtime.StatusWaitingForClient:
		return "waiting_for_client"
	default:
		return ""
	}
}

func (s *PGOperationStore) mirrorState(ctx context.Context, state runtime.AgentState) {
	if s == nil || s.stateManager == nil {
		return
	}
	encoded, err := json.Marshal(state)
	if err != nil {
		s.logger.WarnContext(ctx, "executor: encode runtime state mirror", "operation_id", state.OperationID, "error", err)
		return
	}
	metadata := map[string]string{
		"status":     string(state.Status),
		"stepCount":  fmt.Sprintf("%d", state.StepCount),
		"totalSteps": fmt.Sprintf("%d", state.StepCount),
		"totalCost":  fmt.Sprintf("%.6f", float64(state.Usage.CostMicroUSD)/1_000_000),
	}
	if state.UserID != "" {
		metadata["userId"] = state.UserID
	}
	if state.WorkspaceID != "" {
		metadata["workspaceId"] = state.WorkspaceID
	}
	if err := s.stateManager.SaveState(ctx, state.OperationID, encoded, metadata); err != nil {
		s.logger.WarnContext(ctx, "executor: mirror runtime state to Redis failed", "operation_id", state.OperationID, "error", err)
	}
}

// AppendMessage implements runtime.MessageStore.
func (s *PGOperationStore) AppendMessage(ctx context.Context, operationID string, message model.Message) error {
	return s.upsertMessage(ctx, operationID, message)
}

// UpsertMessage implements runtime.MessageStore.
func (s *PGOperationStore) UpsertMessage(ctx context.Context, operationID string, message model.Message) error {
	return s.upsertMessage(ctx, operationID, message)
}

func (s *PGOperationStore) upsertMessage(ctx context.Context, operationID string, message model.Message) error {
	if s == nil || s.pool == nil {
		return errors.New("executor: operation pool is not configured")
	}
	if operationID == "" {
		return errors.New("executor: operationId is required")
	}
	if message.ID == "" {
		message.ID = fmt.Sprintf("msg:%d", s.clock().UTC().UnixNano())
	}
	encoded, err := json.Marshal(message)
	if err != nil {
		return err
	}
	now := s.clock().UTC()
	_, err = s.pool.Exec(ctx, `
		INSERT INTO operation_messages (operation_id, message_id, message, created_at, updated_at)
		VALUES ($1, $2, $3::jsonb, $4, $4)
		ON CONFLICT (operation_id, message_id)
		DO UPDATE SET message = EXCLUDED.message, updated_at = EXCLUDED.updated_at`,
		operationID, message.ID, string(encoded), now,
	)
	return err
}

// QueryMessages implements runtime.MessageStore.
func (s *PGOperationStore) QueryMessages(ctx context.Context, query runtime.MessageQuery) ([]model.Message, error) {
	if s == nil || s.pool == nil {
		return nil, errors.New("executor: operation pool is not configured")
	}
	if query.OperationID == "" {
		return nil, errors.New("executor: operationId is required")
	}
	limit := query.Limit
	if limit <= 0 {
		limit = 1000
	}
	rows, err := s.pool.Query(ctx, `
		SELECT message FROM operation_messages
		WHERE operation_id = $1 ORDER BY seq ASC LIMIT $2`,
		query.OperationID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	messages := make([]model.Message, 0)
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var message model.Message
		if err := json.Unmarshal(raw, &message); err != nil {
			return nil, err
		}
		messages = append(messages, message)
	}
	return messages, rows.Err()
}

// AcquireLease implements runtime.OperationStore.
func (s *PGOperationStore) AcquireLease(ctx context.Context, request runtime.LeaseRequest) (runtime.Lease, error) {
	return s.leases.AcquireLease(ctx, request)
}

// ReleaseLease implements runtime.OperationStore.
func (s *PGOperationStore) ReleaseLease(ctx context.Context, lease runtime.Lease) error {
	return s.leases.ReleaseLease(ctx, lease)
}

var _ runtime.OperationStore = (*PGOperationStore)(nil)
