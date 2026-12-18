-- 00020_river.sql
-- River (github.com/riverqueue/river v0.51.3) queue schema for PostgreSQL 17.
--
-- Generated from the official River migrator: `rivermigrate.Migrate(ctx, Up)` over the
-- `riverpgxv5` driver applies official migrations 1..8 (line "main"), after which
-- `pg_dump --schema-only` was filtered to the River objects below. The table
-- definitions are byte-for-byte those produced by the official migrator; the
-- `river_migration` rows record that this Goose migration supersedes versions 1..8 so
-- River tooling treats the schema as up to date instead of re-running DDL.
--
-- Runtime tables: river_job, river_queue, river_leader, river_notification,
-- river_migration (enum river_job_state, function river_job_state_in_bitmask, and
-- their sequences/indexes).

-- +goose Up

-- river_job_state
CREATE TYPE public.river_job_state AS ENUM (
    'available',
    'cancelled',
    'completed',
    'discarded',
    'pending',
    'retryable',
    'running',
    'scheduled'
);

-- river_job_state_in_bitmask(bit, public.river_job_state)
-- +goose StatementBegin
CREATE FUNCTION public.river_job_state_in_bitmask(bitmask bit, state public.river_job_state) RETURNS boolean
    LANGUAGE sql IMMUTABLE
    AS $$
    SELECT CASE state
        WHEN 'available' THEN get_bit(bitmask, 7)
        WHEN 'cancelled' THEN get_bit(bitmask, 6)
        WHEN 'completed' THEN get_bit(bitmask, 5)
        WHEN 'discarded' THEN get_bit(bitmask, 4)
        WHEN 'pending'   THEN get_bit(bitmask, 3)
        WHEN 'retryable' THEN get_bit(bitmask, 2)
        WHEN 'running'   THEN get_bit(bitmask, 1)
        WHEN 'scheduled' THEN get_bit(bitmask, 0)
        ELSE 0
    END = 1;
$$;


-- +goose StatementEnd

-- river_job
CREATE TABLE public.river_job (
    id bigint NOT NULL,
    state public.river_job_state DEFAULT 'available'::public.river_job_state NOT NULL,
    attempt smallint DEFAULT 0 NOT NULL,
    max_attempts smallint DEFAULT 25 NOT NULL,
    attempted_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    finalized_at timestamp with time zone,
    scheduled_at timestamp with time zone DEFAULT now() NOT NULL,
    priority smallint DEFAULT 1 NOT NULL,
    args jsonb NOT NULL,
    attempted_by text[],
    errors jsonb[],
    kind text NOT NULL,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    queue text DEFAULT 'default'::text NOT NULL,
    tags character varying(255)[] DEFAULT '{}'::character varying[] NOT NULL,
    unique_key bytea,
    unique_states bit(8),
    CONSTRAINT finalized_or_finalized_at_null CHECK ((((finalized_at IS NULL) AND (state <> ALL (ARRAY['cancelled'::public.river_job_state, 'completed'::public.river_job_state, 'discarded'::public.river_job_state]))) OR ((finalized_at IS NOT NULL) AND (state = ANY (ARRAY['cancelled'::public.river_job_state, 'completed'::public.river_job_state, 'discarded'::public.river_job_state]))))),
    CONSTRAINT kind_length CHECK (((char_length(kind) > 0) AND (char_length(kind) < 128))),
    CONSTRAINT max_attempts_is_positive CHECK ((max_attempts > 0)),
    CONSTRAINT priority_in_range CHECK (((priority >= 1) AND (priority <= 4))),
    CONSTRAINT queue_length CHECK (((char_length(queue) > 0) AND (char_length(queue) < 128)))
);

-- river_job_id_seq
CREATE SEQUENCE public.river_job_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- river_job_id_seq
ALTER SEQUENCE public.river_job_id_seq OWNED BY public.river_job.id;

-- river_leader
CREATE UNLOGGED TABLE public.river_leader (
    elected_at timestamp with time zone NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    leader_id text NOT NULL,
    name text DEFAULT 'default'::text NOT NULL,
    CONSTRAINT leader_id_length CHECK (((char_length(leader_id) > 0) AND (char_length(leader_id) < 128))),
    CONSTRAINT name_length CHECK ((name = 'default'::text))
);

