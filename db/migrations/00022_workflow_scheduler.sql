-- 00022_workflow_scheduler.sql
-- Durable state for the River-backed workflow scheduler (spec §6.7):
-- workflow_runs tracks every enqueued workflow job (parent/child links,
-- status, attempts, lease ownership/expiry, stored payload for requeue),
-- workflow_dead_letters records terminal failures, and workflow_cron_ticks
-- makes periodic sweeps (trash purge / widget tick) idempotent per slot.
--
-- River itself remains in 00020_river.sql (river_job is the source of truth
-- for job scheduling/retries); these tables add workflow-level run/lease/
-- dead-letter state on top of it.

-- +goose Up

CREATE TABLE public.workflow_runs (
    id text PRIMARY KEY,
    workflow text NOT NULL,
    job_kind text NOT NULL,
    action text NOT NULL DEFAULT '',
    parent_run_id text REFERENCES public.workflow_runs(id) ON DELETE SET NULL,
    idempotency_key text NOT NULL,
    status text NOT NULL DEFAULT 'queued',
    payload jsonb NOT NULL DEFAULT '{}'::jsonb,
    attempts integer NOT NULL DEFAULT 0,
    max_attempts integer NOT NULL DEFAULT 1,
    river_job_id bigint,
    lease_owner text,
    lease_expires_at timestamp with time zone,
    scheduled_at timestamp with time zone DEFAULT now() NOT NULL,
    started_at timestamp with time zone,
    finished_at timestamp with time zone,
    last_error text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT workflow_runs_status_check CHECK (
        status IN (
            'queued', 'running', 'retryable', 'succeeded',
            'failed', 'dead_letter', 'cancelled', 'orphaned'
        )
    ),
    CONSTRAINT workflow_runs_attempts_check CHECK (attempts >= 0),
    CONSTRAINT workflow_runs_max_attempts_check CHECK (max_attempts > 0)
);

CREATE INDEX workflow_runs_workflow_key_idx
    ON public.workflow_runs (workflow, idempotency_key);
CREATE INDEX workflow_runs_status_lease_idx
    ON public.workflow_runs (status, lease_expires_at);
CREATE INDEX workflow_runs_parent_run_id_idx
    ON public.workflow_runs (parent_run_id);
CREATE INDEX workflow_runs_river_job_id_idx
    ON public.workflow_runs (river_job_id)
    WHERE river_job_id IS NOT NULL;

CREATE TABLE public.workflow_dead_letters (
    id bigserial PRIMARY KEY,
    run_id text NOT NULL UNIQUE REFERENCES public.workflow_runs(id) ON DELETE CASCADE,
    workflow text NOT NULL,
    job_kind text NOT NULL,
    action text NOT NULL DEFAULT '',
    idempotency_key text NOT NULL,
    river_job_id bigint,
    attempts integer NOT NULL DEFAULT 0,
    payload jsonb NOT NULL DEFAULT '{}'::jsonb,
    error text NOT NULL DEFAULT '',
    dead_lettered_at timestamp with time zone DEFAULT now() NOT NULL,
    redriven_at timestamp with time zone
);

CREATE INDEX workflow_dead_letters_workflow_idx
    ON public.workflow_dead_letters (workflow, dead_lettered_at DESC);
CREATE INDEX workflow_dead_letters_river_job_idx
    ON public.workflow_dead_letters (river_job_id)
    WHERE river_job_id IS NOT NULL;

CREATE TABLE public.workflow_cron_ticks (
    sweep text NOT NULL,
    slot text NOT NULL,
    status text NOT NULL DEFAULT 'running',
    started_at timestamp with time zone DEFAULT now() NOT NULL,
    finished_at timestamp with time zone,
    result jsonb NOT NULL DEFAULT '{}'::jsonb,
    PRIMARY KEY (sweep, slot),
    CONSTRAINT workflow_cron_ticks_status_check CHECK (
        status IN ('running', 'succeeded', 'failed')
    )
);

-- +goose Down

DROP TABLE IF EXISTS public.workflow_cron_ticks;
DROP TABLE IF EXISTS public.workflow_dead_letters;
DROP TABLE IF EXISTS public.workflow_runs;
