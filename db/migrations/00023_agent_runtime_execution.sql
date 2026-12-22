-- 00023_agent_runtime_execution.sql
-- Runtime execution state for the AgentRuntime step executor (spec §6.3):
-- operation_leases stores the per-operation PG lease and fencing token,
-- operation_runtime_states stores the durable AgentState snapshot (Redis
-- AgentStateManager mirrors it as the hot runtime cache), and
-- operation_messages is the MessageStore backing table for Step/LLM messages.

-- +goose Up

CREATE TABLE public.operation_leases (
    operation_id text PRIMARY KEY,
    owner_id text NOT NULL,
    fencing_token bigint NOT NULL DEFAULT 1,
    expires_at timestamp with time zone NOT NULL,
    acquired_at timestamp with time zone DEFAULT now() NOT NULL,
    renewed_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT operation_leases_fencing_token_check CHECK (fencing_token > 0),
    CONSTRAINT operation_leases_owner_check CHECK (length(btrim(owner_id)) > 0)
);

CREATE INDEX operation_leases_expires_at_idx
    ON public.operation_leases (expires_at);

CREATE TABLE public.operation_runtime_states (
    operation_id text PRIMARY KEY,
    state jsonb NOT NULL,
    step_count integer NOT NULL DEFAULT 0,
    status text NOT NULL DEFAULT 'idle',
    wait_kind text,
    wait_token text,
    timeout_at timestamp with time zone,
    lease_owner text,
    fencing_token bigint,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT operation_runtime_states_step_count_check CHECK (step_count >= 0),
    CONSTRAINT operation_runtime_states_status_check CHECK (
        status IN (
            'idle', 'running', 'waiting_for_human',
            'waiting_for_async_tool', 'waiting_for_client',
            'done', 'error', 'interrupted'
        )
    ),
    CONSTRAINT operation_runtime_states_wait_kind_check CHECK (
        wait_kind IS NULL OR wait_kind IN ('human', 'device', 'async_tool', 'client')
    )
);

CREATE INDEX operation_runtime_states_status_timeout_idx
    ON public.operation_runtime_states (status, timeout_at);
CREATE INDEX operation_runtime_states_updated_at_idx
    ON public.operation_runtime_states (updated_at DESC);

CREATE TABLE public.operation_messages (
    operation_id text NOT NULL,
    message_id text NOT NULL,
    seq bigserial NOT NULL,
    message jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    PRIMARY KEY (operation_id, message_id)
);

CREATE INDEX operation_messages_operation_seq_idx
    ON public.operation_messages (operation_id, seq ASC);

-- +goose Down

DROP TABLE IF EXISTS public.operation_messages;
DROP TABLE IF EXISTS public.operation_runtime_states;
DROP TABLE IF EXISTS public.operation_leases;