-- river_migration
CREATE TABLE public.river_migration (
    line text NOT NULL,
    version bigint NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT line_length CHECK (((char_length(line) > 0) AND (char_length(line) < 128))),
    CONSTRAINT version_gte_1 CHECK ((version >= 1))
);

-- river_notification
CREATE TABLE public.river_notification (
    id bigint NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    payload text NOT NULL,
    topic text NOT NULL,
    CONSTRAINT topic_length CHECK (((length(topic) > 0) AND (length(topic) < 128)))
);

-- river_notification_id_seq
CREATE SEQUENCE public.river_notification_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- river_notification_id_seq
ALTER SEQUENCE public.river_notification_id_seq OWNED BY public.river_notification.id;

-- river_queue
CREATE TABLE public.river_queue (
    name text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    paused_at timestamp with time zone,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);

-- river_job id
ALTER TABLE ONLY public.river_job ALTER COLUMN id SET DEFAULT nextval('public.river_job_id_seq'::regclass);

-- river_notification id
ALTER TABLE ONLY public.river_notification ALTER COLUMN id SET DEFAULT nextval('public.river_notification_id_seq'::regclass);

-- river_job river_job_pkey
ALTER TABLE ONLY public.river_job
    ADD CONSTRAINT river_job_pkey PRIMARY KEY (id);

-- river_leader river_leader_pkey
ALTER TABLE ONLY public.river_leader
    ADD CONSTRAINT river_leader_pkey PRIMARY KEY (name);

-- river_migration river_migration_pkey1
ALTER TABLE ONLY public.river_migration
    ADD CONSTRAINT river_migration_pkey1 PRIMARY KEY (line, version);

-- river_notification river_notification_pkey
ALTER TABLE ONLY public.river_notification
    ADD CONSTRAINT river_notification_pkey PRIMARY KEY (id);

-- river_queue river_queue_pkey
ALTER TABLE ONLY public.river_queue
    ADD CONSTRAINT river_queue_pkey PRIMARY KEY (name);

-- river_job_args_index
CREATE INDEX river_job_args_index ON public.river_job USING gin (args);

-- river_job_kind
CREATE INDEX river_job_kind ON public.river_job USING btree (kind);

-- river_job_metadata_index
CREATE INDEX river_job_metadata_index ON public.river_job USING gin (metadata);

-- river_job_prioritized_fetching_index
CREATE INDEX river_job_prioritized_fetching_index ON public.river_job USING btree (state, queue, priority, scheduled_at, id);

-- river_job_state_and_finalized_at_index
CREATE INDEX river_job_state_and_finalized_at_index ON public.river_job USING btree (state, finalized_at) WHERE (finalized_at IS NOT NULL);

-- river_job_unique_idx
CREATE UNIQUE INDEX river_job_unique_idx ON public.river_job USING btree (unique_key) WHERE ((unique_key IS NOT NULL) AND (unique_states IS NOT NULL) AND public.river_job_state_in_bitmask(unique_states, state));

-- river_notification_created_at_idx
CREATE INDEX river_notification_created_at_idx ON public.river_notification USING btree (created_at);

-- river_notification_topic_id_idx
CREATE INDEX river_notification_topic_id_idx ON public.river_notification USING btree (topic, id);

-- Record the official River migration versions (line "main", 1..8) that this
-- schema equals, so a later `river migrate-up` is a no-op and future River
-- releases only apply migrations > 8.
INSERT INTO public.river_migration (line, version) VALUES
    ('main', 1),
    ('main', 2),
    ('main', 3),
    ('main', 4),
    ('main', 5),
    ('main', 6),
    ('main', 7),
    ('main', 8);

-- +goose Down

DROP TABLE IF EXISTS public.river_notification;
DROP TABLE IF EXISTS public.river_queue;
DROP TABLE IF EXISTS public.river_migration;
DROP TABLE IF EXISTS public.river_leader;
DROP TABLE IF EXISTS public.river_job;
DROP SEQUENCE IF EXISTS public.river_notification_id_seq;
DROP SEQUENCE IF EXISTS public.river_job_id_seq;
DROP FUNCTION IF EXISTS public.river_job_state_in_bitmask(bit, public.river_job_state);
DROP TYPE IF EXISTS public.river_job_state;
