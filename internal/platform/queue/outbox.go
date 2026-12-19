package queue

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Outbox constants mirror the baseline fts_search_sync_outbox schema and the
// FtsSearchSyncOutboxRepository strategy (packages/database/src/repositories/
// ftsSearchSyncOutbox/index.ts).
const (
	// OutboxTable is the baseline transactional outbox table consumed by the
	// FTS search sync pipeline.
	OutboxTable = "fts_search_sync_outbox"

	// OutboxDefaultClaimLimit is the default number of rows a claim fetches.
	OutboxDefaultClaimLimit = 100
	// OutboxDefaultLeaseDuration is the exclusive claim lease (5 minutes).
	OutboxDefaultLeaseDuration = 5 * time.Minute
	// OutboxDefaultMaxAttempts matches FTS_SEARCH_SYNC_MAX_ATTEMPTS (about one
	// day of capped exponential backoff).
	OutboxDefaultMaxAttempts = 36
	// OutboxDefaultBackoffBase is the minimum retry delay.
	OutboxDefaultBackoffBase = 30 * time.Second
	// OutboxDefaultBackoffCap is the maximum retry delay.
	OutboxDefaultBackoffCap = time.Hour
	// OutboxMaxErrorLength truncates last_error, matching errorMessage().
	OutboxMaxErrorLength = 2000

	// OutboxPriorityDestructive is the priority used for destructive or scope
	// changes (priority zero runs first).
	OutboxPriorityDestructive int16 = 0
	// OutboxPriorityDefault is the baseline column default priority.
	OutboxPriorityDefault int16 = 10

	leaseExpiredLastError = "FTS search sync lease expired before settlement"
)

var (
	// ErrNilOutboxDB is returned when NewOutbox is called without a database.
	ErrNilOutboxDB = errors.New("queue: nil outbox database")
	// ErrInvalidOutboxConfig is returned for negative or inconsistent config.
	ErrInvalidOutboxConfig = errors.New("queue: invalid outbox config")
	// ErrInvalidOutboxItem is returned when an outbox write lacks entity or
	// document_id.
	ErrInvalidOutboxItem = errors.New("queue: invalid outbox item")
	// ErrInvalidOutboxEntry is returned when a claimed entry used for
	// settlement lacks its identity or lease token.
	ErrInvalidOutboxEntry = errors.New("queue: invalid outbox entry")
)

// OutboxDB is the subset of *pgxpool.Pool and pgx.Tx the outbox needs.
type OutboxDB interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// OutboxConfig tunes the claim lease and retry policy. Zero values use the
// baseline defaults.
type OutboxConfig struct {
	// LeaseDuration is how long a claimed row stays leased before another
	// claim may take it over as an expired lease.
	LeaseDuration time.Duration
	// MaxAttempts is the total attempt budget before a row is dead-lettered.
	MaxAttempts int
	// BackoffBase is the minimum delay before a retry becomes available.
	BackoffBase time.Duration
	// BackoffCap caps the exponential retry delay.
	BackoffCap time.Duration
}

func (c OutboxConfig) withDefaults() (OutboxConfig, error) {
	if c.LeaseDuration < 0 || c.BackoffBase < 0 || c.BackoffCap < 0 || c.MaxAttempts < 0 {
		return OutboxConfig{}, fmt.Errorf("%w: durations and MaxAttempts must not be negative", ErrInvalidOutboxConfig)
	}
	if c.LeaseDuration == 0 {
		c.LeaseDuration = OutboxDefaultLeaseDuration
	}
	if c.MaxAttempts == 0 {
		c.MaxAttempts = OutboxDefaultMaxAttempts
	}
	if c.BackoffBase == 0 {
		c.BackoffBase = OutboxDefaultBackoffBase
	}
	if c.BackoffCap == 0 {
		c.BackoffCap = OutboxDefaultBackoffCap
	}
	if c.BackoffCap < c.BackoffBase {
		return OutboxConfig{}, fmt.Errorf("%w: backoff cap %s is below base %s", ErrInvalidOutboxConfig, c.BackoffCap, c.BackoffBase)
	}
	return c, nil
}

// Outbox is the PostgreSQL store for the FTS search sync outbox. All state
// transitions use database time (now()) so multiple processes share one clock.
type Outbox struct {
	db  OutboxDB
	cfg OutboxConfig
}

// NewOutbox creates an outbox store over db with cfg defaults applied.
func NewOutbox(db OutboxDB, cfg OutboxConfig) (*Outbox, error) {
	if db == nil {
		return nil, ErrNilOutboxDB
	}
	resolved, err := cfg.withDefaults()
	if err != nil {
		return nil, err
	}
	return &Outbox{db: db, cfg: resolved}, nil
}

// OutboxItem is one document change to enqueue. Priority 0 is destructive and
// runs first; OutboxPriorityDefault is 10. Repeated items for the same
// (entity, document_id) coalesce into one row.
type OutboxItem struct {
	Entity     string
	DocumentID string
	Priority   int16
}

// OutboxEntry is one claimed outbox row. LeaseToken is an opaque fencing
// token; every settlement (Acknowledge, Fail, Release) must echo the claim's
// entry unchanged.
type OutboxEntry struct {
	ID          string
	Entity      string
	DocumentID  string
	Revision    int64
	LeaseToken  string
	Priority    int16
	Attempts    int32
	AvailableAt time.Time
}

// OutboxFailure reports a failed delivery for a claimed entry. Permanent
// failures dead-letter immediately; otherwise the row is retried with
// exponential backoff until MaxAttempts is reached.
type OutboxFailure struct {
	OutboxEntry
	Err       error
	Permanent bool
}

// OutboxFailResult reports how many rows were updated and how many of those
// were dead-lettered.
type OutboxFailResult struct {
	Updated int64
	Dead    int64
}

// OutboxDeadLetter is a terminal outbox row awaiting inspection. A newer
// change to the same (entity, document_id) revives it via the enqueue upsert.
type OutboxDeadLetter struct {
	ID          string
	Entity      string
	DocumentID  string
	Revision    int64
	Priority    int16
	Attempts    int32
	LastError   string
	DeadAt      time.Time
	AvailableAt time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Enqueue coalesces items into the outbox outside a caller transaction.
func (o *Outbox) Enqueue(ctx context.Context, items []OutboxItem) (int64, error) {
	return o.enqueue(ctx, o.db, items)
}

// EnqueueTx writes coalesced items through tx so they commit or roll back with
// the caller's business transaction.
func (o *Outbox) EnqueueTx(ctx context.Context, tx pgx.Tx, items []OutboxItem) (int64, error) {
	if tx == nil {
		return 0, ErrNilTx
	}
	return o.enqueue(ctx, tx, items)
}

func (o *Outbox) enqueue(ctx context.Context, db OutboxDB, items []OutboxItem) (int64, error) {
	if len(items) == 0 {
		return 0, nil
	}
	entities, documents, priorities, err := outboxEnqueueArgs(items)
	if err != nil {
		return 0, err
	}
	tag, err := db.Exec(ctx, enqueueOutboxSQL, entities, documents, priorities)
	if err != nil {
		return 0, fmt.Errorf("queue: enqueue outbox: %w", err)
	}
	return tag.RowsAffected(), nil
}

func outboxEnqueueArgs(items []OutboxItem) ([]string, []string, []int16, error) {
	entities := make([]string, len(items))
	documents := make([]string, len(items))
	priorities := make([]int16, len(items))
	for i, item := range items {
		if item.Entity == "" || item.DocumentID == "" {
			return nil, nil, nil, fmt.Errorf("%w: item %d requires entity and document_id", ErrInvalidOutboxItem, i)
		}
		entities[i] = item.Entity
		documents[i] = item.DocumentID
		priorities[i] = item.Priority
	}
	return entities, documents, priorities, nil
}

// Claim leases up to limit ready rows, prioritizing expired-lease recovery
// before selecting by priority, available_at and revision. Non-positive limit
// uses OutboxDefaultClaimLimit.
func (o *Outbox) Claim(ctx context.Context, limit int) ([]OutboxEntry, error) {
	if limit <= 0 {
		limit = OutboxDefaultClaimLimit
	}
	rows, err := o.db.Query(
		ctx,
		claimOutboxSQL,
		limit,
		o.cfg.LeaseDuration.Seconds(),
		o.cfg.BackoffBase.Seconds(),
		o.cfg.BackoffCap.Seconds(),
		o.cfg.MaxAttempts,
	)
	if err != nil {
		return nil, fmt.Errorf("queue: claim outbox: %w", err)
	}
	defer rows.Close()

	var entries []OutboxEntry
	for rows.Next() {
		var entry OutboxEntry
		if err := rows.Scan(
			&entry.ID,
			&entry.Entity,
			&entry.DocumentID,
			&entry.Revision,
			&entry.LeaseToken,
			&entry.Priority,
			&entry.Attempts,
			&entry.AvailableAt,
		); err != nil {
			return nil, fmt.Errorf("queue: scan claimed outbox row: %w", err)
		}
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("queue: read claimed outbox rows: %w", err)
	}
	return entries, nil
}

// Acknowledge deletes settled entries. It returns the number of rows removed;
// entries whose lease token or revision no longer match are left untouched.
func (o *Outbox) Acknowledge(ctx context.Context, entries []OutboxEntry) (int64, error) {
	if len(entries) == 0 {
		return 0, nil
	}
	entities, documents, revisions, tokens, err := splitOutboxEntries(entries, "acknowledge")
	if err != nil {
		return 0, err
	}
	var count int64
	if err := o.db.QueryRow(ctx, acknowledgeOutboxSQL, entities, documents, revisions, tokens).Scan(&count); err != nil {
		return 0, fmt.Errorf("queue: acknowledge outbox: %w", err)
	}
	return count, nil
}

// Fail records failed deliveries. Each matched entry gets attempts + 1,
// last_error, locked_until cleared, and a backed-off available_at (unchanged
// for permanent failures). It is dead-lettered when marked permanent or when
// attempts reaches MaxAttempts.
func (o *Outbox) Fail(ctx context.Context, failures []OutboxFailure) (OutboxFailResult, error) {
	if len(failures) == 0 {
		return OutboxFailResult{}, nil
	}
	count := len(failures)
	entities := make([]string, count)
	documents := make([]string, count)
	revisions := make([]int64, count)
	tokens := make([]string, count)
	lastErrors := make([]string, count)
	permanents := make([]bool, count)
	for i, failure := range failures {
		if failure.Entity == "" || failure.DocumentID == "" || failure.LeaseToken == "" || failure.Revision == 0 {
			return OutboxFailResult{}, fmt.Errorf("%w: failure %d requires entity, document_id, revision and lease_token", ErrInvalidOutboxEntry, i)
		}
		entities[i] = failure.Entity
		documents[i] = failure.DocumentID
		revisions[i] = failure.Revision
		tokens[i] = failure.LeaseToken
		lastErrors[i] = formatOutboxError(failure.Err)
		permanents[i] = failure.Permanent
	}
	var result OutboxFailResult
	if err := o.db.QueryRow(
		ctx,
		failOutboxSQL,
		o.cfg.BackoffBase.Seconds(),
		o.cfg.BackoffCap.Seconds(),
		o.cfg.MaxAttempts,
		entities,
		documents,
		revisions,
		tokens,
		lastErrors,
		permanents,
	).Scan(&result.Updated, &result.Dead); err != nil {
		return OutboxFailResult{}, fmt.Errorf("queue: fail outbox entries: %w", err)
	}
	return result, nil
}

// Release abandons a claim without counting an attempt, clearing locked_until
// so the row can be claimed again once available_at permits.
func (o *Outbox) Release(ctx context.Context, entries []OutboxEntry) (int64, error) {
	if len(entries) == 0 {
		return 0, nil
	}
	entities, documents, revisions, tokens, err := splitOutboxEntries(entries, "release")
	if err != nil {
		return 0, err
	}
	var count int64
	if err := o.db.QueryRow(ctx, releaseOutboxSQL, entities, documents, revisions, tokens).Scan(&count); err != nil {
		return 0, fmt.Errorf("queue: release outbox entries: %w", err)
	}
	return count, nil
}

// HasDeadLetters reports whether any row is parked with dead_at set.
func (o *Outbox) HasDeadLetters(ctx context.Context) (bool, error) {
	var exists bool
	if err := o.db.QueryRow(ctx, hasDeadLettersSQL).Scan(&exists); err != nil {
		return false, fmt.Errorf("queue: check outbox dead letters: %w", err)
	}
	return exists, nil
}

// DeadLetters lists dead-lettered rows ordered by dead_at, revision.
// Non-positive limit uses OutboxDefaultClaimLimit.
func (o *Outbox) DeadLetters(ctx context.Context, limit int) ([]OutboxDeadLetter, error) {
	if limit <= 0 {
		limit = OutboxDefaultClaimLimit
	}
	rows, err := o.db.Query(ctx, deadLettersSQL, limit)
	if err != nil {
		return nil, fmt.Errorf("queue: list outbox dead letters: %w", err)
	}
	defer rows.Close()

	var letters []OutboxDeadLetter
	for rows.Next() {
		var letter OutboxDeadLetter
		if err := rows.Scan(
			&letter.ID,
			&letter.Entity,
			&letter.DocumentID,
			&letter.Revision,
			&letter.Priority,
			&letter.Attempts,
			&letter.LastError,
			&letter.DeadAt,
			&letter.AvailableAt,
			&letter.CreatedAt,
			&letter.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("queue: scan outbox dead letter: %w", err)
		}
		letters = append(letters, letter)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("queue: read outbox dead letters: %w", err)
	}
	return letters, nil
}

func splitOutboxEntries(entries []OutboxEntry, action string) (
	entities []string,
	documents []string,
	revisions []int64,
	tokens []string,
	err error,
) {
	entities = make([]string, len(entries))
	documents = make([]string, len(entries))
	revisions = make([]int64, len(entries))
	tokens = make([]string, len(entries))
	for i, entry := range entries {
		if entry.Entity == "" || entry.DocumentID == "" || entry.LeaseToken == "" || entry.Revision == 0 {
			return nil, nil, nil, nil, fmt.Errorf("%w: cannot %s entry %d without entity, document_id, revision and lease_token", ErrInvalidOutboxEntry, action, i)
		}
		entities[i] = entry.Entity
		documents[i] = entry.DocumentID
		revisions[i] = entry.Revision
		tokens[i] = entry.LeaseToken
	}
	return entities, documents, revisions, tokens, nil
}

func formatOutboxError(err error) string {
	if err == nil {
		return "unknown error"
	}
	msg := err.Error()
	runes := []rune(msg)
	if len(runes) > OutboxMaxErrorLength {
		return string(runes[:OutboxMaxErrorLength])
	}
	return msg
}

// enqueueOutboxSQL mirrors the baseline capture trigger's enqueue upsert:
// coalesce on (entity, document_id), reset failure/lease state, keep the
// lowest priority, and allocate a new revision after locking the row.
const enqueueOutboxSQL = `
INSERT INTO fts_search_sync_outbox (entity, document_id, priority)
SELECT entity, document_id, MIN(priority) AS priority
FROM unnest($1::text[], $2::text[], $3::smallint[]) AS item(entity, document_id, priority)
WHERE document_id IS NOT NULL AND document_id <> ''
GROUP BY entity, document_id
ORDER BY entity, document_id
ON CONFLICT (entity, document_id) DO UPDATE SET
    attempts = 0,
    available_at = now(),
    dead_at = NULL,
    last_error = NULL,
    locked_until = NULL,
    priority = LEAST(fts_search_sync_outbox.priority, EXCLUDED.priority),
    revision = nextval('fts_search_sync_revision_seq'),
    updated_at = now()`

// claimOutboxSQL mirrors FtsSearchSyncOutboxRepository.claim: expired leases
// are re-queued (attempt +1, exponential backoff, dead at max attempts) before
// ready rows are leased with SKIP LOCKED.
const claimOutboxSQL = `
WITH expired_candidates AS MATERIALIZED (
    SELECT entity, document_id
    FROM fts_search_sync_outbox
    WHERE locked_until <= now()
      AND dead_at IS NULL
    ORDER BY locked_until, revision
    LIMIT $1
    FOR UPDATE SKIP LOCKED
), expired AS MATERIALIZED (
    UPDATE fts_search_sync_outbox AS outbox
    SET attempts = outbox.attempts + 1,
        available_at = now() + make_interval(
          secs => GREATEST($3::double precision, LEAST(POWER(2, outbox.attempts)::double precision, $4::double precision))
        ),
        dead_at = CASE
          WHEN outbox.attempts + 1 >= $5 THEN now()
          ELSE outbox.dead_at
        END,
        last_error = '` + leaseExpiredLastError + `',
        locked_until = NULL,
        updated_at = now()
    FROM expired_candidates
    WHERE outbox.entity = expired_candidates.entity
      AND outbox.document_id = expired_candidates.document_id
    RETURNING outbox.entity, outbox.document_id
), candidates AS (
    SELECT entity, document_id, revision
    FROM fts_search_sync_outbox
    WHERE available_at <= now()
      AND locked_until IS NULL
      AND dead_at IS NULL
      AND NOT EXISTS (
        SELECT 1
        FROM expired
        WHERE expired.entity = fts_search_sync_outbox.entity
          AND expired.document_id = fts_search_sync_outbox.document_id
      )
    ORDER BY priority, available_at, revision
    LIMIT $1
    FOR UPDATE SKIP LOCKED
), claimed AS (
    UPDATE fts_search_sync_outbox AS outbox
    SET locked_until = now() + make_interval(secs => $2::double precision),
        updated_at = now()
    FROM candidates
    WHERE outbox.entity = candidates.entity
      AND outbox.document_id = candidates.document_id
      AND outbox.revision = candidates.revision
    RETURNING outbox.id::text AS id,
              outbox.entity,
              outbox.document_id,
              outbox.revision,
              EXTRACT(EPOCH FROM outbox.locked_until)::text AS lease_token,
              outbox.priority,
              outbox.attempts,
              outbox.available_at
)
SELECT id, entity, document_id, revision, lease_token, priority, attempts, available_at
FROM claimed
ORDER BY priority, available_at, revision`

// acknowledgeOutboxSQL deletes only rows still bound to the exact lease token
// and revision, matching acknowledgeMany's fencing.
const acknowledgeOutboxSQL = `
WITH acknowledged AS (
    DELETE FROM fts_search_sync_outbox AS outbox
    USING unnest($1::text[], $2::text[], $3::bigint[], $4::text[])
      AS ack(entity, document_id, revision, lease_token)
    WHERE outbox.entity = ack.entity
      AND outbox.document_id = ack.document_id
      AND outbox.revision = ack.revision
      AND EXTRACT(EPOCH FROM outbox.locked_until) = ack.lease_token::numeric
    RETURNING 1
)
SELECT count(*)::bigint FROM acknowledged`

// failOutboxSQL matches markFailures: permanent failures dead-letter at once;
// transient failures retry with capped exponential backoff and dead-letter on
// the final attempt.
const failOutboxSQL = `
WITH failed AS (
    UPDATE fts_search_sync_outbox AS outbox
    SET attempts = outbox.attempts + 1,
        available_at = CASE
          WHEN f.permanent THEN outbox.available_at
          ELSE now() + make_interval(
            secs => GREATEST($1::double precision, LEAST(POWER(2, outbox.attempts)::double precision, $2::double precision))
          )
        END,
        dead_at = CASE
          WHEN f.permanent OR outbox.attempts + 1 >= $3 THEN now()
          ELSE outbox.dead_at
        END,
        last_error = f.last_error,
        locked_until = NULL,
        updated_at = now()
    FROM unnest($4::text[], $5::text[], $6::bigint[], $7::text[], $8::text[], $9::boolean[])
      AS f(entity, document_id, revision, lease_token, last_error, permanent)
    WHERE outbox.entity = f.entity
      AND outbox.document_id = f.document_id
      AND outbox.revision = f.revision
      AND EXTRACT(EPOCH FROM outbox.locked_until) = f.lease_token::numeric
    RETURNING outbox.dead_at IS NOT NULL AS dead
)
SELECT count(*)::bigint AS updated,
       count(*) FILTER (WHERE dead)::bigint AS dead
FROM failed`

// releaseOutboxSQL clears the lease without counting an attempt.
const releaseOutboxSQL = `
WITH released AS (
    UPDATE fts_search_sync_outbox AS outbox
    SET locked_until = NULL,
        updated_at = now()
    FROM unnest($1::text[], $2::text[], $3::bigint[], $4::text[])
      AS r(entity, document_id, revision, lease_token)
    WHERE outbox.entity = r.entity
      AND outbox.document_id = r.document_id
      AND outbox.revision = r.revision
      AND EXTRACT(EPOCH FROM outbox.locked_until) = r.lease_token::numeric
    RETURNING 1
)
SELECT count(*)::bigint FROM released`

const hasDeadLettersSQL = `
SELECT EXISTS (
    SELECT 1
    FROM fts_search_sync_outbox
    WHERE dead_at IS NOT NULL
    LIMIT 1
)`

const deadLettersSQL = `
SELECT id::text,
       entity,
       document_id,
       revision,
       priority,
       attempts,
       COALESCE(last_error, '') AS last_error,
       dead_at,
       available_at,
       created_at,
       updated_at
FROM fts_search_sync_outbox
WHERE dead_at IS NOT NULL
ORDER BY dead_at, revision
LIMIT $1`
