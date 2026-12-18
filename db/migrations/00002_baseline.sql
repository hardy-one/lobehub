-- 00002_baseline.sql
-- LobeHub native baseline, part 2 of 2: the clean schema snapshot.
--
-- Generated from db/schema.sql (N-0.4, sha256 9b01a406630a12455fce08a987da3f0f6575c9a8a9945fbfeeafb7cebe78a9a8), the pg_dump of the 250
-- upstream + 3 fork Drizzle migrations at 5270b46b30a:
--   * public (266 tables) + hardy (2 tables) = 268 business tables;
--   * no drizzle bookkeeping tables (the snapshot excludes schema drizzle);
--   * pg_dump psql meta-commands, session SET / set_config noise, owners and
--     privileges removed;
--   * the 15 BM25 indexes are wrapped in a pg_search presence guard so the
--     baseline also applies on PostgreSQL 17 without ParadeDB (see 00001).
-- Do not hand-edit: regenerate from a fresh db/schema.sql and update this
-- header (see db/migrations/README.md).


-- +goose Up

--
-- Name: hardy; Type: SCHEMA; Schema: -; Owner: -
--

CREATE SCHEMA hardy;


-- +goose StatementBegin
--
-- Name: channel_preserve_active_writer(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.channel_preserve_active_writer() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
  IF OLD.writer_held THEN
    RAISE EXCEPTION 'Stop active Channel replies before deleting their owner'
      USING ERRCODE = '55006';
  END IF;
  RETURN OLD;
END;
$$;
-- +goose StatementEnd



--
-- Name: user_personality_profile_histories; Type: TABLE; Schema: hardy; Owner: -
--

CREATE TABLE hardy.user_personality_profile_histories (
    id character varying(255) NOT NULL,
    user_id text,
    profile_id character varying(255),
    document jsonb NOT NULL,
    diff jsonb,
    reasoning text,
    edited_by character varying(255) DEFAULT 'agent'::character varying,
    memory_ids jsonb,
    source_ids jsonb,
    metadata jsonb,
    previous_version integer,
    next_version integer,
    captured_at timestamp with time zone DEFAULT now() NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: user_personality_profiles; Type: TABLE; Schema: hardy; Owner: -
--

CREATE TABLE hardy.user_personality_profiles (
    id character varying(255) NOT NULL,
    user_id text,
    version integer DEFAULT 1 NOT NULL,
    document jsonb NOT NULL,
    metadata jsonb,
    state text DEFAULT 'persistent'::text,
    captured_at timestamp with time zone DEFAULT now() NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: acceptance_comments; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.acceptance_comments (
    id text NOT NULL,
    acceptance_id uuid NOT NULL,
    author_user_id text,
    author_agent_id text,
    workspace_id text,
    parent_comment_id text,
    kind text DEFAULT 'comment'::text NOT NULL,
    anchor_type text DEFAULT 'acceptance'::text NOT NULL,
    context_run_id uuid,
    check_item_id text,
    evidence_id uuid,
    anchor_rect jsonb,
    content text NOT NULL,
    editor_data jsonb,
    attachments jsonb,
    client_id text NOT NULL,
    resolved_at timestamp with time zone,
    resolved_by_user_id text,
    deleted_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    source jsonb,
    metadata jsonb,
    review_mark_id uuid
);


--
-- Name: acceptance_flow_edges; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.acceptance_flow_edges (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    flow_id uuid NOT NULL,
    source_node_id uuid NOT NULL,
    target_node_id uuid NOT NULL,
    trigger text NOT NULL,
    condition text,
    required boolean DEFAULT true NOT NULL
);


--
-- Name: acceptance_flow_nodes; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.acceptance_flow_nodes (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    flow_id uuid NOT NULL,
    criterion_id uuid,
    sub_flow_id uuid,
    is_entry boolean DEFAULT false NOT NULL,
    overrides jsonb,
    CONSTRAINT acceptance_flow_nodes_target_check CHECK ((num_nonnulls(criterion_id, sub_flow_id) = 1))
);


--
-- Name: acceptance_flows; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.acceptance_flows (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    acceptance_id uuid NOT NULL,
    title text NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: acceptance_review_marks; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.acceptance_review_marks (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    review_id uuid NOT NULL,
    seq integer NOT NULL,
    kind text NOT NULL,
    url text NOT NULL,
    route_key text NOT NULL,
    page_meta jsonb,
    rect_document jsonb NOT NULL,
    rect_viewport jsonb NOT NULL,
    scroll jsonb NOT NULL,
    viewport jsonb NOT NULL,
    regions jsonb,
    region_refs jsonb,
    targets jsonb,
    sketch jsonb,
    context jsonb,
    screenshot_file_id text,
    content text NOT NULL,
    client_id text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: acceptance_reviews; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.acceptance_reviews (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    site_id text NOT NULL,
    user_id text,
    workspace_id text,
    project_id text,
    status text DEFAULT 'draft'::text NOT NULL,
    task_id text,
    last_mark_seq integer DEFAULT 0 NOT NULL,
    submitted_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: acceptances; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.acceptances (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    subject_type text NOT NULL,
    subject_id text NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    requirement text,
    config jsonb DEFAULT '{}'::jsonb,
    visual_render jsonb,
    metadata jsonb,
    completed_at timestamp with time zone,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    visibility text DEFAULT 'public'::text NOT NULL,
    project_id text
);


--
-- Name: accounts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.accounts (
    access_token text,
    access_token_expires_at timestamp without time zone,
    account_id text NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    id text NOT NULL,
    id_token text,
    password text,
    provider_id text NOT NULL,
    refresh_token text,
    refresh_token_expires_at timestamp without time zone,
    scope text,
    updated_at timestamp without time zone NOT NULL,
    user_id text NOT NULL
);


--
-- Name: agent_account_bindings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_account_bindings (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    agent_id text NOT NULL,
    account_id uuid NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    role text DEFAULT 'pool'::text NOT NULL,
    priority integer DEFAULT 0 NOT NULL,
    weight integer DEFAULT 1 NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: agent_account_pool_members; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_account_pool_members (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    pool_id uuid NOT NULL,
    account_id uuid NOT NULL,
    user_id text,
    workspace_id text,
    priority integer DEFAULT 0 NOT NULL,
    paused boolean DEFAULT false NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: agent_account_pools; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_account_pools (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text,
    workspace_id text,
    provider text NOT NULL,
    name character varying(255) NOT NULL,
    description text,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: agent_accounts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_accounts (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    agent_id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    kind text NOT NULL,
    identifier text NOT NULL,
    display_name text,
    provider text NOT NULL,
    status text DEFAULT 'provisioning'::text NOT NULL,
    capabilities jsonb NOT NULL,
    credentials text,
    credential_hint jsonb,
    metadata jsonb DEFAULT '{}'::jsonb,
    revoked_at timestamp with time zone,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    settings jsonb DEFAULT '{}'::jsonb NOT NULL
);


--
-- Name: agent_bot_providers; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_bot_providers (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    agent_id text NOT NULL,
    user_id text NOT NULL,
    platform character varying(50) NOT NULL,
    application_id character varying(255) NOT NULL,
    credentials text,
    enabled boolean DEFAULT true NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    settings jsonb DEFAULT '{}'::jsonb,
    workspace_id text,
    last_active_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: agent_cron_jobs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_cron_jobs (
    id text NOT NULL,
    agent_id text NOT NULL,
    group_id text,
    user_id text NOT NULL,
    name text,
    description text,
    enabled boolean DEFAULT true,
    cron_pattern text NOT NULL,
    timezone text DEFAULT 'UTC'::text,
    content text NOT NULL,
    edit_data jsonb,
    max_executions integer,
    remaining_executions integer,
    execution_conditions jsonb,
    last_executed_at timestamp without time zone,
    total_executions integer DEFAULT 0,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text,
    deleted_at timestamp with time zone,
    is_deleted boolean
);


--
-- Name: agent_deliveries; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_deliveries (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    agent_id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    subject_type text NOT NULL,
    subject_id text NOT NULL,
    parent_delivery_id uuid,
    requester_user_id text,
    project_id text,
    channel_id text,
    task_id text,
    title text,
    summary text,
    category text,
    outcome text DEFAULT 'unknown'::text NOT NULL,
    outcome_source text,
    outcome_confidence real,
    shots integer,
    frictions jsonb,
    total_cost numeric(20,6),
    total_tokens bigint,
    tool_calls integer,
    user_messages integer,
    agent_messages integer,
    duration_ms integer,
    started_at timestamp with time zone,
    delivered_at timestamp with time zone,
    settled_at timestamp with time zone,
    distilled_at timestamp with time zone,
    metadata jsonb,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: agent_delivery_works; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_delivery_works (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    delivery_id uuid NOT NULL,
    work_id text NOT NULL,
    workspace_id text,
    role text NOT NULL,
    work_version_id uuid,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: agent_device_account_bindings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_device_account_bindings (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    agent_id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    device_id uuid NOT NULL,
    account_id uuid NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: agent_documents; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_documents (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text NOT NULL,
    agent_id text NOT NULL,
    document_id character varying(255) NOT NULL,
    template_id character varying(100),
    access_self integer DEFAULT 31 NOT NULL,
    access_shared integer DEFAULT 0 NOT NULL,
    access_public integer DEFAULT 0 NOT NULL,
    policy_load character varying(30) DEFAULT 'always'::character varying NOT NULL,
    policy jsonb,
    policy_load_position character varying(50) DEFAULT 'before-first-user'::character varying NOT NULL,
    policy_load_format character varying(20) DEFAULT 'raw'::character varying NOT NULL,
    policy_load_rule character varying(50) DEFAULT 'always'::character varying NOT NULL,
    deleted_at timestamp with time zone,
    deleted_by_user_id text,
    deleted_by_agent_id text,
    delete_reason text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text
);


--
-- Name: agent_eval_benchmarks; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_eval_benchmarks (
    id text NOT NULL,
    identifier text NOT NULL,
    name text NOT NULL,
    description text,
    rubrics jsonb NOT NULL,
    reference_url text,
    metadata jsonb,
    is_system boolean DEFAULT true NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    user_id text,
    workspace_id text
);


--
-- Name: agent_eval_datasets; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_eval_datasets (
    id text NOT NULL,
    benchmark_id text,
    identifier text NOT NULL,
    user_id text,
    name text NOT NULL,
    description text,
    eval_mode text,
    eval_config jsonb,
    metadata jsonb,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    source_experiment_id text,
    workspace_id text
);


--
-- Name: agent_eval_environments; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_eval_environments (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text,
    workspace_id text,
    identifier text,
    name text NOT NULL,
    description text,
    config jsonb NOT NULL,
    metadata jsonb,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: agent_eval_experiment_benchmarks; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_eval_experiment_benchmarks (
    experiment_id text NOT NULL,
    benchmark_id text NOT NULL,
    user_id text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text
);


--
-- Name: agent_eval_experiments; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_eval_experiments (
    id text NOT NULL,
    user_id text NOT NULL,
    name text NOT NULL,
    description text,
    metadata jsonb,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text
);


--
-- Name: agent_eval_memories; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_eval_memories (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    run_id text NOT NULL,
    topic_id text,
    thread_id text,
    attempt_id text NOT NULL,
    layer text NOT NULL,
    source text NOT NULL,
    fixture_hash text,
    title text,
    summary text,
    details text,
    memory_category text,
    memory_type text,
    tags jsonb,
    payload jsonb NOT NULL,
    embedding public.vector(1024),
    captured_at timestamp with time zone NOT NULL,
    removed_reason text,
    metadata jsonb,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: agent_eval_run_topics; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_eval_run_topics (
    user_id text NOT NULL,
    run_id text NOT NULL,
    topic_id text NOT NULL,
    test_case_id text NOT NULL,
    status text,
    score real,
    passed boolean,
    eval_result jsonb,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text
);


--
-- Name: agent_eval_runs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_eval_runs (
    id text NOT NULL,
    dataset_id text NOT NULL,
    target_agent_id text,
    user_id text NOT NULL,
    name text,
    status text DEFAULT 'idle'::text NOT NULL,
    config jsonb,
    metrics jsonb,
    started_at timestamp with time zone,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    experiment_id text,
    parent_run_id text,
    workspace_id text
);


--
-- Name: agent_eval_test_cases; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_eval_test_cases (
    id text NOT NULL,
    user_id text,
    dataset_id text NOT NULL,
    content jsonb NOT NULL,
    eval_mode text,
    eval_config jsonb,
    metadata jsonb,
    sort_order integer,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text,
    environment_id uuid
);


--
-- Name: agent_history_job_agents; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_history_job_agents (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    job_id text NOT NULL,
    agent_id text NOT NULL
);


--
-- Name: agent_history_job_groups; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_history_job_groups (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    job_id text NOT NULL,
    group_id text NOT NULL
);


--
-- Name: agent_history_job_topics; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_history_job_topics (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    job_id text NOT NULL,
    topic_id text NOT NULL,
    priority boolean DEFAULT false NOT NULL,
    activity_at timestamp with time zone NOT NULL,
    payload jsonb
);


--
-- Name: agent_history_jobs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_history_jobs (
    id text NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    type text DEFAULT 'transfer'::text NOT NULL,
    agent_ids jsonb NOT NULL,
    session_ids jsonb NOT NULL,
    group_ids jsonb DEFAULT '[]'::jsonb NOT NULL,
    source_user_id text NOT NULL,
    source_workspace_id text,
    target_user_id text NOT NULL,
    target_workspace_id text,
    total_topics integer NOT NULL,
    completed_topics integer DEFAULT 0 NOT NULL,
    completed_at timestamp with time zone,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    payload jsonb
);


--
-- Name: agent_inbox_messages; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_inbox_messages (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    agent_id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    account_id uuid,
    source_type text NOT NULL,
    source_id uuid NOT NULL,
    sender text NOT NULL,
    title text,
    preview text,
    thread_key text,
    received_at timestamp with time zone NOT NULL,
    read_at timestamp with time zone,
    topic_id text,
    wake_claimed_at timestamp with time zone,
    wait_consumed_by jsonb DEFAULT '[]'::jsonb NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: agent_intervention_resolutions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_intervention_resolutions (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    resolution_request_id uuid NOT NULL,
    operation_id text NOT NULL,
    batch_id text NOT NULL,
    source text NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    actor_id text NOT NULL,
    scope text NOT NULL,
    selected_intervention_ids jsonb NOT NULL,
    expected_versions jsonb NOT NULL,
    expected_request_revision_hashes jsonb NOT NULL,
    expected_item_count integer NOT NULL,
    action jsonb NOT NULL,
    custom_execution_input_hash character varying(64),
    custom_execution_state text,
    custom_execution_attempt integer,
    custom_execution_lease_token uuid,
    custom_execution_lease_expires_at timestamp with time zone,
    custom_execution_result jsonb,
    remember_tool_key text,
    remember_effect_status text,
    original_arguments text,
    edited_arguments text,
    original_request_revision_hash text,
    edited_request_revision_hash text,
    argument_effect_status text,
    status text DEFAULT 'resolving'::text NOT NULL,
    resolving_at timestamp with time zone DEFAULT now() NOT NULL,
    published_at timestamp with time zone,
    continuation_started_at timestamp with time zone,
    producer_ack_at timestamp with time zone,
    terminal_at timestamp with time zone,
    rolled_back_at timestamp with time zone,
    version integer DEFAULT 1 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT agent_intervention_resolutions_custom_execution_input_hash_chec CHECK (((custom_execution_input_hash IS NULL) OR ((custom_execution_input_hash)::text ~ '^[a-f0-9]{64}$'::text))),
    CONSTRAINT agent_intervention_resolutions_custom_execution_parent_status_c CHECK (((custom_execution_state <> ALL (ARRAY['executing'::text, 'completed'::text])) OR (status = ANY (ARRAY['resolving'::text, 'published'::text, 'acknowledged'::text, 'completed'::text])))),
    CONSTRAINT agent_intervention_resolutions_custom_execution_state_check CHECK ((((custom_execution_state IS NULL) AND (custom_execution_input_hash IS NULL) AND (custom_execution_attempt IS NULL) AND (custom_execution_lease_token IS NULL) AND (custom_execution_lease_expires_at IS NULL) AND (custom_execution_result IS NULL)) OR ((custom_execution_state = 'pending'::text) AND (custom_execution_attempt = 0) AND (custom_execution_lease_token IS NULL) AND (custom_execution_lease_expires_at IS NULL) AND (custom_execution_result IS NULL)) OR ((custom_execution_state = 'executing'::text) AND (custom_execution_input_hash IS NOT NULL) AND (custom_execution_attempt > 0) AND (custom_execution_lease_token IS NOT NULL) AND (custom_execution_lease_expires_at IS NOT NULL) AND (custom_execution_result IS NULL)) OR ((custom_execution_state = 'completed'::text) AND (custom_execution_input_hash IS NOT NULL) AND (custom_execution_attempt > 0) AND (custom_execution_lease_token IS NOT NULL) AND (custom_execution_lease_expires_at IS NOT NULL) AND (custom_execution_result IS NOT NULL)))),
    CONSTRAINT agent_intervention_resolutions_expected_item_count_check CHECK ((expected_item_count > 0)),
    CONSTRAINT agent_intervention_resolutions_version_check CHECK ((version > 0))
);


--
-- Name: agent_interventions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_interventions (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    operation_id text NOT NULL,
    tool_call_id text NOT NULL,
    tool_message_id text,
    user_id text NOT NULL,
    workspace_id text,
    source text NOT NULL,
    provider text,
    interaction_kind text NOT NULL,
    surface text NOT NULL,
    system_action_eligibility text NOT NULL,
    approval_mode text,
    batch_id text NOT NULL,
    activity_key text NOT NULL,
    step_index integer NOT NULL,
    item_index integer NOT NULL,
    item_count integer NOT NULL,
    sealed boolean DEFAULT false NOT NULL,
    canonical_tool_key text,
    request_revision_hash text NOT NULL,
    allowed_actions jsonb NOT NULL,
    risk jsonb,
    review_token_hash text NOT NULL,
    review_context jsonb NOT NULL,
    sanitized_request jsonb NOT NULL,
    deadline timestamp with time zone NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    resolution_id uuid,
    resolving_at timestamp with time zone,
    published_at timestamp with time zone,
    resolved_at timestamp with time zone,
    producer_ack_at timestamp with time zone,
    version integer DEFAULT 1 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT agent_interventions_item_bounds_check CHECK (((item_count > 0) AND (item_index >= 0) AND (item_index < item_count))),
    CONSTRAINT agent_interventions_request_revision_hash_check CHECK ((request_revision_hash ~ '^[a-f0-9]{64}$'::text)),
    CONSTRAINT agent_interventions_review_token_hash_check CHECK ((review_token_hash ~ '^[a-f0-9]{64}$'::text)),
    CONSTRAINT agent_interventions_step_index_check CHECK ((step_index >= 0)),
    CONSTRAINT agent_interventions_version_check CHECK ((version > 0))
);


--
-- Name: agent_label_assignments; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_label_assignments (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    label_id uuid NOT NULL,
    agent_id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: agent_labels; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_labels (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    name text NOT NULL,
    description text,
    color text,
    archived boolean DEFAULT false NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: agent_mails; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_mails (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    agent_id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    account_id uuid NOT NULL,
    signal_id uuid,
    direction text NOT NULL,
    provider text NOT NULL,
    provider_message_id text NOT NULL,
    message_id text,
    in_reply_to text,
    "references" jsonb DEFAULT '[]'::jsonb NOT NULL,
    thread_key text,
    from_address text NOT NULL,
    from_name text,
    "to" jsonb DEFAULT '[]'::jsonb NOT NULL,
    cc jsonb DEFAULT '[]'::jsonb NOT NULL,
    reply_to jsonb DEFAULT '[]'::jsonb NOT NULL,
    subject text,
    text text DEFAULT ''::text NOT NULL,
    attachments jsonb DEFAULT '[]'::jsonb NOT NULL,
    codes jsonb DEFAULT '[]'::jsonb NOT NULL,
    delivered_at timestamp with time zone NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: agent_operations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_operations (
    id text NOT NULL,
    user_id text NOT NULL,
    agent_id text,
    topic_id text,
    thread_id text,
    task_id text,
    chat_group_id text,
    parent_operation_id text,
    status text NOT NULL,
    completion_reason text,
    started_at timestamp with time zone,
    completed_at timestamp with time zone,
    step_count integer,
    max_steps integer,
    force_finish boolean,
    interruption jsonb,
    error jsonb,
    total_cost numeric(20,6),
    currency text DEFAULT 'USD'::text NOT NULL,
    total_input_tokens bigint,
    total_output_tokens bigint,
    total_tokens bigint,
    llm_calls integer,
    tool_calls integer,
    human_interventions integer,
    processing_time_ms integer,
    human_waiting_time_ms integer,
    cost jsonb,
    usage jsonb,
    cost_limit jsonb,
    model text,
    provider text,
    model_runtime_config jsonb,
    trigger text,
    app_context jsonb,
    trace_s3_key text,
    metadata jsonb DEFAULT '{}'::jsonb,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text,
    verify_status text,
    verify_plan jsonb,
    verify_plan_confirmed_at timestamp with time zone
);


--
-- Name: agent_provider_account_logins; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_provider_account_logins (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    account_id uuid NOT NULL,
    device_id uuid NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    first_seen_at timestamp with time zone DEFAULT now() NOT NULL,
    last_seen_at timestamp with time zone DEFAULT now() NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: agent_provider_accounts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_provider_accounts (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    provider text NOT NULL,
    external_account_id text,
    email text,
    display_name text,
    organization_id text,
    plan_tier text,
    rate_limit_tier text,
    label character varying(255),
    credential_mode text DEFAULT 'referenced'::text NOT NULL,
    credentials text,
    credential_ref jsonb,
    token_expires_at timestamp with time zone,
    status text DEFAULT 'active'::text NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    last_validated_at timestamp with time zone,
    metadata jsonb,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    visibility text DEFAULT 'public'::text NOT NULL
);


--
-- Name: agent_quota_calibrations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_quota_calibrations (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    account_id uuid NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    limit_type text NOT NULL,
    scope_key text DEFAULT ''::text NOT NULL,
    capacity_usd numeric(20,6) NOT NULL,
    capacity_tokens_equivalent bigint,
    model_mix jsonb,
    sample_count integer NOT NULL,
    confidence numeric(20,6),
    method text,
    window_seconds integer,
    calibrated_at timestamp with time zone DEFAULT now() NOT NULL,
    metadata jsonb,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: agent_quota_snapshots; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_quota_snapshots (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    account_id uuid NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    device_id uuid,
    limit_type text NOT NULL,
    scope_key text DEFAULT ''::text NOT NULL,
    resets_at timestamp with time zone,
    utilization integer NOT NULL,
    severity text,
    is_active boolean,
    captured_at timestamp with time zone DEFAULT now() NOT NULL,
    raw jsonb,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: agent_quota_usage_ledger; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_quota_usage_ledger (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    account_id uuid,
    user_id text NOT NULL,
    workspace_id text,
    provider text NOT NULL,
    model text,
    occurred_at timestamp with time zone NOT NULL,
    input_tokens integer,
    output_tokens integer,
    cache_read_tokens integer,
    cache_write_tokens integer,
    reasoning_tokens integer,
    cost_usd numeric(20,6),
    cost_source text,
    message_id text,
    operation_id text,
    topic_id text,
    agent_id text,
    external_event_id text,
    metadata jsonb,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: agent_quota_windows; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_quota_windows (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    account_id uuid NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    limit_type text NOT NULL,
    scope_key text DEFAULT ''::text NOT NULL,
    resets_at timestamp with time zone NOT NULL,
    window_start_at timestamp with time zone NOT NULL,
    window_seconds integer NOT NULL,
    peak_utilization integer DEFAULT 0 NOT NULL,
    last_utilization integer,
    rate_limited_at timestamp with time zone,
    observed_cost_usd numeric(20,6),
    observed_tokens bigint,
    estimated_capacity_usd numeric(20,6),
    contaminated boolean DEFAULT false NOT NULL,
    first_seen_at timestamp with time zone,
    last_seen_at timestamp with time zone,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: agent_share_grants; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_share_grants (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    share_id uuid NOT NULL,
    user_id text NOT NULL,
    source jsonb NOT NULL,
    revoked_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: agent_shares; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_shares (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    agent_id text NOT NULL,
    visibility text DEFAULT 'private'::text NOT NULL,
    share_config jsonb,
    user_view_count integer DEFAULT 0 NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: agent_skill_bindings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_skill_bindings (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    agent_id text NOT NULL,
    skill_id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    version_policy text DEFAULT 'latest'::text NOT NULL,
    pinned_version integer,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: agent_skill_versions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_skill_versions (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    skill_id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    version integer NOT NULL,
    content text NOT NULL,
    manifest jsonb DEFAULT '{}'::jsonb NOT NULL,
    resources jsonb DEFAULT '{}'::jsonb,
    zip_file_hash character varying(64),
    note text,
    origin jsonb,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: agent_skills; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_skills (
    id text NOT NULL,
    name text NOT NULL,
    description text NOT NULL,
    identifier text NOT NULL,
    source text NOT NULL,
    manifest jsonb DEFAULT '{}'::jsonb NOT NULL,
    content text,
    editor_data jsonb,
    resources jsonb DEFAULT '{}'::jsonb,
    zip_file_hash character varying(64),
    user_id text NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text,
    deleted_at timestamp with time zone,
    is_deleted boolean,
    upstream jsonb,
    latest_version integer,
    draft_document_id character varying(255),
    forked_from jsonb,
    owner_agent_id text,
    visibility text DEFAULT 'public'::text NOT NULL
);


--
-- Name: agents; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agents (
    id text NOT NULL,
    slug character varying(100),
    title character varying(255),
    description character varying(1000),
    tags jsonb DEFAULT '[]'::jsonb,
    avatar text,
    background_color text,
    plugins jsonb,
    user_id text NOT NULL,
    chat_config jsonb,
    few_shots jsonb,
    model text,
    params jsonb DEFAULT '{}'::jsonb,
    provider text,
    system_role text,
    tts jsonb,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    client_id text,
    opening_message text,
    opening_questions text[] DEFAULT '{}'::text[],
    virtual boolean DEFAULT false,
    market_identifier text,
    editor_data jsonb,
    pinned boolean,
    session_group_id text,
    agency_config jsonb,
    workspace_id text,
    visibility text DEFAULT 'public'::text NOT NULL,
    name character varying(255),
    metadata jsonb,
    profile jsonb,
    society_id text,
    deleted_at timestamp with time zone,
    is_deleted boolean
);


--
-- Name: agents_files; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agents_files (
    file_id text NOT NULL,
    agent_id text NOT NULL,
    enabled boolean DEFAULT true,
    user_id text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text
);


--
-- Name: agents_knowledge_bases; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agents_knowledge_bases (
    agent_id text NOT NULL,
    knowledge_base_id text NOT NULL,
    user_id text NOT NULL,
    enabled boolean DEFAULT true,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text
);


--
-- Name: agents_to_sessions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agents_to_sessions (
    agent_id text NOT NULL,
    session_id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text
);


--
-- Name: ai_models; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_models (
    id character varying(150) NOT NULL,
    display_name character varying(200),
    description text,
    organization character varying(100),
    enabled boolean,
    provider_id character varying(64) NOT NULL,
    type character varying(20) DEFAULT 'chat'::character varying NOT NULL,
    sort integer,
    user_id text NOT NULL,
    pricing jsonb,
    parameters jsonb DEFAULT '{}'::jsonb,
    config jsonb,
    abilities jsonb DEFAULT '{}'::jsonb,
    context_window_tokens integer,
    source character varying(20),
    released_at character varying(10),
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    settings jsonb DEFAULT '{}'::jsonb,
    workspace_id text,
    _id uuid DEFAULT gen_random_uuid() NOT NULL
);


--
-- Name: ai_providers; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_providers (
    id character varying(64) NOT NULL,
    name text,
    user_id text NOT NULL,
    sort integer,
    enabled boolean,
    fetch_on_client boolean,
    check_model text,
    logo text,
    description text,
    key_vaults text,
    source character varying(20),
    settings jsonb,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    config jsonb,
    workspace_id text,
    _id uuid DEFAULT gen_random_uuid() NOT NULL
);


--
-- Name: api_keys; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.api_keys (
    name character varying(256) NOT NULL,
    key character varying(256) NOT NULL,
    enabled boolean DEFAULT true,
    expires_at timestamp with time zone,
    last_used_at timestamp with time zone,
    user_id text NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    id text NOT NULL,
    key_hash character varying(128),
    workspace_id text,
    scopes jsonb
);


--
-- Name: artboard_boards; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.artboard_boards (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    artboard_id text NOT NULL,
    page_id text NOT NULL,
    group_id text,
    round_id uuid,
    user_id text NOT NULL,
    workspace_id text,
    project_id text,
    acceptance_flow_node_id uuid,
    type text NOT NULL,
    title text NOT NULL,
    description text,
    expected text,
    rect jsonb NOT NULL,
    source_path text,
    metadata jsonb,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT artboard_boards_decision_no_source_check CHECK (((type <> 'decision'::text) OR (source_path IS NULL)))
);


--
-- Name: artboard_comments; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.artboard_comments (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    artboard_id text NOT NULL,
    parent_comment_id uuid,
    author_user_id text,
    author_agent_id text,
    user_id text NOT NULL,
    workspace_id text,
    page_id text,
    group_id text,
    board_id uuid,
    content text NOT NULL,
    client_id text NOT NULL,
    anchor jsonb,
    delivered_at timestamp with time zone,
    resolved_at timestamp with time zone,
    resolved_by_user_id text,
    metadata jsonb,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: artboard_edges; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.artboard_edges (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    artboard_id text NOT NULL,
    source_board_id uuid NOT NULL,
    target_board_id uuid NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    acceptance_flow_edge_id uuid,
    label text DEFAULT ''::text NOT NULL,
    condition text,
    is_default boolean DEFAULT false NOT NULL,
    sort_order integer DEFAULT 0 NOT NULL,
    metadata jsonb,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: artboard_groups; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.artboard_groups (
    id text NOT NULL,
    artboard_id text NOT NULL,
    page_id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    kind text NOT NULL,
    title text NOT NULL,
    description text,
    rect jsonb NOT NULL,
    metadata jsonb,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: artboard_pages; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.artboard_pages (
    id text NOT NULL,
    artboard_id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    name text NOT NULL,
    sort_order integer DEFAULT 0 NOT NULL,
    metadata jsonb,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: artboard_rounds; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.artboard_rounds (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    artboard_id text NOT NULL,
    page_id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    title text NOT NULL,
    status text DEFAULT 'open'::text NOT NULL,
    recommended_board_id uuid,
    chosen_board_id uuid,
    selected_by text,
    selected_at timestamp with time zone,
    metadata jsonb,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: artboards; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.artboards (
    id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    topic_id text,
    task_id text,
    project_id text,
    acceptance_id uuid,
    title text NOT NULL,
    description text,
    content text,
    phase text DEFAULT 'discuss'::text NOT NULL,
    revision integer DEFAULT 1 NOT NULL,
    metadata jsonb,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: async_tasks; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.async_tasks (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    type text,
    status text,
    error jsonb,
    user_id text NOT NULL,
    duration integer,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    parent_id uuid,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    inference_id text,
    workspace_id text
);


--
-- Name: auth_sessions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.auth_sessions (
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    expires_at timestamp without time zone NOT NULL,
    id text NOT NULL,
    ip_address text,
    token text NOT NULL,
    updated_at timestamp without time zone NOT NULL,
    user_agent text,
    user_id text NOT NULL,
    impersonated_by text
);


--
-- Name: briefs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.briefs (
    id text NOT NULL,
    user_id text NOT NULL,
    task_id text,
    cron_job_id text,
    topic_id text,
    agent_id text,
    type text NOT NULL,
    priority text DEFAULT 'info'::text,
    title text NOT NULL,
    summary text NOT NULL,
    artifacts jsonb,
    actions jsonb,
    resolved_action text,
    resolved_comment text,
    read_at timestamp with time zone,
    resolved_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    trigger character varying(255),
    metadata jsonb,
    workspace_id text
);


--
-- Name: channel_agent_grants; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.channel_agent_grants (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    channel_id text NOT NULL,
    member_id uuid NOT NULL,
    owner_id text NOT NULL,
    grantee_member_id uuid,
    thread_id text,
    requested_by_member_id uuid,
    status text DEFAULT 'pending'::text NOT NULL,
    decided_at timestamp with time zone,
    revoked_at timestamp with time zone,
    revoke_reason text,
    metadata jsonb DEFAULT '{}'::jsonb,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: channel_audit; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.channel_audit (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    channel_id text NOT NULL,
    event text NOT NULL,
    target_id text NOT NULL,
    details jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: channel_credential_grants; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.channel_credential_grants (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    grantor_id text NOT NULL,
    workspace_id text,
    agent_id text NOT NULL,
    key text NOT NULL,
    credential_id integer NOT NULL,
    scope text NOT NULL,
    channel_id text,
    thread_id text,
    source_message_id uuid,
    requester_id text,
    continue_message_id uuid,
    expires_at timestamp with time zone,
    revoked_at timestamp with time zone,
    revoke_reason text,
    last_used_at timestamp with time zone,
    last_used_by text,
    last_operation_id text,
    use_count integer DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT channel_credential_grants_agent_scope_check CHECK (((scope <> 'agent'::text) OR ((channel_id IS NULL) AND (thread_id IS NULL)))),
    CONSTRAINT channel_credential_grants_channel_scope_check CHECK (((scope <> ALL (ARRAY['channel'::text, 'thread'::text])) OR (channel_id IS NOT NULL))),
    CONSTRAINT channel_credential_grants_once_expiry_check CHECK (((scope <> 'once'::text) OR (expires_at IS NULL))),
    CONSTRAINT channel_credential_grants_thread_scope_check CHECK (((scope <> 'thread'::text) OR (thread_id IS NOT NULL)))
);


--
-- Name: channel_jobs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.channel_jobs (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    channel_id text NOT NULL,
    member_id uuid NOT NULL,
    message_id uuid NOT NULL,
    thread_id text,
    requester_member_id uuid NOT NULL,
    delivery_key text DEFAULT 'initial'::text NOT NULL,
    status text DEFAULT 'queued'::text NOT NULL,
    blocked_reason text,
    blocked_code text,
    claimed_at timestamp with time zone,
    topic_id text,
    operation_id text,
    manifest jsonb,
    execution_config jsonb,
    device_id character varying(64),
    working_directory text,
    accepted_at timestamp with time zone,
    lease_owner text,
    lease_expires_at timestamp with time zone,
    writer_held boolean DEFAULT false NOT NULL,
    isolated_at timestamp with time zone,
    draft text,
    publication_revoked boolean DEFAULT false NOT NULL,
    published_message_id uuid,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    wake jsonb,
    ask jsonb,
    version bigint DEFAULT 0 NOT NULL
);


--
-- Name: channel_member_grants; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.channel_member_grants (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    channel_id text NOT NULL,
    member_id uuid NOT NULL,
    device_owner_id text NOT NULL,
    device_id character varying(64) NOT NULL,
    working_directory text NOT NULL,
    requested_by_member_id uuid NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    decided_at timestamp with time zone,
    revoked_at timestamp with time zone,
    revoke_reason text,
    metadata jsonb DEFAULT '{}'::jsonb,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: channel_members; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.channel_members (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    channel_id text NOT NULL,
    actor_type text NOT NULL,
    user_id text,
    role text,
    last_read_sequence integer,
    agent_id text,
    name text,
    description text DEFAULT ''::text NOT NULL,
    config jsonb,
    metadata jsonb DEFAULT '{}'::jsonb,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    pinned_at timestamp with time zone,
    section_id uuid,
    pinned boolean DEFAULT false NOT NULL,
    hidden boolean DEFAULT false NOT NULL,
    section_sort integer,
    version bigint DEFAULT 0 NOT NULL,
    remark text,
    nickname text,
    CONSTRAINT channel_members_actor_type_check CHECK ((actor_type = ANY (ARRAY['user'::text, 'agent'::text]))),
    CONSTRAINT channel_members_agent_id_owner_check CHECK (((agent_id IS NULL) OR (actor_type = 'agent'::text))),
    CONSTRAINT channel_members_agent_shape_check CHECK (((actor_type <> 'agent'::text) OR ((name IS NOT NULL) AND (config IS NOT NULL)))),
    CONSTRAINT channel_members_config_owner_check CHECK (((config IS NULL) OR (actor_type <> 'user'::text))),
    CONSTRAINT channel_members_role_owner_check CHECK (((role IS NULL) OR (actor_type = 'user'::text))),
    CONSTRAINT channel_members_section_id_owner_check CHECK (((section_id IS NULL) OR (actor_type = 'user'::text))),
    CONSTRAINT channel_members_user_id_owner_check CHECK (((user_id IS NULL) OR (actor_type = 'user'::text))),
    CONSTRAINT channel_members_user_shape_check CHECK (((actor_type <> 'user'::text) OR (role IS NOT NULL)))
);


--
-- Name: channel_message_favorites; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.channel_message_favorites (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text NOT NULL,
    message_id uuid,
    channel_id text,
    snapshot jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: channel_message_files; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.channel_message_files (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    message_id uuid NOT NULL,
    file_id text NOT NULL,
    sort_order integer NOT NULL
);


--
-- Name: channel_message_pins; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.channel_message_pins (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    channel_id text NOT NULL,
    message_id uuid NOT NULL,
    pinned_by_member_id uuid,
    pinned_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: channel_message_reactions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.channel_message_reactions (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    channel_id text NOT NULL,
    message_id uuid NOT NULL,
    member_id uuid NOT NULL,
    emoji text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: channel_messages; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.channel_messages (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    channel_id text NOT NULL,
    thread_id text,
    sequence integer NOT NULL,
    content text NOT NULL,
    user_id text,
    agent_id text,
    mentions jsonb DEFAULT '[]'::jsonb NOT NULL,
    request_key text NOT NULL,
    reply_to_id uuid,
    routing_status text NOT NULL,
    routing_source text,
    routing_reason text,
    routing_attempt integer DEFAULT 0 NOT NULL,
    recipient_member_ids jsonb DEFAULT '[]'::jsonb NOT NULL,
    metadata jsonb DEFAULT '{}'::jsonb,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    kind text DEFAULT 'text'::text NOT NULL,
    version bigint DEFAULT 0 NOT NULL,
    CONSTRAINT channel_messages_sender_check CHECK (((user_id IS NULL) OR (agent_id IS NULL))),
    CONSTRAINT channel_messages_user_sender_check CHECK (((routing_status <> 'reply'::text) OR (user_id IS NULL)))
);


--
-- Name: channel_sections; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.channel_sections (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    name text NOT NULL,
    sort integer,
    collapsed boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: channel_threads; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.channel_threads (
    id text NOT NULL,
    channel_id text NOT NULL,
    root_message_id uuid NOT NULL,
    root_sequence integer NOT NULL,
    follower_member_ids jsonb DEFAULT '[]'::jsonb NOT NULL,
    metadata jsonb DEFAULT '{}'::jsonb,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    is_deleted boolean,
    status text DEFAULT 'active'::text NOT NULL,
    version bigint DEFAULT 0 NOT NULL,
    created_by_user_id text
);


--
-- Name: channels; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.channels (
    id text NOT NULL,
    user_id text,
    workspace_id text,
    project_id text,
    agent_id text,
    title text NOT NULL,
    sequence integer DEFAULT 0 NOT NULL,
    visibility text DEFAULT 'private'::text NOT NULL,
    metadata jsonb DEFAULT '{}'::jsonb,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    is_deleted boolean,
    status text DEFAULT 'active'::text NOT NULL,
    config jsonb,
    peer_user_id text,
    agent_pair_key text,
    agent_pair_origin_id text,
    avatar text,
    version bigint DEFAULT 0 NOT NULL,
    CONSTRAINT channels_direct_visibility_check CHECK (((agent_id IS NULL) OR (visibility = 'private'::text)))
);


--
-- Name: chat_groups; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.chat_groups (
    id text NOT NULL,
    title text,
    description text,
    config jsonb,
    client_id text,
    user_id text NOT NULL,
    pinned boolean DEFAULT false,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    group_id text,
    avatar text,
    background_color text,
    content text,
    editor_data jsonb,
    market_identifier text,
    workspace_id text,
    visibility text DEFAULT 'public'::text NOT NULL,
    deleted_at timestamp with time zone,
    is_deleted boolean
);


--
-- Name: chat_groups_agents; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.chat_groups_agents (
    chat_group_id text NOT NULL,
    agent_id text NOT NULL,
    user_id text NOT NULL,
    enabled boolean DEFAULT true,
    "order" integer DEFAULT 0,
    role text DEFAULT 'participant'::text,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text
);


--
-- Name: chunks; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.chunks (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    text text,
    abstract text,
    metadata jsonb,
    index integer,
    type character varying,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    user_id text,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    client_id text,
    workspace_id text
)
WITH (autovacuum_vacuum_scale_factor='0.02', autovacuum_vacuum_threshold='1000');


--
-- Name: custom_emojis; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.custom_emojis (
    id text NOT NULL,
    pack_id text NOT NULL,
    user_id text,
    file_hash character varying(64) NOT NULL,
    name text NOT NULL,
    keywords jsonb DEFAULT '[]'::jsonb NOT NULL,
    bound_emojis jsonb DEFAULT '[]'::jsonb NOT NULL,
    animated boolean DEFAULT false NOT NULL,
    width integer,
    height integer,
    sort_order integer DEFAULT 0 NOT NULL,
    removed_at timestamp with time zone,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: dashboard_items; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.dashboard_items (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    dashboard_id uuid NOT NULL,
    widget_id uuid NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    layout jsonb,
    sort_order integer DEFAULT 0 NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: dashboards; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.dashboards (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    project_id text,
    agent_id text,
    title text NOT NULL,
    description text,
    icon text,
    sort_order integer DEFAULT 0 NOT NULL,
    metadata jsonb,
    visibility text DEFAULT 'public'::text NOT NULL,
    deleted_at timestamp with time zone,
    is_deleted boolean,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: device_exec_grants; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.device_exec_grants (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    workspace_id text NOT NULL,
    device_id character varying(64) NOT NULL,
    grantee_id text NOT NULL,
    granted_by text NOT NULL,
    note text,
    expires_at timestamp with time zone,
    revoked_at timestamp with time zone,
    revoked_by text,
    last_used_at timestamp with time zone,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: TABLE device_exec_grants; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON TABLE public.device_exec_grants IS 'Members allowed to run commands (lh device exec) on a shared workspace device besides its enroller and workspace owners. Revoked by stamping revoked_at, never deleted, so the history stays auditable.';


--
-- Name: COLUMN device_exec_grants.note; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.device_exec_grants.note IS 'Why the grant was given, written by the approver. Optional.';


--
-- Name: devices; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.devices (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text NOT NULL,
    device_id character varying(64) NOT NULL,
    identity_source character varying(20) NOT NULL,
    hostname text,
    platform character varying(20),
    friendly_name text,
    default_cwd text,
    recent_cwds text[] DEFAULT '{}'::text[] NOT NULL,
    first_seen_at timestamp with time zone DEFAULT now() NOT NULL,
    last_seen_at timestamp with time zone DEFAULT now() NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text,
    working_dirs jsonb DEFAULT '[]'::jsonb,
    visibility text DEFAULT 'private'::text NOT NULL,
    shared_from_device_id character varying(64),
    architecture character varying(20),
    metadata jsonb
);


--
-- Name: COLUMN devices.architecture; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.devices.architecture IS 'CPU architecture reported by the client (process.arch: x64 | arm64). NULL for devices that have not reported since this column landed; only a fresh client report fills it (no backfill).';


--
-- Name: document_chunks; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.document_chunks (
    document_id character varying(30) NOT NULL,
    chunk_id uuid NOT NULL,
    page_index integer,
    user_id text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text
);


--
-- Name: document_comment_mentions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.document_comment_mentions (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    comment_id uuid NOT NULL,
    mentioned_user_id text NOT NULL,
    workspace_id text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: document_comments; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.document_comments (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    document_id text NOT NULL,
    parent_comment_id uuid,
    reply_to_comment_id uuid,
    author_user_id text,
    workspace_id text NOT NULL,
    content text NOT NULL,
    editor_data jsonb,
    client_id text NOT NULL,
    deleted_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    selection_anchor jsonb,
    CONSTRAINT document_comments_reply_has_no_anchor CHECK (((parent_comment_id IS NULL) OR (selection_anchor IS NULL)))
);


--
-- Name: document_histories; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.document_histories (
    id character varying(255) NOT NULL,
    document_id character varying(255) NOT NULL,
    user_id text NOT NULL,
    editor_data jsonb NOT NULL,
    save_source text NOT NULL,
    saved_at timestamp with time zone NOT NULL,
    workspace_id text,
    editor_ids text[],
    operation_id text,
    agent_id text
);


--
-- Name: document_likes; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.document_likes (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    document_id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: document_shares; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.document_shares (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    document_id character varying(255) NOT NULL,
    user_id text NOT NULL,
    visibility text DEFAULT 'private'::text NOT NULL,
    permission text DEFAULT 'read'::text NOT NULL,
    page_view_count integer DEFAULT 0 NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text
);


--
-- Name: documents; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.documents (
    id character varying(255) NOT NULL,
    title text,
    content text,
    file_type character varying(255) NOT NULL,
    filename text,
    total_char_count integer NOT NULL,
    total_line_count integer NOT NULL,
    metadata jsonb,
    pages jsonb,
    source_type text NOT NULL,
    source text NOT NULL,
    file_id text,
    user_id text NOT NULL,
    client_id text,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    editor_data jsonb,
    parent_id character varying(255),
    slug character varying(255),
    description text,
    knowledge_base_id text,
    workspace_id text,
    visibility text DEFAULT 'public'::text NOT NULL,
    deleted_at timestamp with time zone,
    is_deleted boolean,
    created_by_agent_id text
);


--
-- Name: embeddings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.embeddings (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    chunk_id uuid,
    embeddings public.vector(1024),
    model text,
    user_id text,
    client_id text,
    workspace_id text
)
WITH (autovacuum_vacuum_scale_factor='0.02', autovacuum_vacuum_threshold='1000');


--
-- Name: emoji_packs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.emoji_packs (
    id text NOT NULL,
    scope text NOT NULL,
    user_id text,
    workspace_id text,
    kind text NOT NULL,
    title text NOT NULL,
    removed_at timestamp with time zone,
    visibility text DEFAULT 'private'::text NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT emoji_packs_favorites_owner_check CHECK (((kind <> 'favorites'::text) OR (scope = 'user'::text))),
    CONSTRAINT emoji_packs_user_shape_check CHECK (((scope <> 'user'::text) OR ((user_id IS NOT NULL) AND (workspace_id IS NULL)))),
    CONSTRAINT emoji_packs_workspace_shape_check CHECK (((scope <> 'workspace'::text) OR ((workspace_id IS NOT NULL) AND (user_id IS NULL))))
);


--
-- Name: environment_instances; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.environment_instances (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    environment_id uuid NOT NULL,
    name character varying(255) NOT NULL,
    kind text NOT NULL,
    device_id uuid,
    provider text,
    provider_scope text,
    provider_resource_id text,
    working_directory text NOT NULL,
    configuration_snapshot jsonb NOT NULL,
    configuration jsonb,
    enabled boolean DEFAULT true NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    build_id text,
    build_error text,
    CONSTRAINT environment_instances_binding CHECK ((((kind = 'device'::text) AND (device_id IS NOT NULL) AND (provider IS NULL) AND (provider_scope IS NULL) AND (provider_resource_id IS NULL)) OR ((kind <> 'device'::text) AND (device_id IS NULL) AND (provider IS NOT NULL) AND (length(btrim(provider)) > 0) AND (provider_scope IS NOT NULL) AND (length(btrim(provider_scope)) > 0) AND (provider_resource_id IS NOT NULL) AND (length(btrim(provider_resource_id)) > 0)))),
    CONSTRAINT environment_instances_configuration_object CHECK (((configuration IS NULL) OR (jsonb_typeof(configuration) = 'object'::text))),
    CONSTRAINT environment_instances_directory_not_empty CHECK ((length(btrim(working_directory)) > 0)),
    CONSTRAINT environment_instances_name_not_empty CHECK ((length(btrim((name)::text)) > 0)),
    CONSTRAINT environment_instances_snapshot_object CHECK ((jsonb_typeof(configuration_snapshot) = 'object'::text))
);


--
-- Name: environments; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.environments (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    name character varying(255) NOT NULL,
    description text,
    enabled boolean DEFAULT true NOT NULL,
    configuration jsonb NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    visibility text DEFAULT 'private'::text NOT NULL,
    project_id text,
    CONSTRAINT environments_configuration_object CHECK ((jsonb_typeof(configuration) = 'object'::text)),
    CONSTRAINT environments_name_not_empty CHECK ((length(btrim((name)::text)) > 0))
);


--
-- Name: expertise_bindings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.expertise_bindings (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    domain_id character varying(255) NOT NULL,
    agent_id text,
    project_id text,
    bound_workspace_id text,
    bound_user_id text,
    contribution_mode text DEFAULT 'derive'::text NOT NULL,
    added_by_user_id text,
    workspace_id text,
    enabled boolean DEFAULT true NOT NULL,
    sort_order integer DEFAULT 0 NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT expertise_bindings_exactly_one_carrier CHECK (((((((agent_id IS NOT NULL))::integer + ((project_id IS NOT NULL))::integer) + ((bound_workspace_id IS NOT NULL))::integer) + ((bound_user_id IS NOT NULL))::integer) = 1))
);


--
-- Name: expertise_domain_snapshots; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.expertise_domain_snapshots (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    domain_id character varying(255) NOT NULL,
    run_id uuid,
    run_index integer NOT NULL,
    learned_total integer NOT NULL,
    retired_total integer DEFAULT 0 NOT NULL,
    active_count integer NOT NULL,
    compiled_count integer DEFAULT 0 NOT NULL,
    layer_counts jsonb DEFAULT '{}'::jsonb NOT NULL,
    p_inf numeric,
    tau numeric,
    maturity numeric,
    fit_sample_size integer,
    fit_r2 numeric,
    fit_confidence text,
    fit_computed_at timestamp with time zone,
    tau_pinned boolean DEFAULT false NOT NULL,
    observed_span numeric,
    plateau_kind text,
    layer_coverage numeric,
    canon_coverage numeric,
    active_rate numeric,
    captured_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: expertise_domains; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.expertise_domains (
    id character varying(255) NOT NULL,
    slug character varying(255) NOT NULL,
    title text NOT NULL,
    description text,
    user_id text NOT NULL,
    workspace_id text,
    visibility text DEFAULT 'private'::text NOT NULL,
    source text DEFAULT 'user'::text NOT NULL,
    parent_domain_id character varying(255),
    domain_filter text NOT NULL,
    out_of_scope text,
    layers jsonb DEFAULT '[]'::jsonb NOT NULL,
    layer_source text DEFAULT 'invented'::text NOT NULL,
    canon_entries jsonb DEFAULT '[]'::jsonb NOT NULL,
    canon_document_id character varying(255),
    flow jsonb DEFAULT '[]'::jsonb NOT NULL,
    evidence_spec jsonb DEFAULT '[]'::jsonb NOT NULL,
    lesson_base_document_id character varying(255),
    anchor_candidates jsonb,
    anchor_chosen_at timestamp with time zone,
    anchor_chosen_by_user_id text,
    seed_state text DEFAULT 'seeding'::text NOT NULL,
    seed_run_id uuid,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: expertise_hits; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.expertise_hits (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    run_id uuid NOT NULL,
    lesson_id uuid NOT NULL,
    domain_id character varying(255) NOT NULL,
    outcome text NOT NULL,
    "where" text,
    note text,
    example text,
    severity text,
    evidence_id uuid,
    operation_id text,
    user_decision text,
    user_decision_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    source_check_result_id uuid,
    source_message_id text
);


--
-- Name: expertise_insights; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.expertise_insights (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    domain_id character varying(255),
    user_id text,
    workspace_id text,
    kind character varying(255) NOT NULL,
    headline text NOT NULL,
    body text NOT NULL,
    action_label text,
    action_target jsonb,
    evidence jsonb DEFAULT '[]'::jsonb NOT NULL,
    confidence real,
    status text DEFAULT 'active'::text NOT NULL,
    dismiss_reason text,
    stale_after_run_index integer,
    generated_by_operation_id text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: expertise_lesson_revisions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.expertise_lesson_revisions (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    lesson_id uuid NOT NULL,
    revision integer NOT NULL,
    sections jsonb NOT NULL,
    feedback text,
    changed_by text NOT NULL,
    kind text DEFAULT 'user-feedback'::text NOT NULL,
    prev_title text,
    changed_by_user_id text,
    source_run_id uuid,
    operation_id text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    evidence jsonb
);


--
-- Name: expertise_lessons; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.expertise_lessons (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    domain_id character varying(255) NOT NULL,
    created_by_user_id text,
    code character varying(20) NOT NULL,
    polarity text NOT NULL,
    title text NOT NULL,
    sections jsonb NOT NULL,
    layer character varying(255),
    tags text[],
    canon_anchor text,
    origin_run_id uuid,
    origin_hit_id uuid,
    status text DEFAULT 'active'::text NOT NULL,
    rejected_reason text,
    salvaged_from_id uuid,
    retired_at timestamp with time zone,
    compilability text DEFAULT 'compilable'::text NOT NULL,
    compiled_criterion_id uuid,
    hit_count integer DEFAULT 0 NOT NULL,
    hit_run_count integer DEFAULT 0 NOT NULL,
    false_positive_count integer DEFAULT 0 NOT NULL,
    last_hit_at timestamp with time zone,
    last_hit_run_id uuid,
    generalized_from_ids jsonb,
    specificity text,
    example_count integer DEFAULT 0 NOT NULL,
    current_revision integer DEFAULT 1 NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    reason_kind text,
    reason_source text,
    backtest jsonb,
    sort_order integer,
    enforcement text,
    direction text
);


--
-- Name: expertise_runs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.expertise_runs (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    domain_id character varying(255) NOT NULL,
    run_index integer NOT NULL,
    is_seed_run boolean DEFAULT false NOT NULL,
    actor_type text NOT NULL,
    actor_id text NOT NULL,
    subject_type text NOT NULL,
    subject_id text NOT NULL,
    window_start timestamp with time zone,
    window_end timestamp with time zone,
    reflection_key character varying(255),
    had_human_in_loop boolean DEFAULT false NOT NULL,
    user_id text,
    workspace_id text,
    instance_count integer DEFAULT 0 NOT NULL,
    refine_count integer DEFAULT 0 NOT NULL,
    new_count integer DEFAULT 0 NOT NULL,
    started_at timestamp with time zone DEFAULT now() NOT NULL,
    completed_at timestamp with time zone,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: file_chunks; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.file_chunks (
    file_id character varying NOT NULL,
    chunk_id uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    user_id text NOT NULL,
    workspace_id text
);


--
-- Name: file_shares; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.file_shares (
    id text NOT NULL,
    file_id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    page_view_count integer DEFAULT 0 NOT NULL,
    config jsonb,
    metadata jsonb,
    visibility text DEFAULT 'private'::text NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: file_uploads; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.file_uploads (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    pathname text NOT NULL,
    size integer NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    multipart_upload_id text,
    multipart_part_size integer,
    completed_at timestamp with time zone,
    file_id text,
    expires_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: files; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.files (
    id text NOT NULL,
    user_id text NOT NULL,
    file_type character varying(255) NOT NULL,
    name text NOT NULL,
    size integer NOT NULL,
    url text NOT NULL,
    metadata jsonb,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    file_hash character varying(64),
    chunk_task_id uuid,
    embedding_task_id uuid,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    client_id text,
    source text,
    parent_id character varying(255),
    workspace_id text,
    visibility text DEFAULT 'public'::text NOT NULL,
    deleted_at timestamp with time zone,
    is_deleted boolean
);


--
-- Name: files_to_sessions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.files_to_sessions (
    file_id text NOT NULL,
    session_id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text
);


--
-- Name: fts_search_sync_capture_version; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.fts_search_sync_capture_version (
    id text NOT NULL,
    version integer NOT NULL
);


--
-- Name: fts_search_sync_revision_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.fts_search_sync_revision_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: fts_search_sync_outbox; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.fts_search_sync_outbox (
    attempts integer DEFAULT 0 NOT NULL,
    available_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    dead_at timestamp with time zone,
    document_id text NOT NULL,
    entity text NOT NULL,
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    last_error text,
    locked_until timestamp with time zone,
    priority smallint DEFAULT 10 NOT NULL,
    revision bigint DEFAULT nextval('public.fts_search_sync_revision_seq'::regclass) NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: generation_batches; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.generation_batches (
    id text NOT NULL,
    user_id text NOT NULL,
    generation_topic_id text NOT NULL,
    provider text NOT NULL,
    model text NOT NULL,
    prompt text NOT NULL,
    width integer,
    height integer,
    ratio character varying(64),
    config jsonb,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text,
    deleted_at timestamp with time zone,
    is_deleted boolean
);


--
-- Name: generation_topics; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.generation_topics (
    id text NOT NULL,
    user_id text NOT NULL,
    title text,
    cover_url text,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    type character varying(32) DEFAULT 'image'::character varying NOT NULL,
    workspace_id text,
    visibility text DEFAULT 'public'::text NOT NULL,
    deleted_at timestamp with time zone,
    is_deleted boolean
);


--
-- Name: generations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.generations (
    id text NOT NULL,
    user_id text NOT NULL,
    generation_batch_id character varying(64) NOT NULL,
    async_task_id uuid,
    file_id text,
    seed integer,
    asset jsonb,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text,
    deleted_at timestamp with time zone,
    is_deleted boolean
);


--
-- Name: global_files; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.global_files (
    hash_id character varying(64) NOT NULL,
    file_type character varying(255) NOT NULL,
    size integer NOT NULL,
    url text NOT NULL,
    metadata jsonb,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    creator text
);


--
-- Name: goal_edges; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.goal_edges (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    goal_id text NOT NULL,
    source_node_id uuid NOT NULL,
    target_node_id uuid NOT NULL,
    kind text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT goal_edges_distinct_nodes CHECK ((source_node_id <> target_node_id))
);


--
-- Name: goal_events; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.goal_events (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    goal_id text NOT NULL,
    event_type text NOT NULL,
    entity_type text NOT NULL,
    entity_id text NOT NULL,
    actor_type text NOT NULL,
    actor_id text,
    task_id text,
    operation_id text,
    reason text,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: goal_node_decisions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.goal_node_decisions (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    node_id uuid NOT NULL,
    authority text NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    question text NOT NULL,
    options jsonb,
    recommended_option_id text,
    requested_user_id text,
    requested_project_role text,
    resolved_option_id text,
    resolution text,
    resolved_by_user_id text,
    resolved_by_agent_id text,
    resolved_at timestamp with time zone,
    canceled_at timestamp with time zone,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: goal_node_work_versions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.goal_node_work_versions (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    node_id uuid NOT NULL,
    work_version_id uuid NOT NULL,
    relation text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: goal_nodes; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.goal_nodes (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    goal_id text NOT NULL,
    kind text NOT NULL,
    status text DEFAULT 'proposed'::text NOT NULL,
    title text NOT NULL,
    description text,
    task_id text,
    priority integer DEFAULT 0 NOT NULL,
    confidence numeric(4,3),
    created_by_user_id text,
    created_by_agent_id text,
    resolved_at timestamp with time zone,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT goal_nodes_confidence_range CHECK (((confidence IS NULL) OR ((confidence >= (0)::numeric) AND (confidence <= (1)::numeric))))
);


--
-- Name: goal_shares; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.goal_shares (
    id text NOT NULL,
    goal_id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    page_view_count integer DEFAULT 0 NOT NULL,
    config jsonb,
    metadata jsonb,
    visibility text DEFAULT 'private'::text NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: goal_subscriptions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.goal_subscriptions (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    goal_id text NOT NULL,
    widget_id uuid NOT NULL,
    metric_id text,
    user_id text NOT NULL,
    workspace_id text,
    enabled boolean DEFAULT false NOT NULL,
    confirmed_version_id uuid NOT NULL,
    binding_revision integer DEFAULT 1 NOT NULL,
    binding jsonb NOT NULL,
    wake_condition jsonb NOT NULL,
    freshness_policy jsonb NOT NULL,
    cursor jsonb DEFAULT '{}'::jsonb NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT goal_subscriptions_binding_revision_positive CHECK ((binding_revision > 0))
);


--
-- Name: goal_traces; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.goal_traces (
    goal_id text NOT NULL,
    trace_s3_key text,
    started_at timestamp with time zone,
    completed_at timestamp with time zone,
    final_status text,
    advances_total integer,
    ticks_total integer,
    advances_by_trigger jsonb,
    advances_by_outcome jsonb,
    ticks_by_branch jsonb,
    total_cost numeric(20,6),
    work_operations integer,
    nodes_total integer,
    work_resolved integer,
    work_retired integer,
    findings_total integer,
    gates_opened integer,
    gates_resolved integer,
    human_waiting_ms integer,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: goals; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.goals (
    id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    agent_id text,
    project_id text,
    title text NOT NULL,
    requirement text,
    max_rounds integer,
    max_total_cost numeric(20,6),
    status text DEFAULT 'planning'::text NOT NULL,
    subject_type text,
    subject_id text,
    started_at timestamp with time zone,
    completed_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    config jsonb,
    deleted_at timestamp with time zone,
    is_deleted boolean,
    visibility text DEFAULT 'public'::text NOT NULL,
    archived_at timestamp with time zone
);


--
-- Name: inbound_webhooks; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.inbound_webhooks (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    kind text NOT NULL,
    name text,
    status text DEFAULT 'pending'::text NOT NULL,
    agent_id text NOT NULL,
    topic_id text,
    instructions text,
    secret text,
    verification jsonb NOT NULL,
    config jsonb NOT NULL,
    state jsonb DEFAULT '{}'::jsonb NOT NULL,
    connector_id uuid,
    dedupe_key text,
    next_maintenance_at timestamp with time zone,
    maintenance_failures integer DEFAULT 0 NOT NULL,
    last_delivery_at timestamp with time zone,
    last_error text,
    wake_count integer DEFAULT 0 NOT NULL,
    wake_window_started_at timestamp with time zone DEFAULT now() NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: knowledge_base_files; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.knowledge_base_files (
    knowledge_base_id text NOT NULL,
    file_id text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    user_id text NOT NULL,
    workspace_id text
);


--
-- Name: knowledge_bases; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.knowledge_bases (
    id text NOT NULL,
    name text NOT NULL,
    description text,
    avatar text,
    type text,
    user_id text NOT NULL,
    is_public boolean DEFAULT false,
    settings jsonb,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    client_id text,
    workspace_id text,
    visibility text DEFAULT 'public'::text NOT NULL,
    deleted_at timestamp with time zone,
    is_deleted boolean
);


--
-- Name: linear_connections; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.linear_connections (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    organization_id character varying(255) NOT NULL,
    organization_name character varying(255) NOT NULL,
    organization_url_key character varying(255) NOT NULL,
    actor_external_id character varying(255) NOT NULL,
    actor_name character varying(255) NOT NULL,
    credentials text,
    token_expires_at timestamp with time zone,
    revoked_at timestamp with time zone,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: linear_sync_rules; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.linear_sync_rules (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    project_id text NOT NULL,
    connection_id uuid NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    team_id character varying(255) NOT NULL,
    team_name character varying(255) NOT NULL,
    linear_project_id character varying(255),
    linear_project_name character varying(255),
    state_types jsonb NOT NULL,
    last_run_at timestamp with time zone,
    last_result jsonb,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: live_surface_runs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.live_surface_runs (
    id text NOT NULL,
    surface_id text NOT NULL,
    user_id text NOT NULL,
    trigger text NOT NULL,
    status text NOT NULL,
    script_hash text NOT NULL,
    data_hash text,
    data_model jsonb,
    data_source_run_id text,
    unchanged boolean DEFAULT false NOT NULL,
    prev_run_id text,
    fallback text,
    duration_ms integer,
    logs jsonb,
    error jsonb,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    finished_at timestamp with time zone
);


--
-- Name: live_surfaces; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.live_surfaces (
    id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    title text NOT NULL,
    fallback text DEFAULT ''::text NOT NULL,
    presentation text,
    operations jsonb NOT NULL,
    output_schema jsonb NOT NULL,
    sandbox jsonb NOT NULL,
    latest_ok_run_id text,
    latest_run_id text,
    work_id text,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: llm_generation_tracing; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.llm_generation_tracing (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    scenario text NOT NULL,
    prompt_version text NOT NULL,
    prompt_hash text NOT NULL,
    schema_name text,
    user_id text NOT NULL,
    agent_id text,
    topic_id text,
    trigger text,
    parent_tracing_id uuid,
    provider text,
    model text,
    success boolean NOT NULL,
    error_code text,
    error_detail text,
    validation_failed boolean DEFAULT false NOT NULL,
    input_hash text,
    input_hint text,
    latency_ms integer,
    input_tokens integer,
    output_tokens integer,
    cost_usd numeric(12,8),
    storage_key text,
    feedback_signal text,
    feedback_score numeric(3,2),
    feedback_source text,
    feedback_data jsonb,
    feedback_updated_at timestamp with time zone,
    trace_id text,
    span_id text,
    metadata jsonb DEFAULT '{}'::jsonb,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text
);


--
-- Name: meeting_minutes; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.meeting_minutes (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    meeting_id uuid NOT NULL,
    summary text,
    chapters jsonb DEFAULT '[]'::jsonb NOT NULL,
    decisions jsonb DEFAULT '[]'::jsonb NOT NULL,
    action_items jsonb DEFAULT '[]'::jsonb NOT NULL,
    keywords jsonb DEFAULT '[]'::jsonb NOT NULL,
    document_id text,
    model text,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: meeting_segments; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.meeting_segments (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    meeting_id uuid NOT NULL,
    speaker_id uuid,
    source text NOT NULL,
    seq integer NOT NULL,
    start_ms integer NOT NULL,
    end_ms integer NOT NULL,
    text text NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: meeting_speakers; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.meeting_speakers (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    meeting_id uuid NOT NULL,
    label text NOT NULL,
    display_name text,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: meetings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.meetings (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    title text NOT NULL,
    status text DEFAULT 'recording'::text NOT NULL,
    platform text NOT NULL,
    realtime_provider text NOT NULL,
    refine_provider text NOT NULL,
    language text DEFAULT 'auto'::text NOT NULL,
    started_at timestamp with time zone DEFAULT now() NOT NULL,
    ended_at timestamp with time zone,
    duration_ms integer,
    audio_file_id text,
    local_audio_path text,
    visibility text DEFAULT 'private'::text NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    error jsonb
);


--
-- Name: message_chunks; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.message_chunks (
    message_id text NOT NULL,
    chunk_id uuid NOT NULL,
    user_id text NOT NULL,
    workspace_id text
);


--
-- Name: message_groups; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.message_groups (
    id character varying(255) NOT NULL,
    topic_id text,
    user_id text NOT NULL,
    parent_group_id character varying(255),
    parent_message_id text,
    title character varying(255),
    description text,
    client_id character varying(255),
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    type text,
    content text,
    editor_data jsonb,
    metadata jsonb,
    workspace_id text
);


--
-- Name: message_plugins; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.message_plugins (
    id text NOT NULL,
    tool_call_id text,
    type text DEFAULT 'default'::text,
    api_name text,
    arguments text,
    identifier text,
    state jsonb,
    error jsonb,
    user_id text NOT NULL,
    client_id text,
    intervention jsonb,
    workspace_id text
);


--
-- Name: message_queries; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.message_queries (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    message_id text NOT NULL,
    rewrite_query text,
    user_query text,
    embeddings_id uuid,
    user_id text NOT NULL,
    client_id text,
    workspace_id text
);


--
-- Name: message_query_chunks; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.message_query_chunks (
    id text NOT NULL,
    query_id uuid NOT NULL,
    chunk_id uuid NOT NULL,
    similarity numeric(6,5),
    user_id text NOT NULL,
    workspace_id text
);


--
-- Name: message_translates; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.message_translates (
    id text NOT NULL,
    content text,
    "from" text,
    "to" text,
    user_id text NOT NULL,
    client_id text,
    workspace_id text
);


--
-- Name: message_tts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.message_tts (
    id text NOT NULL,
    content_md5 text,
    file_id text,
    voice text,
    user_id text NOT NULL,
    client_id text,
    workspace_id text
);


--
-- Name: messages; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.messages (
    id text NOT NULL,
    role character varying(255) NOT NULL,
    content text,
    model text,
    provider text,
    favorite boolean DEFAULT false,
    error jsonb,
    tools jsonb,
    trace_id text,
    observation_id text,
    user_id text NOT NULL,
    session_id text,
    topic_id text,
    parent_id text,
    quota_id text,
    agent_id text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    client_id text,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    thread_id text,
    reasoning jsonb,
    search jsonb,
    metadata jsonb,
    group_id text,
    target_id text,
    message_group_id character varying(255),
    editor_data jsonb,
    summary text,
    usage jsonb,
    workspace_id text,
    deleted_at timestamp with time zone,
    is_deleted boolean
);


--
-- Name: messages_files; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.messages_files (
    file_id text NOT NULL,
    message_id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text
);


--
-- Name: messenger_account_links; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.messenger_account_links (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text NOT NULL,
    platform character varying(50) NOT NULL,
    tenant_id character varying(255) DEFAULT ''::character varying NOT NULL,
    platform_user_id character varying(255) NOT NULL,
    platform_username text,
    active_agent_id text,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text,
    application_id character varying(255),
    credentials text
);


--
-- Name: messenger_installations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.messenger_installations (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    platform character varying(50) NOT NULL,
    tenant_id character varying(255) NOT NULL,
    application_id character varying(255) NOT NULL,
    account_id character varying(255),
    credentials text NOT NULL,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    token_expires_at timestamp with time zone,
    installed_by_user_id text,
    installed_by_platform_user_id character varying(255),
    revoked_at timestamp with time zone,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: metric_points; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.metric_points (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    metric_id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    value numeric(20,6) NOT NULL,
    observed_at timestamp with time zone NOT NULL,
    actor_type text NOT NULL,
    actor_id text,
    operation_id text,
    source_type text NOT NULL,
    metadata jsonb,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: metrics; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.metrics (
    id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    subject_type text NOT NULL,
    subject_id text NOT NULL,
    key text NOT NULL,
    title text,
    kind text DEFAULT 'gauge'::text NOT NULL,
    unit text,
    config jsonb,
    metadata jsonb,
    deleted_at timestamp with time zone,
    is_deleted boolean,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: nextauth_accounts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.nextauth_accounts (
    access_token text,
    expires_at integer,
    id_token text,
    provider text NOT NULL,
    "providerAccountId" text NOT NULL,
    refresh_token text,
    scope text,
    session_state text,
    token_type text,
    type text NOT NULL,
    user_id text NOT NULL
);


--
-- Name: nextauth_authenticators; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.nextauth_authenticators (
    counter integer NOT NULL,
    "credentialBackedUp" boolean NOT NULL,
    "credentialDeviceType" text NOT NULL,
    "credentialID" text NOT NULL,
    "credentialPublicKey" text NOT NULL,
    "providerAccountId" text NOT NULL,
    transports text,
    user_id text NOT NULL
);


--
-- Name: nextauth_sessions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.nextauth_sessions (
    expires timestamp without time zone NOT NULL,
    "sessionToken" text NOT NULL,
    user_id text NOT NULL
);


--
-- Name: nextauth_verificationtokens; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.nextauth_verificationtokens (
    expires timestamp without time zone NOT NULL,
    identifier text NOT NULL,
    token text NOT NULL
);


--
-- Name: notification_deliveries; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.notification_deliveries (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    notification_id uuid NOT NULL,
    channel text NOT NULL,
    status text NOT NULL,
    provider_message_id text,
    failed_reason text,
    sent_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: notifications; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.notifications (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text NOT NULL,
    category text NOT NULL,
    type text NOT NULL,
    title text NOT NULL,
    content text NOT NULL,
    dedupe_key text,
    action_url text,
    is_read boolean DEFAULT false NOT NULL,
    is_archived boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text,
    context text,
    metadata jsonb
);


--
-- Name: oauth_handoffs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.oauth_handoffs (
    id text NOT NULL,
    client character varying(50) NOT NULL,
    payload jsonb NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: oidc_access_tokens; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.oidc_access_tokens (
    id character varying(255) NOT NULL,
    data jsonb NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    consumed_at timestamp with time zone,
    user_id text NOT NULL,
    client_id character varying(255) NOT NULL,
    grant_id character varying(255),
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: oidc_authorization_codes; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.oidc_authorization_codes (
    id character varying(255) NOT NULL,
    data jsonb NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    consumed_at timestamp with time zone,
    user_id text NOT NULL,
    client_id character varying(255) NOT NULL,
    grant_id character varying(255),
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: oidc_clients; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.oidc_clients (
    id character varying(255) NOT NULL,
    name text NOT NULL,
    description text,
    client_secret character varying(255),
    redirect_uris text[] NOT NULL,
    grants text[] NOT NULL,
    response_types text[] NOT NULL,
    scopes text[] NOT NULL,
    token_endpoint_auth_method character varying(20),
    application_type character varying(20),
    client_uri text,
    logo_uri text,
    policy_uri text,
    tos_uri text,
    is_first_party boolean DEFAULT false,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    user_id text,
    workspace_id text,
    enabled boolean,
    last_used_at timestamp with time zone
);


--
-- Name: oidc_consents; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.oidc_consents (
    user_id text NOT NULL,
    client_id character varying(255) NOT NULL,
    scopes text[] NOT NULL,
    expires_at timestamp with time zone,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: oidc_device_codes; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.oidc_device_codes (
    id character varying(255) NOT NULL,
    data jsonb NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    consumed_at timestamp with time zone,
    user_id text,
    client_id character varying(255) NOT NULL,
    grant_id character varying(255),
    user_code character varying(255),
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: oidc_grants; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.oidc_grants (
    id character varying(255) NOT NULL,
    data jsonb NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    consumed_at timestamp with time zone,
    user_id text NOT NULL,
    client_id character varying(255) NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: oidc_interactions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.oidc_interactions (
    id character varying(255) NOT NULL,
    data jsonb NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: oidc_refresh_tokens; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.oidc_refresh_tokens (
    id character varying(255) NOT NULL,
    data jsonb NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    consumed_at timestamp with time zone,
    user_id text NOT NULL,
    client_id character varying(255) NOT NULL,
    grant_id character varying(255),
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: oidc_sessions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.oidc_sessions (
    id character varying(255) NOT NULL,
    data jsonb NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    user_id text NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: passkey; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.passkey (
    aaguid text,
    "backedUp" boolean,
    counter integer,
    "createdAt" timestamp without time zone DEFAULT now(),
    "credentialID" text NOT NULL,
    "deviceType" text,
    id text NOT NULL,
    name text,
    "publicKey" text NOT NULL,
    transports text,
    "userId" text NOT NULL
);


--
-- Name: project_agents; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.project_agents (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    project_id text NOT NULL,
    agent_id text NOT NULL,
    added_by_user_id text,
    workspace_id text,
    role text,
    responsibility text,
    enabled boolean DEFAULT true NOT NULL,
    sort_order integer DEFAULT 0 NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: project_chat_groups; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.project_chat_groups (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    project_id text NOT NULL,
    chat_group_id text NOT NULL,
    added_by_user_id text,
    workspace_id text,
    role text,
    responsibility text,
    enabled boolean DEFAULT true NOT NULL,
    sort_order integer DEFAULT 0 NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: project_completion_reviews; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.project_completion_reviews (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    project_id text NOT NULL,
    reviewer_user_id text,
    workspace_id text,
    round integer NOT NULL,
    decision text NOT NULL,
    comment text,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT project_completion_reviews_round_positive CHECK ((round > 0))
);


--
-- Name: project_environments; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.project_environments (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    project_id text NOT NULL,
    environment_id uuid NOT NULL,
    workspace_id text,
    added_by_user_id text,
    default_instance_id uuid,
    enabled boolean DEFAULT true NOT NULL,
    is_default boolean DEFAULT false NOT NULL,
    sort_order integer DEFAULT 0 NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT project_environments_default_enabled CHECK (((NOT is_default) OR enabled))
);


--
-- Name: project_knowledge_bases; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.project_knowledge_bases (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    project_id text NOT NULL,
    knowledge_base_id text NOT NULL,
    added_by_user_id text,
    workspace_id text,
    enabled boolean DEFAULT true NOT NULL,
    sort_order integer DEFAULT 0 NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: project_members; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.project_members (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    project_id text NOT NULL,
    workspace_id text NOT NULL,
    user_id text NOT NULL,
    added_by_user_id text,
    role text DEFAULT 'member'::text NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: project_sites; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.project_sites (
    id text NOT NULL,
    project_id text NOT NULL,
    workspace_id text,
    created_by_user_id text,
    name character varying(255) NOT NULL,
    origins text[] NOT NULL,
    acceptance_id uuid,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    last_seen_at timestamp with time zone,
    CONSTRAINT project_sites_name_not_empty CHECK ((length(btrim((name)::text)) > 0)),
    CONSTRAINT project_sites_origins_not_empty CHECK ((cardinality(origins) > 0))
);


--
-- Name: project_working_directories; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.project_working_directories (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    project_id text NOT NULL,
    device_id uuid,
    workspace_id text,
    added_by_user_id text,
    path text NOT NULL,
    name character varying(255) NOT NULL,
    permission text DEFAULT 'readWrite'::text NOT NULL,
    is_primary boolean DEFAULT false NOT NULL,
    sort_order integer DEFAULT 0 NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT project_working_directories_name_not_empty CHECK ((length(btrim((name)::text)) > 0)),
    CONSTRAINT project_working_directories_path_not_empty CHECK ((length(btrim(path)) > 0))
);


--
-- Name: project_works; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.project_works (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    project_id text NOT NULL,
    work_id text NOT NULL,
    added_by_user_id text,
    workspace_id text,
    sort_order integer DEFAULT 0 NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: projects; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.projects (
    id text NOT NULL,
    slug character varying(100),
    name character varying(255) NOT NULL,
    description text,
    avatar text,
    status text DEFAULT 'backlog'::text NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    visibility text DEFAULT 'public'::text NOT NULL,
    completed_review_id uuid,
    started_at timestamp with time zone,
    completed_at timestamp with time zone,
    archived_at timestamp with time zone,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    identifier character varying(6),
    coordinator_agent_id text,
    deleted_at timestamp with time zone,
    is_deleted boolean,
    sort_order integer,
    CONSTRAINT projects_completed_requires_human_review CHECK (((status <> 'completed'::text) OR ((completed_review_id IS NOT NULL) AND (completed_at IS NOT NULL))))
);


--
-- Name: push_live_activities; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.push_live_activities (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text NOT NULL,
    device_id text NOT NULL,
    activity_key text NOT NULL,
    operation_id text NOT NULL,
    activity_id text NOT NULL,
    push_token text NOT NULL,
    apns_environment text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    last_seen_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT push_live_activities_apns_environment_check CHECK ((apns_environment = ANY (ARRAY['sandbox'::text, 'production'::text])))
);


--
-- Name: push_tokens; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.push_tokens (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text NOT NULL,
    expo_token text NOT NULL,
    device_id text NOT NULL,
    platform text NOT NULL,
    app_version text,
    locale text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    last_seen_at timestamp with time zone DEFAULT now() NOT NULL,
    apns_environment text,
    live_activity_push_to_start_token text,
    app text DEFAULT 'lobehub'::text NOT NULL,
    CONSTRAINT push_tokens_apns_environment_check CHECK (((apns_environment IS NULL) OR (apns_environment = ANY (ARRAY['sandbox'::text, 'production'::text]))))
);


--
-- Name: rag_eval_dataset_records; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.rag_eval_dataset_records (
    dataset_id text NOT NULL,
    ideal text,
    question text,
    reference_files text[],
    metadata jsonb,
    user_id text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    id text NOT NULL,
    workspace_id text
);


--
-- Name: rag_eval_datasets; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.rag_eval_datasets (
    description text,
    name text NOT NULL,
    knowledge_base_id text,
    user_id text,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    id text NOT NULL,
    workspace_id text
);


--
-- Name: rag_eval_evaluation_records; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.rag_eval_evaluation_records (
    question text NOT NULL,
    answer text,
    context text[],
    ideal text,
    status text,
    error jsonb,
    language_model text,
    embedding_model text,
    question_embedding_id uuid,
    duration integer,
    dataset_record_id text NOT NULL,
    evaluation_id text NOT NULL,
    user_id text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    id text NOT NULL,
    workspace_id text
);


--
-- Name: rag_eval_evaluations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.rag_eval_evaluations (
    name text NOT NULL,
    description text,
    eval_records_url text,
    status text,
    error jsonb,
    dataset_id text NOT NULL,
    knowledge_base_id text,
    language_model text,
    embedding_model text,
    user_id text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    id text NOT NULL,
    workspace_id text
);


--
-- Name: rbac_permissions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.rbac_permissions (
    code text NOT NULL,
    name text NOT NULL,
    description text,
    category text NOT NULL,
    is_active boolean DEFAULT true NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    id text NOT NULL
);


--
-- Name: rbac_role_permissions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.rbac_role_permissions (
    role_id text NOT NULL,
    permission_id text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: rbac_roles; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.rbac_roles (
    name text NOT NULL,
    display_name text NOT NULL,
    description text,
    is_system boolean DEFAULT false NOT NULL,
    is_active boolean DEFAULT true NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    metadata jsonb DEFAULT '{}'::jsonb,
    id text NOT NULL,
    workspace_id text
);


--
-- Name: rbac_user_roles; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.rbac_user_roles (
    user_id text NOT NULL,
    role_id text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    expires_at timestamp with time zone,
    workspace_id text,
    id uuid DEFAULT gen_random_uuid() NOT NULL
);


--
-- Name: resource_permissions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.resource_permissions (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    resource_type text NOT NULL,
    resource_id text NOT NULL,
    workspace_id text NOT NULL,
    access_level text NOT NULL,
    created_by text,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    user_id text
);


--
-- Name: resource_transfer_requests; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.resource_transfer_requests (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    resource_type text NOT NULL,
    resource_id text NOT NULL,
    workspace_id text NOT NULL,
    initiator_id text,
    recipient_id text,
    previous_owner_id text,
    status text DEFAULT 'pending'::text NOT NULL,
    options jsonb,
    expires_at timestamp with time zone NOT NULL,
    resolved_at timestamp with time zone,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: scm_change_requests; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.scm_change_requests (
    id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    provider text NOT NULL,
    repo_full_name character varying(255) NOT NULL,
    repo_external_id character varying(255),
    number integer NOT NULL,
    external_id character varying(255),
    url text NOT NULL,
    title text,
    author_external_id character varying(255),
    author_external_login character varying(255),
    head_ref character varying(255),
    head_sha character varying(255),
    base_ref character varying(255),
    is_draft boolean DEFAULT false NOT NULL,
    state text NOT NULL,
    merged_at timestamp with time zone,
    closed_at timestamp with time zone,
    merged_by_external_id character varying(255),
    ci_status text,
    ci_head_sha character varying(255),
    checks jsonb,
    review_decision text,
    merge_state_status character varying(255),
    installation_id uuid,
    acceptance_id uuid,
    work_id text,
    topic_id text,
    task_id text,
    wake_count integer DEFAULT 0 NOT NULL,
    last_wake_at timestamp with time zone,
    last_event_at timestamp with time zone,
    last_event_kind text,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: scm_identities; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.scm_identities (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text NOT NULL,
    provider text NOT NULL,
    external_user_id character varying(255) NOT NULL,
    external_login character varying(255) NOT NULL,
    credentials text,
    token_expires_at timestamp with time zone,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: scm_installations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.scm_installations (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    provider text NOT NULL,
    installation_id character varying(255) NOT NULL,
    account_login character varying(255) NOT NULL,
    account_external_id character varying(255) NOT NULL,
    account_type text NOT NULL,
    repository_selection text NOT NULL,
    repositories jsonb DEFAULT '[]'::jsonb NOT NULL,
    installed_by_external_user_id character varying(255),
    installed_by_external_login character varying(255),
    suspended_at timestamp with time zone,
    revoked_at timestamp with time zone,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: scm_webhook_deliveries; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.scm_webhook_deliveries (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    provider text NOT NULL,
    delivery_id character varying(255) NOT NULL,
    event character varying(255) NOT NULL,
    action character varying(255),
    installation_id character varying(255),
    repo_full_name character varying(255),
    number integer,
    status text NOT NULL,
    error text,
    received_at timestamp with time zone DEFAULT now() NOT NULL,
    processed_at timestamp with time zone
);


--
-- Name: session_groups; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.session_groups (
    id text NOT NULL,
    name text NOT NULL,
    sort integer,
    user_id text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    client_id text,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text,
    visibility text DEFAULT 'public'::text NOT NULL,
    deleted_at timestamp with time zone,
    is_deleted boolean
);


--
-- Name: sessions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sessions (
    id text NOT NULL,
    slug character varying(100) NOT NULL,
    title text,
    description text,
    avatar text,
    background_color text,
    type text DEFAULT 'agent'::text,
    user_id text NOT NULL,
    group_id text,
    pinned boolean DEFAULT false,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    client_id text,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text
);


--
-- Name: signal_decision_labels; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.signal_decision_labels (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    decision_id uuid NOT NULL,
    source text NOT NULL,
    label text NOT NULL,
    confidence real,
    actor text,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: signal_decisions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.signal_decisions (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    signal_id uuid NOT NULL,
    agent_id text,
    user_id text NOT NULL,
    workspace_id text,
    scope_key text NOT NULL,
    pipeline_version text NOT NULL,
    outcome text NOT NULL,
    final_reason text,
    to_tag text,
    verdicts jsonb DEFAULT '[]'::jsonb NOT NULL,
    llm_tracing_ids jsonb DEFAULT '[]'::jsonb NOT NULL,
    operation_id text,
    topic_id text,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: signals; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.signals (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    source text NOT NULL,
    type text NOT NULL,
    external_id text NOT NULL,
    account_id uuid,
    agent_id text,
    payload jsonb DEFAULT '{}'::jsonb NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    attempts integer DEFAULT 0 NOT NULL,
    error text,
    occurred_at timestamp with time zone,
    processed_at timestamp with time zone,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    scope_key text,
    payload_purged_at timestamp with time zone,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL
);


--
-- Name: system_bot_providers; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.system_bot_providers (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    platform character varying(50) NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    credentials text NOT NULL,
    application_id character varying(255),
    settings jsonb DEFAULT '{}'::jsonb NOT NULL,
    connection_mode character varying(20),
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: task_activities; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.task_activities (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    task_id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    actor_user_id text,
    actor_agent_id text,
    type text NOT NULL,
    payload jsonb,
    visibility text DEFAULT 'public'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: task_comments; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.task_comments (
    id text NOT NULL,
    task_id text NOT NULL,
    user_id text NOT NULL,
    author_user_id text,
    author_agent_id text,
    content text NOT NULL,
    editor_data jsonb,
    brief_id text,
    topic_id text,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text,
    visibility text DEFAULT 'public'::text NOT NULL
);


--
-- Name: task_dependencies; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.task_dependencies (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    task_id text NOT NULL,
    depends_on_id text NOT NULL,
    user_id text NOT NULL,
    type text DEFAULT 'blocks'::text NOT NULL,
    condition jsonb,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text,
    visibility text DEFAULT 'public'::text NOT NULL
);


--
-- Name: task_documents; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.task_documents (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    task_id text NOT NULL,
    document_id text NOT NULL,
    user_id text NOT NULL,
    pinned_by text DEFAULT 'agent'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text,
    visibility text DEFAULT 'public'::text NOT NULL
);


--
-- Name: task_external_links; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.task_external_links (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    task_id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    provider text NOT NULL,
    external_id character varying(255) NOT NULL,
    external_identifier character varying(255) NOT NULL,
    external_url text NOT NULL,
    external_container_id character varying(255),
    external_updated_at timestamp with time zone,
    synced_hash text NOT NULL,
    last_synced_at timestamp with time zone DEFAULT now() NOT NULL,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: task_label_links; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.task_label_links (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    task_id text NOT NULL,
    label_id uuid NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: task_labels; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.task_labels (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text,
    workspace_id text,
    parent_id uuid,
    is_group boolean DEFAULT false NOT NULL,
    name text NOT NULL,
    description text,
    color text,
    sort_order integer DEFAULT 0 NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: task_topics; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.task_topics (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    task_id text NOT NULL,
    topic_id text,
    user_id text NOT NULL,
    seq integer NOT NULL,
    operation_id text,
    status text DEFAULT 'running'::text NOT NULL,
    handoff jsonb,
    review_passed integer,
    review_score integer,
    review_scores jsonb,
    review_iteration integer,
    reviewed_at timestamp with time zone,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text,
    visibility text DEFAULT 'public'::text NOT NULL,
    trigger text
);


--
-- Name: tasks; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.tasks (
    id text NOT NULL,
    identifier text NOT NULL,
    seq integer NOT NULL,
    created_by_user_id text NOT NULL,
    created_by_agent_id text,
    assignee_user_id text,
    assignee_agent_id text,
    parent_task_id text,
    name text,
    description character varying(255),
    instruction text NOT NULL,
    status text DEFAULT 'backlog'::text NOT NULL,
    priority integer DEFAULT 0,
    sort_order integer DEFAULT 0,
    heartbeat_interval integer,
    heartbeat_timeout integer,
    last_heartbeat_at timestamp with time zone,
    schedule_pattern text,
    schedule_timezone text DEFAULT 'UTC'::text,
    total_topics integer DEFAULT 0,
    max_topics integer,
    current_topic_id text,
    context jsonb DEFAULT '{}'::jsonb,
    config jsonb DEFAULT '{}'::jsonb,
    error text,
    started_at timestamp with time zone,
    completed_at timestamp with time zone,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    automation_mode text,
    editor_data jsonb,
    workspace_id text,
    visibility text DEFAULT 'public'::text NOT NULL,
    project_id text,
    deleted_at timestamp with time zone,
    is_deleted boolean,
    archived_at timestamp with time zone
);


--
-- Name: threads; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.threads (
    id text NOT NULL,
    title text,
    type text NOT NULL,
    status text,
    topic_id text NOT NULL,
    source_message_id text,
    parent_thread_id text,
    user_id text NOT NULL,
    last_active_at timestamp with time zone DEFAULT now(),
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    client_id text,
    content text,
    editor_data jsonb,
    agent_id text,
    group_id text,
    metadata jsonb,
    workspace_id text,
    deleted_at timestamp with time zone,
    is_deleted boolean
);


--
-- Name: topic_analyses; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.topic_analyses (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    topic_id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    taxonomy_version text NOT NULL,
    category text NOT NULL,
    secondary_category text,
    intent text,
    outcome text,
    labels jsonb,
    metadata jsonb,
    model text,
    provider text,
    topic_model text,
    topic_provider text,
    total_tokens bigint,
    total_input_tokens bigint,
    total_output_tokens bigint,
    total_cost numeric(20,6),
    llm_calls integer,
    tool_calls integer,
    user_messages integer,
    assistant_messages integer,
    last_message_id text,
    last_message_updated_at timestamp with time zone,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    review jsonb
);


--
-- Name: topic_comment_mentions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.topic_comment_mentions (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    comment_id text NOT NULL,
    mentioned_user_id text NOT NULL,
    workspace_id text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: topic_comments; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.topic_comments (
    id text NOT NULL,
    topic_id text NOT NULL,
    message_id text,
    parent_comment_id text,
    author_user_id text,
    workspace_id text NOT NULL,
    content text NOT NULL,
    editor_data jsonb,
    client_id text NOT NULL,
    anchor_preview jsonb,
    deleted_at timestamp with time zone,
    moderated_at timestamp with time zone,
    moderated_by_user_id text,
    moderation_expires_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT topic_comments_anchored_requires_preview CHECK (((message_id IS NULL) OR (anchor_preview IS NOT NULL))),
    CONSTRAINT topic_comments_deleted_not_recoverable CHECK (((deleted_at IS NULL) OR (moderated_at IS NULL))),
    CONSTRAINT topic_comments_moderation_window_consistent CHECK (((moderated_at IS NULL) = (moderation_expires_at IS NULL))),
    CONSTRAINT topic_comments_reply_has_no_anchor CHECK (((parent_comment_id IS NULL) OR ((message_id IS NULL) AND (anchor_preview IS NULL))))
);


--
-- Name: topic_documents; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.topic_documents (
    document_id text NOT NULL,
    topic_id text NOT NULL,
    user_id text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text
);


--
-- Name: topic_shares; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.topic_shares (
    id text NOT NULL,
    topic_id text NOT NULL,
    user_id text NOT NULL,
    visibility text DEFAULT 'private'::text NOT NULL,
    page_view_count integer DEFAULT 0 NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text
);


--
-- Name: topics; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.topics (
    id text NOT NULL,
    session_id text,
    user_id text NOT NULL,
    favorite boolean DEFAULT false,
    title text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    client_id text,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    history_summary text,
    metadata jsonb,
    group_id text,
    content text,
    editor_data jsonb,
    agent_id text,
    trigger text,
    mode text,
    description text,
    status text,
    completed_at timestamp with time zone,
    total_cost numeric(20,6),
    total_input_tokens bigint,
    total_output_tokens bigint,
    total_tokens bigint,
    cost jsonb,
    usage jsonb,
    model text,
    provider text,
    sender_id text,
    workspace_id text,
    deleted_at timestamp with time zone,
    is_deleted boolean,
    project_id text,
    project_working_directory_id uuid,
    visibility text
);


--
-- Name: trash_items; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.trash_items (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    resource_type text NOT NULL,
    resource_id text NOT NULL,
    title text,
    meta jsonb,
    root_id uuid,
    user_id text NOT NULL,
    workspace_id text,
    deleted_by_user_id text,
    deleted_at timestamp with time zone DEFAULT now() NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    project_id text
);


--
-- Name: two_factor; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.two_factor (
    backup_codes text NOT NULL,
    id text NOT NULL,
    secret text NOT NULL,
    user_id text NOT NULL
);


--
-- Name: unstructured_chunks; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.unstructured_chunks (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    text text,
    metadata jsonb,
    index integer,
    type character varying,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    parent_id character varying,
    composite_id uuid,
    user_id text,
    file_id character varying,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    client_id text,
    workspace_id text
);


--
-- Name: user_connector_tools; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_connector_tools (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_connector_id uuid NOT NULL,
    user_id text NOT NULL,
    tool_name character varying(255) NOT NULL,
    display_name character varying(255),
    description text,
    input_schema jsonb,
    output_schema jsonb,
    crud_type text NOT NULL,
    render_config jsonb,
    permission text NOT NULL,
    is_work_artifact boolean DEFAULT false NOT NULL,
    work_artifact_config jsonb,
    limit_config jsonb,
    metadata jsonb,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text
);


--
-- Name: user_connectors; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_connectors (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text NOT NULL,
    identifier character varying(255) NOT NULL,
    name character varying(255) NOT NULL,
    source_type text NOT NULL,
    mcp_server_url text,
    mcp_connection_type text,
    mcp_stdio_config jsonb,
    status text NOT NULL,
    is_enabled boolean DEFAULT true NOT NULL,
    oidc_config jsonb,
    credentials text,
    token_expires_at timestamp with time zone,
    metadata jsonb,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text,
    agent_id text,
    visibility text DEFAULT 'public'::text NOT NULL
);


--
-- Name: user_contact_requests; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_contact_requests (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    requester_id text NOT NULL,
    addressee_id text NOT NULL,
    message text,
    status text DEFAULT 'pending'::text NOT NULL,
    responded_at timestamp with time zone,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text,
    source jsonb,
    CONSTRAINT user_contact_requests_not_self_check CHECK ((requester_id <> addressee_id))
);


--
-- Name: user_contact_tag_assignments; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_contact_tag_assignments (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    tag_id uuid NOT NULL,
    contact_id uuid NOT NULL,
    user_id text NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: user_contact_tags; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_contact_tags (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text NOT NULL,
    name text NOT NULL,
    color text,
    sort_order integer DEFAULT 0 NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: user_contacts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_contacts (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text NOT NULL,
    type text NOT NULL,
    contact_user_id text,
    agent_id text,
    remark text,
    description text,
    phones text[],
    metadata jsonb,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    workspace_id text
);


--
-- Name: user_emoji_packs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_emoji_packs (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text NOT NULL,
    pack_id text NOT NULL,
    sort_order integer DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: user_favorites; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_favorites (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    type text NOT NULL,
    target_id text NOT NULL,
    path text NOT NULL,
    title text NOT NULL,
    icon text,
    sort_order integer DEFAULT 0 NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: user_installed_plugins; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_installed_plugins (
    user_id text NOT NULL,
    identifier text NOT NULL,
    type text NOT NULL,
    manifest jsonb,
    settings jsonb,
    custom_params jsonb,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    source character varying(255),
    workspace_id text
);


--
-- Name: user_memories; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_memories (
    id character varying(255) NOT NULL,
    user_id text,
    memory_category character varying(255),
    memory_layer character varying(255),
    memory_type character varying(255),
    title character varying(255),
    summary text,
    summary_vector_1024 public.vector(1024),
    details text,
    details_vector_1024 public.vector(1024),
    status character varying(255),
    accessed_count bigint DEFAULT 0,
    last_accessed_at timestamp with time zone NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    metadata jsonb,
    tags text[],
    captured_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    is_deleted boolean,
    state text,
    user_locked boolean DEFAULT false
);


--
-- Name: user_memories_activities; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_memories_activities (
    id character varying(255) NOT NULL,
    user_id text,
    user_memory_id character varying(255),
    metadata jsonb,
    tags text[],
    type character varying(255) NOT NULL,
    status character varying(255) DEFAULT 'pending'::character varying NOT NULL,
    timezone character varying(255),
    starts_at timestamp with time zone,
    ends_at timestamp with time zone,
    associated_objects jsonb,
    associated_subjects jsonb,
    associated_locations jsonb,
    notes text,
    narrative text,
    narrative_vector public.vector(1024),
    feedback text,
    feedback_vector public.vector(1024),
    captured_at timestamp with time zone DEFAULT now() NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    dossier_id character varying(255),
    injectable boolean DEFAULT true NOT NULL
);


--
-- Name: user_memories_context_projects; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_memories_context_projects (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    context_id character varying(255) NOT NULL,
    project_id text NOT NULL,
    user_id text,
    metadata jsonb,
    source text NOT NULL,
    evidence_count integer DEFAULT 0 NOT NULL,
    is_primary boolean DEFAULT false NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: user_memories_contexts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_memories_contexts (
    id character varying(255) NOT NULL,
    user_memory_ids jsonb,
    associated_objects jsonb,
    associated_subjects jsonb,
    title text,
    description text,
    description_vector public.vector(1024),
    type character varying(255),
    current_status text,
    score_impact numeric DEFAULT 0,
    score_urgency numeric DEFAULT 0,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    user_id text,
    metadata jsonb,
    tags text[],
    captured_at timestamp with time zone DEFAULT now() NOT NULL,
    user_memory_id character varying(255),
    now text,
    next_steps jsonb,
    open_questions jsonb,
    first_seen_at timestamp with time zone,
    last_evidence_at timestamp with time zone,
    synthesized_at timestamp with time zone
);


--
-- Name: user_memories_dossiers; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_memories_dossiers (
    id character varying(255) NOT NULL,
    context_id character varying(255),
    user_id text,
    workspace_id text,
    agent_id text,
    project_id text,
    user_memory_id character varying(255),
    metadata jsonb,
    title text,
    summary text,
    summary_vector public.vector(1024),
    now text,
    decisions jsonb,
    status text DEFAULT 'active'::text NOT NULL,
    first_seen_at timestamp with time zone,
    last_evidence_at timestamp with time zone,
    activity_count integer DEFAULT 0 NOT NULL,
    visibility text DEFAULT 'private'::text NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: user_memories_edges; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_memories_edges (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    source_memory_id character varying(255) NOT NULL,
    target_memory_id character varying(255) NOT NULL,
    user_id text,
    workspace_id text,
    metadata jsonb,
    relation text NOT NULL,
    evidence_count integer DEFAULT 1 NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: user_memories_entities; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_memories_entities (
    id character varying(255) NOT NULL,
    parent_entity_id character varying(255),
    user_id text,
    workspace_id text,
    agent_id text,
    project_id text,
    user_memory_id character varying(255),
    metadata jsonb,
    name text NOT NULL,
    type text DEFAULT 'other'::text NOT NULL,
    relationship text,
    role text,
    description text,
    description_vector public.vector(1024),
    is_self boolean DEFAULT false NOT NULL,
    visibility text DEFAULT 'private'::text NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: user_memories_entity_names; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_memories_entity_names (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    entity_id character varying(255) NOT NULL,
    user_id text,
    workspace_id text,
    metadata jsonb,
    name text NOT NULL,
    normalized text NOT NULL,
    kind text DEFAULT 'alias'::text NOT NULL,
    source_memory_id character varying(255),
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: user_memories_experiences; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_memories_experiences (
    id character varying(255) NOT NULL,
    user_memory_id character varying(255),
    type character varying(255),
    situation text,
    situation_vector public.vector(1024),
    reasoning text,
    possible_outcome text,
    action text,
    action_vector public.vector(1024),
    key_learning text,
    key_learning_vector public.vector(1024),
    metadata jsonb,
    score_confidence real DEFAULT 0,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    user_id text,
    tags text[],
    captured_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: user_memories_identities; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_memories_identities (
    description text,
    description_vector public.vector(1024),
    id character varying(255) NOT NULL,
    relationship character varying(255),
    role text,
    type character varying(255),
    user_memory_id character varying(255),
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    user_id text,
    metadata jsonb,
    tags text[],
    episodic_date timestamp with time zone,
    captured_at timestamp with time zone DEFAULT now() NOT NULL,
    entity_id character varying(255)
);


--
-- Name: user_memories_operations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_memories_operations (
    id character varying(255) NOT NULL,
    user_id text,
    workspace_id text,
    metadata jsonb,
    op text NOT NULL,
    actor text NOT NULL,
    targets jsonb NOT NULL,
    before jsonb,
    after jsonb,
    confidence real,
    reason text,
    gate text NOT NULL,
    state text NOT NULL,
    resolved_at timestamp with time zone,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: user_memories_preferences; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_memories_preferences (
    id character varying(255) NOT NULL,
    user_memory_id character varying(255),
    conclusion_directives text,
    conclusion_directives_vector public.vector(1024),
    type character varying(255),
    suggestions text,
    score_priority numeric DEFAULT 0,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    user_id text,
    metadata jsonb,
    tags text[],
    captured_at timestamp with time zone DEFAULT now() NOT NULL,
    holder_entity_id character varying(255),
    applies_to_entity_id character varying(255),
    scope text,
    evidence_source text,
    evidence_count integer DEFAULT 1 NOT NULL,
    last_evidence_at timestamp with time zone
);


--
-- Name: user_memory_persona_document_histories; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_memory_persona_document_histories (
    id character varying(255) NOT NULL,
    user_id text,
    persona_id character varying(255),
    profile character varying(255) DEFAULT 'default'::character varying NOT NULL,
    snapshot_persona text,
    snapshot_tagline text,
    reasoning text,
    diff_persona text,
    diff_tagline text,
    snapshot text,
    summary text,
    edited_by character varying(255) DEFAULT 'agent'::character varying,
    memory_ids jsonb,
    source_ids jsonb,
    metadata jsonb,
    previous_version integer,
    next_version integer,
    captured_at timestamp with time zone DEFAULT now() NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: user_memory_persona_documents; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_memory_persona_documents (
    id character varying(255) NOT NULL,
    user_id text,
    profile character varying(255) DEFAULT 'default'::character varying NOT NULL,
    tagline text,
    persona text,
    memory_ids jsonb,
    source_ids jsonb,
    metadata jsonb,
    version integer DEFAULT 1 NOT NULL,
    captured_at timestamp with time zone DEFAULT now() NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: user_settings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_settings (
    id text NOT NULL,
    tts jsonb,
    key_vaults text,
    general jsonb,
    language_model jsonb,
    system_agent jsonb,
    default_agent jsonb,
    tool jsonb,
    hotkey jsonb,
    image jsonb,
    market jsonb,
    memory jsonb,
    notification jsonb
);


--
-- Name: users; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.users (
    id text NOT NULL,
    username text,
    email text,
    avatar text,
    phone text,
    first_name text,
    last_name text,
    is_onboarded boolean DEFAULT false,
    clerk_created_at timestamp with time zone,
    preference jsonb,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    full_name text,
    email_verified_at timestamp with time zone,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    email_verified boolean DEFAULT false NOT NULL,
    role text,
    banned boolean DEFAULT false,
    ban_reason text,
    ban_expires timestamp with time zone,
    two_factor_enabled boolean DEFAULT false,
    phone_number_verified boolean,
    normalized_email text,
    last_active_at timestamp with time zone DEFAULT now() NOT NULL,
    interests character varying(64)[],
    onboarding jsonb,
    agent_onboarding jsonb
);


--
-- Name: verifications; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.verifications (
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    expires_at timestamp without time zone NOT NULL,
    id text NOT NULL,
    identifier text NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL,
    value text NOT NULL
);


--
-- Name: verify_check_results; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.verify_check_results (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    operation_id text,
    user_id text NOT NULL,
    workspace_id text,
    check_item_id text NOT NULL,
    check_item_title text,
    required boolean DEFAULT true NOT NULL,
    check_item_index integer,
    verifier_type text NOT NULL,
    verifier_config_hash text,
    verifier_operation_id text,
    verifier_tracing_id uuid,
    status text DEFAULT 'pending'::text NOT NULL,
    verdict text,
    confidence numeric(3,2),
    toulmin jsonb,
    suggestion text,
    user_decision text,
    is_false_positive boolean,
    is_false_negative boolean,
    repair_operation_id text,
    started_at timestamp with time zone,
    completed_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    verify_run_id uuid,
    metadata jsonb,
    user_decision_detail jsonb,
    source_criterion_id uuid
);


--
-- Name: verify_criteria; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.verify_criteria (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text NOT NULL,
    title text NOT NULL,
    description text,
    required boolean DEFAULT true NOT NULL,
    verifier_type text NOT NULL,
    verifier_config jsonb DEFAULT '{}'::jsonb,
    on_fail text DEFAULT 'manual'::text NOT NULL,
    document_id character varying(255),
    workspace_id text,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    definition jsonb,
    tags text[] DEFAULT '{}'::text[] NOT NULL,
    archived_at timestamp with time zone
);


--
-- Name: verify_evidence; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.verify_evidence (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    description text,
    check_result_id uuid NOT NULL,
    type text NOT NULL,
    content text,
    file_id text,
    captured_by text,
    captured_at timestamp with time zone,
    user_id text NOT NULL,
    workspace_id text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    metadata jsonb,
    document_id text
);


--
-- Name: verify_reports; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.verify_reports (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    operation_id text,
    user_id text NOT NULL,
    workspace_id text,
    verdict text,
    overall_confidence numeric(3,2),
    total_checks integer,
    passed_checks integer,
    failed_checks integer,
    uncertain_checks integer,
    summary text,
    content text,
    reviewed_by_user boolean DEFAULT false,
    generated_by text DEFAULT 'system'::text,
    generated_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    verify_run_id uuid
);


--
-- Name: verify_review_predictions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.verify_review_predictions (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    check_result_id uuid NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    provider text NOT NULL,
    model text NOT NULL,
    prompt_version text NOT NULL,
    status text NOT NULL,
    action text,
    status_reason text,
    confidence numeric(3,2),
    comment text,
    rationale text,
    annotations jsonb,
    adjudication text,
    adjudication_edit text,
    adjudicated_at timestamp with time zone,
    latency_ms integer,
    prompt_tokens integer,
    completion_tokens integer,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT verify_review_predictions_action_matches_status CHECK (((status = 'judged'::text) = (action IS NOT NULL)))
);


--
-- Name: verify_rubric_criteria; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.verify_rubric_criteria (
    rubric_id uuid NOT NULL,
    criterion_id uuid NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    sort_order integer,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: verify_rubrics; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.verify_rubrics (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text NOT NULL,
    title text NOT NULL,
    description text,
    config jsonb DEFAULT '{}'::jsonb,
    workspace_id text,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: verify_runs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.verify_runs (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    operation_id text,
    source text DEFAULT 'agent'::text NOT NULL,
    title text,
    goal text,
    plan jsonb,
    plan_confirmed_at timestamp with time zone,
    status text,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    scenario text,
    context jsonb,
    metadata jsonb,
    acceptance_id uuid,
    round_index integer,
    user_decision text,
    decision_detail jsonb,
    visibility text DEFAULT 'public'::text NOT NULL,
    flow_snapshots jsonb,
    CONSTRAINT verify_runs_acceptance_requires_round CHECK (((acceptance_id IS NULL) OR (round_index IS NOT NULL)))
);


--
-- Name: widget_runs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.widget_runs (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    widget_id uuid NOT NULL,
    version_id uuid NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    trigger text NOT NULL,
    status text DEFAULT 'running'::text NOT NULL,
    started_at timestamp with time zone DEFAULT now() NOT NULL,
    finished_at timestamp with time zone,
    duration_ms integer,
    exit_code integer,
    output jsonb,
    stdout text,
    stderr text,
    error jsonb,
    sandbox_id text,
    operation_id text,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: widget_versions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.widget_versions (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    widget_id uuid NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    version integer NOT NULL,
    runtime text NOT NULL,
    script text NOT NULL,
    content_hash text NOT NULL,
    manifest jsonb,
    output_type text NOT NULL,
    view jsonb,
    status text DEFAULT 'draft'::text NOT NULL,
    change_note text,
    published_at timestamp with time zone,
    published_by_user_id text,
    source_type text NOT NULL,
    source_agent_id text,
    source_topic_id text,
    source_message_id text,
    source_operation_id text,
    parent_version_id uuid,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: widgets; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.widgets (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id text NOT NULL,
    workspace_id text,
    project_id text,
    agent_id text,
    title text NOT NULL,
    description text,
    published_version_id uuid,
    draft_version_id uuid,
    schedule_pattern text,
    schedule_timezone text,
    next_run_at timestamp with time zone,
    last_run_id uuid,
    last_run_at timestamp with time zone,
    last_run_status text,
    last_run_error jsonb,
    consecutive_failures integer DEFAULT 0 NOT NULL,
    latest_output jsonb,
    latest_output_at timestamp with time zone,
    metric_id text,
    metadata jsonb,
    visibility text DEFAULT 'public'::text NOT NULL,
    deleted_at timestamp with time zone,
    is_deleted boolean,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: work_versions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.work_versions (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    work_id text NOT NULL,
    version integer NOT NULL,
    title text,
    description text,
    content text,
    identifier text,
    status text,
    url text,
    change_type text NOT NULL,
    tool_name text NOT NULL,
    tool_identifier text NOT NULL,
    topic_id text,
    thread_id text,
    message_id text,
    root_operation_id text,
    tool_call_id text,
    agent_id text,
    metadata jsonb,
    cumulative_cost numeric(20,6),
    cumulative_usage jsonb,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: works; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.works (
    id text NOT NULL,
    type text NOT NULL,
    current_version_id uuid,
    resource_type text NOT NULL,
    resource_id text,
    title text,
    description text,
    identifier text,
    status text,
    url text,
    tool_name text NOT NULL,
    tool_identifier text NOT NULL,
    origin_topic_id text,
    origin_thread_id text,
    origin_agent_id text,
    user_id text NOT NULL,
    workspace_id text,
    visibility text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    is_deleted boolean,
    metadata jsonb
);


--
-- Name: workspace_audit_logs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.workspace_audit_logs (
    id text NOT NULL,
    workspace_id text NOT NULL,
    user_id text,
    action text NOT NULL,
    resource_type text,
    resource_id text,
    metadata jsonb DEFAULT '{}'::jsonb,
    ip_address text,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: workspace_invitations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.workspace_invitations (
    id text NOT NULL,
    workspace_id text NOT NULL,
    inviter_id text NOT NULL,
    email text,
    role text DEFAULT 'member'::text NOT NULL,
    token text NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    expires_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    reusable boolean DEFAULT false NOT NULL,
    CONSTRAINT workspace_invitations_expiry_required CHECK ((reusable OR (expires_at IS NOT NULL)))
);


--
-- Name: workspace_members; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.workspace_members (
    workspace_id text NOT NULL,
    user_id text NOT NULL,
    role text DEFAULT 'member'::text NOT NULL,
    joined_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    title text,
    responsibilities text,
    config jsonb DEFAULT '{}'::jsonb NOT NULL
);


--
-- Name: workspace_team_members; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.workspace_team_members (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    team_id text NOT NULL,
    workspace_id text NOT NULL,
    user_id text NOT NULL,
    role text DEFAULT 'member'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: workspace_teams; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.workspace_teams (
    id text NOT NULL,
    workspace_id text NOT NULL,
    name character varying(255) NOT NULL,
    identifier character varying(16) NOT NULL,
    description character varying(1000),
    avatar text,
    created_by text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: workspace_user_settings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.workspace_user_settings (
    workspace_id text NOT NULL,
    user_id text NOT NULL,
    preference jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    id uuid DEFAULT gen_random_uuid() NOT NULL
);


--
-- Name: workspaces; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.workspaces (
    id text NOT NULL,
    slug character varying(100) NOT NULL,
    name character varying(255) NOT NULL,
    description character varying(1000),
    avatar text,
    primary_owner_id text NOT NULL,
    settings jsonb DEFAULT '{}'::jsonb,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    frozen boolean DEFAULT false,
    frozen_reason text,
    frozen_at timestamp with time zone
);


--
-- Name: user_personality_profile_histories user_personality_profile_histories_pkey; Type: CONSTRAINT; Schema: hardy; Owner: -
--

ALTER TABLE ONLY hardy.user_personality_profile_histories
    ADD CONSTRAINT user_personality_profile_histories_pkey PRIMARY KEY (id);


--
-- Name: user_personality_profiles user_personality_profiles_pkey; Type: CONSTRAINT; Schema: hardy; Owner: -
--

ALTER TABLE ONLY hardy.user_personality_profiles
    ADD CONSTRAINT user_personality_profiles_pkey PRIMARY KEY (id);


--
-- Name: acceptance_comments acceptance_comments_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptance_comments
    ADD CONSTRAINT acceptance_comments_pkey PRIMARY KEY (id);


--
-- Name: acceptance_flow_edges acceptance_flow_edges_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptance_flow_edges
    ADD CONSTRAINT acceptance_flow_edges_pkey PRIMARY KEY (id);


--
-- Name: acceptance_flow_nodes acceptance_flow_nodes_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptance_flow_nodes
    ADD CONSTRAINT acceptance_flow_nodes_pkey PRIMARY KEY (id);


--
-- Name: acceptance_flows acceptance_flows_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptance_flows
    ADD CONSTRAINT acceptance_flows_pkey PRIMARY KEY (id);


--
-- Name: acceptance_review_marks acceptance_review_marks_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptance_review_marks
    ADD CONSTRAINT acceptance_review_marks_pkey PRIMARY KEY (id);


--
-- Name: acceptance_reviews acceptance_reviews_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptance_reviews
    ADD CONSTRAINT acceptance_reviews_pkey PRIMARY KEY (id);


--
-- Name: acceptances acceptances_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptances
    ADD CONSTRAINT acceptances_pkey PRIMARY KEY (id);


--
-- Name: accounts accounts_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.accounts
    ADD CONSTRAINT accounts_pkey PRIMARY KEY (id);


--
-- Name: agent_account_bindings agent_account_bindings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_account_bindings
    ADD CONSTRAINT agent_account_bindings_pkey PRIMARY KEY (id);


--
-- Name: agent_account_pool_members agent_account_pool_members_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_account_pool_members
    ADD CONSTRAINT agent_account_pool_members_pkey PRIMARY KEY (id);


--
-- Name: agent_account_pools agent_account_pools_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_account_pools
    ADD CONSTRAINT agent_account_pools_pkey PRIMARY KEY (id);


--
-- Name: agent_accounts agent_accounts_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_accounts
    ADD CONSTRAINT agent_accounts_pkey PRIMARY KEY (id);


--
-- Name: agent_bot_providers agent_bot_providers_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_bot_providers
    ADD CONSTRAINT agent_bot_providers_pkey PRIMARY KEY (id);


--
-- Name: agent_cron_jobs agent_cron_jobs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_cron_jobs
    ADD CONSTRAINT agent_cron_jobs_pkey PRIMARY KEY (id);


--
-- Name: agent_deliveries agent_deliveries_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_deliveries
    ADD CONSTRAINT agent_deliveries_pkey PRIMARY KEY (id);


--
-- Name: agent_delivery_works agent_delivery_works_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_delivery_works
    ADD CONSTRAINT agent_delivery_works_pkey PRIMARY KEY (id);


--
-- Name: agent_device_account_bindings agent_device_account_bindings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_device_account_bindings
    ADD CONSTRAINT agent_device_account_bindings_pkey PRIMARY KEY (id);


--
-- Name: agent_documents agent_documents_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_documents
    ADD CONSTRAINT agent_documents_pkey PRIMARY KEY (id);


--
-- Name: agent_eval_benchmarks agent_eval_benchmarks_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_benchmarks
    ADD CONSTRAINT agent_eval_benchmarks_pkey PRIMARY KEY (id);


--
-- Name: agent_eval_datasets agent_eval_datasets_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_datasets
    ADD CONSTRAINT agent_eval_datasets_pkey PRIMARY KEY (id);


--
-- Name: agent_eval_environments agent_eval_environments_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_environments
    ADD CONSTRAINT agent_eval_environments_pkey PRIMARY KEY (id);


--
-- Name: agent_eval_experiment_benchmarks agent_eval_experiment_benchmarks_experiment_id_benchmark_id_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_experiment_benchmarks
    ADD CONSTRAINT agent_eval_experiment_benchmarks_experiment_id_benchmark_id_pk PRIMARY KEY (experiment_id, benchmark_id);


--
-- Name: agent_eval_experiments agent_eval_experiments_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_experiments
    ADD CONSTRAINT agent_eval_experiments_pkey PRIMARY KEY (id);


--
-- Name: agent_eval_memories agent_eval_memories_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_memories
    ADD CONSTRAINT agent_eval_memories_pkey PRIMARY KEY (id);


--
-- Name: agent_eval_run_topics agent_eval_run_topics_run_id_topic_id_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_run_topics
    ADD CONSTRAINT agent_eval_run_topics_run_id_topic_id_pk PRIMARY KEY (run_id, topic_id);


--
-- Name: agent_eval_runs agent_eval_runs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_runs
    ADD CONSTRAINT agent_eval_runs_pkey PRIMARY KEY (id);


--
-- Name: agent_eval_test_cases agent_eval_test_cases_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_test_cases
    ADD CONSTRAINT agent_eval_test_cases_pkey PRIMARY KEY (id);


--
-- Name: agent_history_job_agents agent_history_job_agents_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_history_job_agents
    ADD CONSTRAINT agent_history_job_agents_pkey PRIMARY KEY (id);


--
-- Name: agent_history_job_groups agent_history_job_groups_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_history_job_groups
    ADD CONSTRAINT agent_history_job_groups_pkey PRIMARY KEY (id);


--
-- Name: agent_history_job_topics agent_history_job_topics_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_history_job_topics
    ADD CONSTRAINT agent_history_job_topics_pkey PRIMARY KEY (id);


--
-- Name: agent_history_jobs agent_history_jobs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_history_jobs
    ADD CONSTRAINT agent_history_jobs_pkey PRIMARY KEY (id);


--
-- Name: agent_inbox_messages agent_inbox_messages_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_inbox_messages
    ADD CONSTRAINT agent_inbox_messages_pkey PRIMARY KEY (id);


--
-- Name: agent_intervention_resolutions agent_intervention_resolutions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_intervention_resolutions
    ADD CONSTRAINT agent_intervention_resolutions_pkey PRIMARY KEY (id);


--
-- Name: agent_interventions agent_interventions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_interventions
    ADD CONSTRAINT agent_interventions_pkey PRIMARY KEY (id);


--
-- Name: agent_label_assignments agent_label_assignments_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_label_assignments
    ADD CONSTRAINT agent_label_assignments_pkey PRIMARY KEY (id);


--
-- Name: agent_labels agent_labels_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_labels
    ADD CONSTRAINT agent_labels_pkey PRIMARY KEY (id);


--
-- Name: agent_mails agent_mails_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_mails
    ADD CONSTRAINT agent_mails_pkey PRIMARY KEY (id);


--
-- Name: agent_operations agent_operations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_operations
    ADD CONSTRAINT agent_operations_pkey PRIMARY KEY (id);


--
-- Name: agent_provider_account_logins agent_provider_account_logins_account_device_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_provider_account_logins
    ADD CONSTRAINT agent_provider_account_logins_account_device_unique UNIQUE (account_id, device_id);


--
-- Name: agent_provider_account_logins agent_provider_account_logins_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_provider_account_logins
    ADD CONSTRAINT agent_provider_account_logins_pkey PRIMARY KEY (id);


--
-- Name: agent_provider_accounts agent_provider_accounts_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_provider_accounts
    ADD CONSTRAINT agent_provider_accounts_pkey PRIMARY KEY (id);


--
-- Name: agent_quota_calibrations agent_quota_calibrations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_quota_calibrations
    ADD CONSTRAINT agent_quota_calibrations_pkey PRIMARY KEY (id);


--
-- Name: agent_quota_snapshots agent_quota_snapshots_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_quota_snapshots
    ADD CONSTRAINT agent_quota_snapshots_pkey PRIMARY KEY (id);


--
-- Name: agent_quota_usage_ledger agent_quota_usage_ledger_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_quota_usage_ledger
    ADD CONSTRAINT agent_quota_usage_ledger_pkey PRIMARY KEY (id);


--
-- Name: agent_quota_windows agent_quota_windows_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_quota_windows
    ADD CONSTRAINT agent_quota_windows_pkey PRIMARY KEY (id);


--
-- Name: agent_share_grants agent_share_grants_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_share_grants
    ADD CONSTRAINT agent_share_grants_pkey PRIMARY KEY (id);


--
-- Name: agent_shares agent_shares_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_shares
    ADD CONSTRAINT agent_shares_pkey PRIMARY KEY (id);


--
-- Name: agent_skill_bindings agent_skill_bindings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_skill_bindings
    ADD CONSTRAINT agent_skill_bindings_pkey PRIMARY KEY (id);


--
-- Name: agent_skill_versions agent_skill_versions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_skill_versions
    ADD CONSTRAINT agent_skill_versions_pkey PRIMARY KEY (id);


--
-- Name: agent_skills agent_skills_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_skills
    ADD CONSTRAINT agent_skills_pkey PRIMARY KEY (id);


--
-- Name: agents_files agents_files_file_id_agent_id_user_id_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agents_files
    ADD CONSTRAINT agents_files_file_id_agent_id_user_id_pk PRIMARY KEY (file_id, agent_id, user_id);


--
-- Name: agents_knowledge_bases agents_knowledge_bases_agent_id_knowledge_base_id_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agents_knowledge_bases
    ADD CONSTRAINT agents_knowledge_bases_agent_id_knowledge_base_id_pk PRIMARY KEY (agent_id, knowledge_base_id);


--
-- Name: agents agents_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agents
    ADD CONSTRAINT agents_pkey PRIMARY KEY (id);


--
-- Name: agents_to_sessions agents_to_sessions_agent_id_session_id_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agents_to_sessions
    ADD CONSTRAINT agents_to_sessions_agent_id_session_id_pk PRIMARY KEY (agent_id, session_id);


--
-- Name: ai_models ai_models_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_models
    ADD CONSTRAINT ai_models_pkey PRIMARY KEY (_id);


--
-- Name: ai_providers ai_providers_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_providers
    ADD CONSTRAINT ai_providers_pkey PRIMARY KEY (_id);


--
-- Name: api_keys api_keys_id_nanoid_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.api_keys
    ADD CONSTRAINT api_keys_id_nanoid_unique UNIQUE (id);


--
-- Name: api_keys api_keys_key_hash_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.api_keys
    ADD CONSTRAINT api_keys_key_hash_unique UNIQUE (key_hash);


--
-- Name: api_keys api_keys_key_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.api_keys
    ADD CONSTRAINT api_keys_key_unique UNIQUE (key);


--
-- Name: api_keys api_keys_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.api_keys
    ADD CONSTRAINT api_keys_pkey PRIMARY KEY (id);


--
-- Name: artboard_boards artboard_boards_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_boards
    ADD CONSTRAINT artboard_boards_pkey PRIMARY KEY (id);


--
-- Name: artboard_comments artboard_comments_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_comments
    ADD CONSTRAINT artboard_comments_pkey PRIMARY KEY (id);


--
-- Name: artboard_edges artboard_edges_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_edges
    ADD CONSTRAINT artboard_edges_pkey PRIMARY KEY (id);


--
-- Name: artboard_groups artboard_groups_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_groups
    ADD CONSTRAINT artboard_groups_pkey PRIMARY KEY (id);


--
-- Name: artboard_pages artboard_pages_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_pages
    ADD CONSTRAINT artboard_pages_pkey PRIMARY KEY (id);


--
-- Name: artboard_rounds artboard_rounds_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_rounds
    ADD CONSTRAINT artboard_rounds_pkey PRIMARY KEY (id);


--
-- Name: artboards artboards_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboards
    ADD CONSTRAINT artboards_pkey PRIMARY KEY (id);


--
-- Name: async_tasks async_tasks_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.async_tasks
    ADD CONSTRAINT async_tasks_pkey PRIMARY KEY (id);


--
-- Name: auth_sessions auth_sessions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.auth_sessions
    ADD CONSTRAINT auth_sessions_pkey PRIMARY KEY (id);


--
-- Name: auth_sessions auth_sessions_token_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.auth_sessions
    ADD CONSTRAINT auth_sessions_token_unique UNIQUE (token);


--
-- Name: briefs briefs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.briefs
    ADD CONSTRAINT briefs_pkey PRIMARY KEY (id);


--
-- Name: channel_agent_grants channel_agent_grants_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_agent_grants
    ADD CONSTRAINT channel_agent_grants_pkey PRIMARY KEY (id);


--
-- Name: channel_audit channel_audit_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_audit
    ADD CONSTRAINT channel_audit_pkey PRIMARY KEY (id);


--
-- Name: channel_credential_grants channel_credential_grants_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_credential_grants
    ADD CONSTRAINT channel_credential_grants_pkey PRIMARY KEY (id);


--
-- Name: channel_jobs channel_jobs_operation_id_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_jobs
    ADD CONSTRAINT channel_jobs_operation_id_unique UNIQUE (operation_id);


--
-- Name: channel_jobs channel_jobs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_jobs
    ADD CONSTRAINT channel_jobs_pkey PRIMARY KEY (id);


--
-- Name: channel_jobs channel_jobs_scope_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_jobs
    ADD CONSTRAINT channel_jobs_scope_unique UNIQUE (channel_id, id);


--
-- Name: channel_member_grants channel_member_grants_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_member_grants
    ADD CONSTRAINT channel_member_grants_pkey PRIMARY KEY (id);


--
-- Name: channel_members channel_members_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_members
    ADD CONSTRAINT channel_members_pkey PRIMARY KEY (id);


--
-- Name: channel_members channel_members_scope_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_members
    ADD CONSTRAINT channel_members_scope_unique UNIQUE (channel_id, id);


--
-- Name: channel_message_favorites channel_message_favorites_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_message_favorites
    ADD CONSTRAINT channel_message_favorites_pkey PRIMARY KEY (id);


--
-- Name: channel_message_files channel_message_files_message_file_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_message_files
    ADD CONSTRAINT channel_message_files_message_file_unique UNIQUE (message_id, file_id);


--
-- Name: channel_message_files channel_message_files_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_message_files
    ADD CONSTRAINT channel_message_files_pkey PRIMARY KEY (id);


--
-- Name: channel_message_pins channel_message_pins_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_message_pins
    ADD CONSTRAINT channel_message_pins_pkey PRIMARY KEY (id);


--
-- Name: channel_message_reactions channel_message_reactions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_message_reactions
    ADD CONSTRAINT channel_message_reactions_pkey PRIMARY KEY (id);


--
-- Name: channel_messages channel_messages_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_messages
    ADD CONSTRAINT channel_messages_pkey PRIMARY KEY (id);


--
-- Name: channel_messages channel_messages_scope_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_messages
    ADD CONSTRAINT channel_messages_scope_unique UNIQUE (channel_id, id);


--
-- Name: channel_sections channel_sections_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_sections
    ADD CONSTRAINT channel_sections_pkey PRIMARY KEY (id);


--
-- Name: channel_threads channel_threads_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_threads
    ADD CONSTRAINT channel_threads_pkey PRIMARY KEY (id);


--
-- Name: channel_threads channel_threads_scope_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_threads
    ADD CONSTRAINT channel_threads_scope_unique UNIQUE (channel_id, id);


--
-- Name: channels channels_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channels
    ADD CONSTRAINT channels_pkey PRIMARY KEY (id);


--
-- Name: chat_groups_agents chat_groups_agents_chat_group_id_agent_id_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.chat_groups_agents
    ADD CONSTRAINT chat_groups_agents_chat_group_id_agent_id_pk PRIMARY KEY (chat_group_id, agent_id);


--
-- Name: chat_groups chat_groups_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.chat_groups
    ADD CONSTRAINT chat_groups_pkey PRIMARY KEY (id);


--
-- Name: chunks chunks_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.chunks
    ADD CONSTRAINT chunks_pkey PRIMARY KEY (id);


--
-- Name: custom_emojis custom_emojis_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.custom_emojis
    ADD CONSTRAINT custom_emojis_pkey PRIMARY KEY (id);


--
-- Name: dashboard_items dashboard_items_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.dashboard_items
    ADD CONSTRAINT dashboard_items_pkey PRIMARY KEY (id);


--
-- Name: dashboards dashboards_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.dashboards
    ADD CONSTRAINT dashboards_pkey PRIMARY KEY (id);


--
-- Name: device_exec_grants device_exec_grants_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.device_exec_grants
    ADD CONSTRAINT device_exec_grants_pkey PRIMARY KEY (id);


--
-- Name: devices devices_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.devices
    ADD CONSTRAINT devices_pkey PRIMARY KEY (id);


--
-- Name: document_chunks document_chunks_document_id_chunk_id_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.document_chunks
    ADD CONSTRAINT document_chunks_document_id_chunk_id_pk PRIMARY KEY (document_id, chunk_id);


--
-- Name: document_comment_mentions document_comment_mentions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.document_comment_mentions
    ADD CONSTRAINT document_comment_mentions_pkey PRIMARY KEY (id);


--
-- Name: document_comments document_comments_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.document_comments
    ADD CONSTRAINT document_comments_pkey PRIMARY KEY (id);


--
-- Name: document_histories document_histories_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.document_histories
    ADD CONSTRAINT document_histories_pkey PRIMARY KEY (id);


--
-- Name: document_likes document_likes_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.document_likes
    ADD CONSTRAINT document_likes_pkey PRIMARY KEY (id);


--
-- Name: document_shares document_shares_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.document_shares
    ADD CONSTRAINT document_shares_pkey PRIMARY KEY (id);


--
-- Name: documents documents_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.documents
    ADD CONSTRAINT documents_pkey PRIMARY KEY (id);


--
-- Name: embeddings embeddings_chunk_id_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.embeddings
    ADD CONSTRAINT embeddings_chunk_id_unique UNIQUE (chunk_id);


--
-- Name: embeddings embeddings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.embeddings
    ADD CONSTRAINT embeddings_pkey PRIMARY KEY (id);


--
-- Name: emoji_packs emoji_packs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.emoji_packs
    ADD CONSTRAINT emoji_packs_pkey PRIMARY KEY (id);


--
-- Name: environment_instances environment_instances_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.environment_instances
    ADD CONSTRAINT environment_instances_pkey PRIMARY KEY (id);


--
-- Name: environments environments_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.environments
    ADD CONSTRAINT environments_pkey PRIMARY KEY (id);


--
-- Name: expertise_bindings expertise_bindings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_bindings
    ADD CONSTRAINT expertise_bindings_pkey PRIMARY KEY (id);


--
-- Name: expertise_domain_snapshots expertise_domain_snapshots_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_domain_snapshots
    ADD CONSTRAINT expertise_domain_snapshots_pkey PRIMARY KEY (id);


--
-- Name: expertise_domains expertise_domains_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_domains
    ADD CONSTRAINT expertise_domains_pkey PRIMARY KEY (id);


--
-- Name: expertise_hits expertise_hits_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_hits
    ADD CONSTRAINT expertise_hits_pkey PRIMARY KEY (id);


--
-- Name: expertise_insights expertise_insights_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_insights
    ADD CONSTRAINT expertise_insights_pkey PRIMARY KEY (id);


--
-- Name: expertise_lesson_revisions expertise_lesson_revisions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_lesson_revisions
    ADD CONSTRAINT expertise_lesson_revisions_pkey PRIMARY KEY (id);


--
-- Name: expertise_lessons expertise_lessons_id_domain_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_lessons
    ADD CONSTRAINT expertise_lessons_id_domain_unique UNIQUE (id, domain_id);


--
-- Name: expertise_lessons expertise_lessons_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_lessons
    ADD CONSTRAINT expertise_lessons_pkey PRIMARY KEY (id);


--
-- Name: expertise_runs expertise_runs_id_domain_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_runs
    ADD CONSTRAINT expertise_runs_id_domain_unique UNIQUE (id, domain_id);


--
-- Name: expertise_runs expertise_runs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_runs
    ADD CONSTRAINT expertise_runs_pkey PRIMARY KEY (id);


--
-- Name: file_chunks file_chunks_file_id_chunk_id_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.file_chunks
    ADD CONSTRAINT file_chunks_file_id_chunk_id_pk PRIMARY KEY (file_id, chunk_id);


--
-- Name: file_shares file_shares_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.file_shares
    ADD CONSTRAINT file_shares_pkey PRIMARY KEY (id);


--
-- Name: file_uploads file_uploads_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.file_uploads
    ADD CONSTRAINT file_uploads_pkey PRIMARY KEY (id);


--
-- Name: files files_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.files
    ADD CONSTRAINT files_pkey PRIMARY KEY (id);


--
-- Name: messages_files files_to_messages_file_id_message_id_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.messages_files
    ADD CONSTRAINT files_to_messages_file_id_message_id_pk PRIMARY KEY (file_id, message_id);


--
-- Name: files_to_sessions files_to_sessions_file_id_session_id_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.files_to_sessions
    ADD CONSTRAINT files_to_sessions_file_id_session_id_pk PRIMARY KEY (file_id, session_id);


--
-- Name: fts_search_sync_capture_version fts_search_sync_capture_version_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.fts_search_sync_capture_version
    ADD CONSTRAINT fts_search_sync_capture_version_pkey PRIMARY KEY (id);


--
-- Name: fts_search_sync_outbox fts_search_sync_outbox_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.fts_search_sync_outbox
    ADD CONSTRAINT fts_search_sync_outbox_pkey PRIMARY KEY (id);


--
-- Name: generation_batches generation_batches_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.generation_batches
    ADD CONSTRAINT generation_batches_pkey PRIMARY KEY (id);


--
-- Name: generation_topics generation_topics_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.generation_topics
    ADD CONSTRAINT generation_topics_pkey PRIMARY KEY (id);


--
-- Name: generations generations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.generations
    ADD CONSTRAINT generations_pkey PRIMARY KEY (id);


--
-- Name: global_files global_files_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.global_files
    ADD CONSTRAINT global_files_pkey PRIMARY KEY (hash_id);


--
-- Name: goal_edges goal_edges_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_edges
    ADD CONSTRAINT goal_edges_pkey PRIMARY KEY (id);


--
-- Name: goal_events goal_events_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_events
    ADD CONSTRAINT goal_events_pkey PRIMARY KEY (id);


--
-- Name: goal_node_decisions goal_node_decisions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_node_decisions
    ADD CONSTRAINT goal_node_decisions_pkey PRIMARY KEY (id);


--
-- Name: goal_node_work_versions goal_node_work_versions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_node_work_versions
    ADD CONSTRAINT goal_node_work_versions_pkey PRIMARY KEY (id);


--
-- Name: goal_nodes goal_nodes_goal_id_id_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_nodes
    ADD CONSTRAINT goal_nodes_goal_id_id_unique UNIQUE (goal_id, id);


--
-- Name: goal_nodes goal_nodes_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_nodes
    ADD CONSTRAINT goal_nodes_pkey PRIMARY KEY (id);


--
-- Name: goal_shares goal_shares_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_shares
    ADD CONSTRAINT goal_shares_pkey PRIMARY KEY (id);


--
-- Name: goal_subscriptions goal_subscriptions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_subscriptions
    ADD CONSTRAINT goal_subscriptions_pkey PRIMARY KEY (id);


--
-- Name: goal_traces goal_traces_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_traces
    ADD CONSTRAINT goal_traces_pkey PRIMARY KEY (goal_id);


--
-- Name: goals goals_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goals
    ADD CONSTRAINT goals_pkey PRIMARY KEY (id);


--
-- Name: inbound_webhooks inbound_webhooks_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.inbound_webhooks
    ADD CONSTRAINT inbound_webhooks_pkey PRIMARY KEY (id);


--
-- Name: knowledge_base_files knowledge_base_files_knowledge_base_id_file_id_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.knowledge_base_files
    ADD CONSTRAINT knowledge_base_files_knowledge_base_id_file_id_pk PRIMARY KEY (knowledge_base_id, file_id);


--
-- Name: knowledge_bases knowledge_bases_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.knowledge_bases
    ADD CONSTRAINT knowledge_bases_pkey PRIMARY KEY (id);


--
-- Name: linear_connections linear_connections_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.linear_connections
    ADD CONSTRAINT linear_connections_pkey PRIMARY KEY (id);


--
-- Name: linear_sync_rules linear_sync_rules_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.linear_sync_rules
    ADD CONSTRAINT linear_sync_rules_pkey PRIMARY KEY (id);


--
-- Name: live_surface_runs live_surface_runs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.live_surface_runs
    ADD CONSTRAINT live_surface_runs_pkey PRIMARY KEY (id);


--
-- Name: live_surfaces live_surfaces_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.live_surfaces
    ADD CONSTRAINT live_surfaces_pkey PRIMARY KEY (id);


--
-- Name: llm_generation_tracing llm_generation_tracing_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.llm_generation_tracing
    ADD CONSTRAINT llm_generation_tracing_pkey PRIMARY KEY (id);


--
-- Name: meeting_minutes meeting_minutes_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.meeting_minutes
    ADD CONSTRAINT meeting_minutes_pkey PRIMARY KEY (id);


--
-- Name: meeting_segments meeting_segments_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.meeting_segments
    ADD CONSTRAINT meeting_segments_pkey PRIMARY KEY (id);


--
-- Name: meeting_speakers meeting_speakers_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.meeting_speakers
    ADD CONSTRAINT meeting_speakers_pkey PRIMARY KEY (id);


--
-- Name: meetings meetings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.meetings
    ADD CONSTRAINT meetings_pkey PRIMARY KEY (id);


--
-- Name: message_chunks message_chunks_chunk_id_message_id_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_chunks
    ADD CONSTRAINT message_chunks_chunk_id_message_id_pk PRIMARY KEY (chunk_id, message_id);


--
-- Name: message_groups message_groups_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_groups
    ADD CONSTRAINT message_groups_pkey PRIMARY KEY (id);


--
-- Name: message_plugins message_plugins_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_plugins
    ADD CONSTRAINT message_plugins_pkey PRIMARY KEY (id);


--
-- Name: message_queries message_queries_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_queries
    ADD CONSTRAINT message_queries_pkey PRIMARY KEY (id);


--
-- Name: message_query_chunks message_query_chunks_chunk_id_id_query_id_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_query_chunks
    ADD CONSTRAINT message_query_chunks_chunk_id_id_query_id_pk PRIMARY KEY (chunk_id, id, query_id);


--
-- Name: message_translates message_translates_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_translates
    ADD CONSTRAINT message_translates_pkey PRIMARY KEY (id);


--
-- Name: message_tts message_tts_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_tts
    ADD CONSTRAINT message_tts_pkey PRIMARY KEY (id);


--
-- Name: messages messages_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.messages
    ADD CONSTRAINT messages_pkey PRIMARY KEY (id);


--
-- Name: messenger_account_links messenger_account_links_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.messenger_account_links
    ADD CONSTRAINT messenger_account_links_pkey PRIMARY KEY (id);


--
-- Name: messenger_installations messenger_installations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.messenger_installations
    ADD CONSTRAINT messenger_installations_pkey PRIMARY KEY (id);


--
-- Name: metric_points metric_points_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.metric_points
    ADD CONSTRAINT metric_points_pkey PRIMARY KEY (id);


--
-- Name: metrics metrics_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.metrics
    ADD CONSTRAINT metrics_pkey PRIMARY KEY (id);


--
-- Name: nextauth_accounts nextauth_accounts_provider_providerAccountId_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.nextauth_accounts
    ADD CONSTRAINT "nextauth_accounts_provider_providerAccountId_pk" PRIMARY KEY (provider, "providerAccountId");


--
-- Name: nextauth_authenticators nextauth_authenticators_credentialID_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.nextauth_authenticators
    ADD CONSTRAINT "nextauth_authenticators_credentialID_unique" UNIQUE ("credentialID");


--
-- Name: nextauth_authenticators nextauth_authenticators_user_id_credentialID_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.nextauth_authenticators
    ADD CONSTRAINT "nextauth_authenticators_user_id_credentialID_pk" PRIMARY KEY (user_id, "credentialID");


--
-- Name: nextauth_sessions nextauth_sessions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.nextauth_sessions
    ADD CONSTRAINT nextauth_sessions_pkey PRIMARY KEY ("sessionToken");


--
-- Name: nextauth_verificationtokens nextauth_verificationtokens_identifier_token_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.nextauth_verificationtokens
    ADD CONSTRAINT nextauth_verificationtokens_identifier_token_pk PRIMARY KEY (identifier, token);


--
-- Name: notification_deliveries notification_deliveries_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.notification_deliveries
    ADD CONSTRAINT notification_deliveries_pkey PRIMARY KEY (id);


--
-- Name: notifications notifications_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.notifications
    ADD CONSTRAINT notifications_pkey PRIMARY KEY (id);


--
-- Name: oauth_handoffs oauth_handoffs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.oauth_handoffs
    ADD CONSTRAINT oauth_handoffs_pkey PRIMARY KEY (id);


--
-- Name: oidc_access_tokens oidc_access_tokens_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.oidc_access_tokens
    ADD CONSTRAINT oidc_access_tokens_pkey PRIMARY KEY (id);


--
-- Name: oidc_authorization_codes oidc_authorization_codes_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.oidc_authorization_codes
    ADD CONSTRAINT oidc_authorization_codes_pkey PRIMARY KEY (id);


--
-- Name: oidc_clients oidc_clients_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.oidc_clients
    ADD CONSTRAINT oidc_clients_pkey PRIMARY KEY (id);


--
-- Name: oidc_consents oidc_consents_user_id_client_id_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.oidc_consents
    ADD CONSTRAINT oidc_consents_user_id_client_id_pk PRIMARY KEY (user_id, client_id);


--
-- Name: oidc_device_codes oidc_device_codes_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.oidc_device_codes
    ADD CONSTRAINT oidc_device_codes_pkey PRIMARY KEY (id);


--
-- Name: oidc_grants oidc_grants_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.oidc_grants
    ADD CONSTRAINT oidc_grants_pkey PRIMARY KEY (id);


--
-- Name: oidc_interactions oidc_interactions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.oidc_interactions
    ADD CONSTRAINT oidc_interactions_pkey PRIMARY KEY (id);


--
-- Name: oidc_refresh_tokens oidc_refresh_tokens_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.oidc_refresh_tokens
    ADD CONSTRAINT oidc_refresh_tokens_pkey PRIMARY KEY (id);


--
-- Name: oidc_sessions oidc_sessions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.oidc_sessions
    ADD CONSTRAINT oidc_sessions_pkey PRIMARY KEY (id);


--
-- Name: passkey passkey_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.passkey
    ADD CONSTRAINT passkey_pkey PRIMARY KEY (id);


--
-- Name: project_agents project_agents_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_agents
    ADD CONSTRAINT project_agents_pkey PRIMARY KEY (id);


--
-- Name: project_chat_groups project_chat_groups_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_chat_groups
    ADD CONSTRAINT project_chat_groups_pkey PRIMARY KEY (id);


--
-- Name: project_completion_reviews project_completion_reviews_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_completion_reviews
    ADD CONSTRAINT project_completion_reviews_pkey PRIMARY KEY (id);


--
-- Name: project_environments project_environments_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_environments
    ADD CONSTRAINT project_environments_pkey PRIMARY KEY (id);


--
-- Name: project_knowledge_bases project_knowledge_bases_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_knowledge_bases
    ADD CONSTRAINT project_knowledge_bases_pkey PRIMARY KEY (id);


--
-- Name: project_members project_members_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_members
    ADD CONSTRAINT project_members_pkey PRIMARY KEY (id);


--
-- Name: project_sites project_sites_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_sites
    ADD CONSTRAINT project_sites_pkey PRIMARY KEY (id);


--
-- Name: project_working_directories project_working_directories_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_working_directories
    ADD CONSTRAINT project_working_directories_pkey PRIMARY KEY (id);


--
-- Name: project_works project_works_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_works
    ADD CONSTRAINT project_works_pkey PRIMARY KEY (id);


--
-- Name: projects projects_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.projects
    ADD CONSTRAINT projects_pkey PRIMARY KEY (id);


--
-- Name: push_live_activities push_live_activities_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.push_live_activities
    ADD CONSTRAINT push_live_activities_pkey PRIMARY KEY (id);


--
-- Name: push_tokens push_tokens_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.push_tokens
    ADD CONSTRAINT push_tokens_pkey PRIMARY KEY (id);


--
-- Name: rag_eval_dataset_records rag_eval_dataset_records_id_nanoid_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rag_eval_dataset_records
    ADD CONSTRAINT rag_eval_dataset_records_id_nanoid_unique UNIQUE (id);


--
-- Name: rag_eval_dataset_records rag_eval_dataset_records_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rag_eval_dataset_records
    ADD CONSTRAINT rag_eval_dataset_records_pkey PRIMARY KEY (id);


--
-- Name: rag_eval_datasets rag_eval_datasets_id_nanoid_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rag_eval_datasets
    ADD CONSTRAINT rag_eval_datasets_id_nanoid_unique UNIQUE (id);


--
-- Name: rag_eval_datasets rag_eval_datasets_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rag_eval_datasets
    ADD CONSTRAINT rag_eval_datasets_pkey PRIMARY KEY (id);


--
-- Name: rag_eval_evaluation_records rag_eval_evaluation_records_id_nanoid_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rag_eval_evaluation_records
    ADD CONSTRAINT rag_eval_evaluation_records_id_nanoid_unique UNIQUE (id);


--
-- Name: rag_eval_evaluation_records rag_eval_evaluation_records_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rag_eval_evaluation_records
    ADD CONSTRAINT rag_eval_evaluation_records_pkey PRIMARY KEY (id);


--
-- Name: rag_eval_evaluations rag_eval_evaluations_id_nanoid_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rag_eval_evaluations
    ADD CONSTRAINT rag_eval_evaluations_id_nanoid_unique UNIQUE (id);


--
-- Name: rag_eval_evaluations rag_eval_evaluations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rag_eval_evaluations
    ADD CONSTRAINT rag_eval_evaluations_pkey PRIMARY KEY (id);


--
-- Name: rbac_permissions rbac_permissions_code_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rbac_permissions
    ADD CONSTRAINT rbac_permissions_code_unique UNIQUE (code);


--
-- Name: rbac_permissions rbac_permissions_id_nanoid_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rbac_permissions
    ADD CONSTRAINT rbac_permissions_id_nanoid_unique UNIQUE (id);


--
-- Name: rbac_permissions rbac_permissions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rbac_permissions
    ADD CONSTRAINT rbac_permissions_pkey PRIMARY KEY (id);


--
-- Name: rbac_role_permissions rbac_role_permissions_role_id_permission_id_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rbac_role_permissions
    ADD CONSTRAINT rbac_role_permissions_role_id_permission_id_pk PRIMARY KEY (role_id, permission_id);


--
-- Name: rbac_roles rbac_roles_id_nanoid_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rbac_roles
    ADD CONSTRAINT rbac_roles_id_nanoid_unique UNIQUE (id);


--
-- Name: rbac_roles rbac_roles_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rbac_roles
    ADD CONSTRAINT rbac_roles_pkey PRIMARY KEY (id);


--
-- Name: rbac_user_roles rbac_user_roles_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rbac_user_roles
    ADD CONSTRAINT rbac_user_roles_pkey PRIMARY KEY (id);


--
-- Name: resource_permissions resource_permissions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.resource_permissions
    ADD CONSTRAINT resource_permissions_pkey PRIMARY KEY (id);


--
-- Name: resource_transfer_requests resource_transfer_requests_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.resource_transfer_requests
    ADD CONSTRAINT resource_transfer_requests_pkey PRIMARY KEY (id);


--
-- Name: scm_change_requests scm_change_requests_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scm_change_requests
    ADD CONSTRAINT scm_change_requests_pkey PRIMARY KEY (id);


--
-- Name: scm_identities scm_identities_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scm_identities
    ADD CONSTRAINT scm_identities_pkey PRIMARY KEY (id);


--
-- Name: scm_installations scm_installations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scm_installations
    ADD CONSTRAINT scm_installations_pkey PRIMARY KEY (id);


--
-- Name: scm_webhook_deliveries scm_webhook_deliveries_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scm_webhook_deliveries
    ADD CONSTRAINT scm_webhook_deliveries_pkey PRIMARY KEY (id);


--
-- Name: session_groups session_groups_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.session_groups
    ADD CONSTRAINT session_groups_pkey PRIMARY KEY (id);


--
-- Name: sessions sessions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sessions
    ADD CONSTRAINT sessions_pkey PRIMARY KEY (id);


--
-- Name: signal_decision_labels signal_decision_labels_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.signal_decision_labels
    ADD CONSTRAINT signal_decision_labels_pkey PRIMARY KEY (id);


--
-- Name: signal_decisions signal_decisions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.signal_decisions
    ADD CONSTRAINT signal_decisions_pkey PRIMARY KEY (id);


--
-- Name: signals signals_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.signals
    ADD CONSTRAINT signals_pkey PRIMARY KEY (id);


--
-- Name: system_bot_providers system_bot_providers_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.system_bot_providers
    ADD CONSTRAINT system_bot_providers_pkey PRIMARY KEY (id);


--
-- Name: task_activities task_activities_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_activities
    ADD CONSTRAINT task_activities_pkey PRIMARY KEY (id);


--
-- Name: task_comments task_comments_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_comments
    ADD CONSTRAINT task_comments_pkey PRIMARY KEY (id);


--
-- Name: task_dependencies task_dependencies_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_dependencies
    ADD CONSTRAINT task_dependencies_pkey PRIMARY KEY (id);


--
-- Name: task_documents task_documents_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_documents
    ADD CONSTRAINT task_documents_pkey PRIMARY KEY (id);


--
-- Name: task_external_links task_external_links_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_external_links
    ADD CONSTRAINT task_external_links_pkey PRIMARY KEY (id);


--
-- Name: task_label_links task_label_links_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_label_links
    ADD CONSTRAINT task_label_links_pkey PRIMARY KEY (id);


--
-- Name: task_labels task_labels_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_labels
    ADD CONSTRAINT task_labels_pkey PRIMARY KEY (id);


--
-- Name: task_topics task_topics_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_topics
    ADD CONSTRAINT task_topics_pkey PRIMARY KEY (id);


--
-- Name: tasks tasks_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.tasks
    ADD CONSTRAINT tasks_pkey PRIMARY KEY (id);


--
-- Name: threads threads_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.threads
    ADD CONSTRAINT threads_pkey PRIMARY KEY (id);


--
-- Name: topic_analyses topic_analyses_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topic_analyses
    ADD CONSTRAINT topic_analyses_pkey PRIMARY KEY (id);


--
-- Name: topic_comment_mentions topic_comment_mentions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topic_comment_mentions
    ADD CONSTRAINT topic_comment_mentions_pkey PRIMARY KEY (id);


--
-- Name: topic_comments topic_comments_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topic_comments
    ADD CONSTRAINT topic_comments_pkey PRIMARY KEY (id);


--
-- Name: topic_documents topic_documents_document_id_topic_id_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topic_documents
    ADD CONSTRAINT topic_documents_document_id_topic_id_pk PRIMARY KEY (document_id, topic_id);


--
-- Name: topic_shares topic_shares_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topic_shares
    ADD CONSTRAINT topic_shares_pkey PRIMARY KEY (id);


--
-- Name: topics topics_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topics
    ADD CONSTRAINT topics_pkey PRIMARY KEY (id);


--
-- Name: trash_items trash_items_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.trash_items
    ADD CONSTRAINT trash_items_pkey PRIMARY KEY (id);


--
-- Name: two_factor two_factor_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.two_factor
    ADD CONSTRAINT two_factor_pkey PRIMARY KEY (id);


--
-- Name: unstructured_chunks unstructured_chunks_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.unstructured_chunks
    ADD CONSTRAINT unstructured_chunks_pkey PRIMARY KEY (id);


--
-- Name: user_connector_tools user_connector_tools_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_connector_tools
    ADD CONSTRAINT user_connector_tools_pkey PRIMARY KEY (id);


--
-- Name: user_connectors user_connectors_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_connectors
    ADD CONSTRAINT user_connectors_pkey PRIMARY KEY (id);


--
-- Name: user_contact_requests user_contact_requests_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_contact_requests
    ADD CONSTRAINT user_contact_requests_pkey PRIMARY KEY (id);


--
-- Name: user_contact_tag_assignments user_contact_tag_assignments_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_contact_tag_assignments
    ADD CONSTRAINT user_contact_tag_assignments_pkey PRIMARY KEY (id);


--
-- Name: user_contact_tags user_contact_tags_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_contact_tags
    ADD CONSTRAINT user_contact_tags_pkey PRIMARY KEY (id);


--
-- Name: user_contacts user_contacts_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_contacts
    ADD CONSTRAINT user_contacts_pkey PRIMARY KEY (id);


--
-- Name: user_emoji_packs user_emoji_packs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_emoji_packs
    ADD CONSTRAINT user_emoji_packs_pkey PRIMARY KEY (id);


--
-- Name: user_favorites user_favorites_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_favorites
    ADD CONSTRAINT user_favorites_pkey PRIMARY KEY (id);


--
-- Name: user_installed_plugins user_installed_plugins_user_id_identifier_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_installed_plugins
    ADD CONSTRAINT user_installed_plugins_user_id_identifier_pk PRIMARY KEY (user_id, identifier);


--
-- Name: user_memories_activities user_memories_activities_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_activities
    ADD CONSTRAINT user_memories_activities_pkey PRIMARY KEY (id);


--
-- Name: user_memories_context_projects user_memories_context_projects_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_context_projects
    ADD CONSTRAINT user_memories_context_projects_pkey PRIMARY KEY (id);


--
-- Name: user_memories_contexts user_memories_contexts_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_contexts
    ADD CONSTRAINT user_memories_contexts_pkey PRIMARY KEY (id);


--
-- Name: user_memories_dossiers user_memories_dossiers_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_dossiers
    ADD CONSTRAINT user_memories_dossiers_pkey PRIMARY KEY (id);


--
-- Name: user_memories_edges user_memories_edges_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_edges
    ADD CONSTRAINT user_memories_edges_pkey PRIMARY KEY (id);


--
-- Name: user_memories_entities user_memories_entities_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_entities
    ADD CONSTRAINT user_memories_entities_pkey PRIMARY KEY (id);


--
-- Name: user_memories_entity_names user_memories_entity_names_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_entity_names
    ADD CONSTRAINT user_memories_entity_names_pkey PRIMARY KEY (id);


--
-- Name: user_memories_experiences user_memories_experiences_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_experiences
    ADD CONSTRAINT user_memories_experiences_pkey PRIMARY KEY (id);


--
-- Name: user_memories_identities user_memories_identities_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_identities
    ADD CONSTRAINT user_memories_identities_pkey PRIMARY KEY (id);


--
-- Name: user_memories_operations user_memories_operations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_operations
    ADD CONSTRAINT user_memories_operations_pkey PRIMARY KEY (id);


--
-- Name: user_memories user_memories_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories
    ADD CONSTRAINT user_memories_pkey PRIMARY KEY (id);


--
-- Name: user_memories_preferences user_memories_preferences_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_preferences
    ADD CONSTRAINT user_memories_preferences_pkey PRIMARY KEY (id);


--
-- Name: user_memory_persona_document_histories user_memory_persona_document_histories_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memory_persona_document_histories
    ADD CONSTRAINT user_memory_persona_document_histories_pkey PRIMARY KEY (id);


--
-- Name: user_memory_persona_documents user_memory_persona_documents_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memory_persona_documents
    ADD CONSTRAINT user_memory_persona_documents_pkey PRIMARY KEY (id);


--
-- Name: user_settings user_settings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_settings
    ADD CONSTRAINT user_settings_pkey PRIMARY KEY (id);


--
-- Name: users users_email_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.users
    ADD CONSTRAINT users_email_unique UNIQUE (email);


--
-- Name: users users_phone_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.users
    ADD CONSTRAINT users_phone_unique UNIQUE (phone);


--
-- Name: users users_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.users
    ADD CONSTRAINT users_pkey PRIMARY KEY (id);


--
-- Name: users users_username_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.users
    ADD CONSTRAINT users_username_unique UNIQUE (username);


--
-- Name: verifications verifications_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verifications
    ADD CONSTRAINT verifications_pkey PRIMARY KEY (id);


--
-- Name: verify_check_results verify_check_results_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_check_results
    ADD CONSTRAINT verify_check_results_pkey PRIMARY KEY (id);


--
-- Name: verify_criteria verify_criteria_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_criteria
    ADD CONSTRAINT verify_criteria_pkey PRIMARY KEY (id);


--
-- Name: verify_evidence verify_evidence_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_evidence
    ADD CONSTRAINT verify_evidence_pkey PRIMARY KEY (id);


--
-- Name: verify_reports verify_reports_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_reports
    ADD CONSTRAINT verify_reports_pkey PRIMARY KEY (id);


--
-- Name: verify_review_predictions verify_review_predictions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_review_predictions
    ADD CONSTRAINT verify_review_predictions_pkey PRIMARY KEY (id);


--
-- Name: verify_rubric_criteria verify_rubric_criteria_rubric_id_criterion_id_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_rubric_criteria
    ADD CONSTRAINT verify_rubric_criteria_rubric_id_criterion_id_pk PRIMARY KEY (rubric_id, criterion_id);


--
-- Name: verify_rubrics verify_rubrics_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_rubrics
    ADD CONSTRAINT verify_rubrics_pkey PRIMARY KEY (id);


--
-- Name: verify_runs verify_runs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_runs
    ADD CONSTRAINT verify_runs_pkey PRIMARY KEY (id);


--
-- Name: widget_runs widget_runs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.widget_runs
    ADD CONSTRAINT widget_runs_pkey PRIMARY KEY (id);


--
-- Name: widget_versions widget_versions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.widget_versions
    ADD CONSTRAINT widget_versions_pkey PRIMARY KEY (id);


--
-- Name: widgets widgets_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.widgets
    ADD CONSTRAINT widgets_pkey PRIMARY KEY (id);


--
-- Name: work_versions work_versions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.work_versions
    ADD CONSTRAINT work_versions_pkey PRIMARY KEY (id);


--
-- Name: works works_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.works
    ADD CONSTRAINT works_pkey PRIMARY KEY (id);


--
-- Name: workspace_audit_logs workspace_audit_logs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workspace_audit_logs
    ADD CONSTRAINT workspace_audit_logs_pkey PRIMARY KEY (id);


--
-- Name: workspace_invitations workspace_invitations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workspace_invitations
    ADD CONSTRAINT workspace_invitations_pkey PRIMARY KEY (id);


--
-- Name: workspace_invitations workspace_invitations_token_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workspace_invitations
    ADD CONSTRAINT workspace_invitations_token_unique UNIQUE (token);


--
-- Name: workspace_members workspace_members_workspace_id_user_id_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workspace_members
    ADD CONSTRAINT workspace_members_workspace_id_user_id_pk PRIMARY KEY (workspace_id, user_id);


--
-- Name: workspace_team_members workspace_team_members_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workspace_team_members
    ADD CONSTRAINT workspace_team_members_pkey PRIMARY KEY (id);


--
-- Name: workspace_teams workspace_teams_id_workspace_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workspace_teams
    ADD CONSTRAINT workspace_teams_id_workspace_unique UNIQUE (id, workspace_id);


--
-- Name: workspace_teams workspace_teams_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workspace_teams
    ADD CONSTRAINT workspace_teams_pkey PRIMARY KEY (id);


--
-- Name: workspace_user_settings workspace_user_settings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workspace_user_settings
    ADD CONSTRAINT workspace_user_settings_pkey PRIMARY KEY (id);


--
-- Name: workspaces workspaces_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workspaces
    ADD CONSTRAINT workspaces_pkey PRIMARY KEY (id);


--
-- Name: user_personality_profile_histories_profile_id_index; Type: INDEX; Schema: hardy; Owner: -
--

CREATE INDEX user_personality_profile_histories_profile_id_index ON hardy.user_personality_profile_histories USING btree (profile_id);


--
-- Name: user_personality_profile_histories_user_id_index; Type: INDEX; Schema: hardy; Owner: -
--

CREATE INDEX user_personality_profile_histories_user_id_index ON hardy.user_personality_profile_histories USING btree (user_id);


--
-- Name: user_personality_profiles_user_id_index; Type: INDEX; Schema: hardy; Owner: -
--

CREATE INDEX user_personality_profiles_user_id_index ON hardy.user_personality_profiles USING btree (user_id);


--
-- Name: user_personality_profiles_user_id_unique; Type: INDEX; Schema: hardy; Owner: -
--

CREATE UNIQUE INDEX user_personality_profiles_user_id_unique ON hardy.user_personality_profiles USING btree (user_id);


--
-- Name: acceptance_comments_acceptance_id_author_user_id_client_id_uniq; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX acceptance_comments_acceptance_id_author_user_id_client_id_uniq ON public.acceptance_comments USING btree (acceptance_id, author_user_id, client_id);


--
-- Name: acceptance_comments_acceptance_id_created_at_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX acceptance_comments_acceptance_id_created_at_id_idx ON public.acceptance_comments USING btree (acceptance_id, created_at, id);


--
-- Name: acceptance_comments_author_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX acceptance_comments_author_agent_id_idx ON public.acceptance_comments USING btree (author_agent_id);


--
-- Name: acceptance_comments_author_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX acceptance_comments_author_user_id_idx ON public.acceptance_comments USING btree (author_user_id);


--
-- Name: acceptance_comments_evidence_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX acceptance_comments_evidence_id_idx ON public.acceptance_comments USING btree (evidence_id);


--
-- Name: acceptance_comments_parent_comment_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX acceptance_comments_parent_comment_id_idx ON public.acceptance_comments USING btree (parent_comment_id);


--
-- Name: acceptance_comments_review_mark_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX acceptance_comments_review_mark_id_idx ON public.acceptance_comments USING btree (review_mark_id);


--
-- Name: acceptance_comments_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX acceptance_comments_workspace_id_idx ON public.acceptance_comments USING btree (workspace_id);


--
-- Name: acceptance_flow_edges_source_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX acceptance_flow_edges_source_idx ON public.acceptance_flow_edges USING btree (flow_id, source_node_id);


--
-- Name: acceptance_flow_edges_target_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX acceptance_flow_edges_target_idx ON public.acceptance_flow_edges USING btree (flow_id, target_node_id);


--
-- Name: acceptance_flow_nodes_criterion_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX acceptance_flow_nodes_criterion_idx ON public.acceptance_flow_nodes USING btree (criterion_id);


--
-- Name: acceptance_flow_nodes_entry_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX acceptance_flow_nodes_entry_unique ON public.acceptance_flow_nodes USING btree (flow_id) WHERE (is_entry = true);


--
-- Name: acceptance_flow_nodes_flow_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX acceptance_flow_nodes_flow_id_unique ON public.acceptance_flow_nodes USING btree (flow_id, id);


--
-- Name: acceptance_flow_nodes_sub_flow_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX acceptance_flow_nodes_sub_flow_idx ON public.acceptance_flow_nodes USING btree (sub_flow_id);


--
-- Name: acceptance_flows_acceptance_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX acceptance_flows_acceptance_idx ON public.acceptance_flows USING btree (acceptance_id);


--
-- Name: acceptance_review_marks_review_id_client_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX acceptance_review_marks_review_id_client_id_unique ON public.acceptance_review_marks USING btree (review_id, client_id);


--
-- Name: acceptance_review_marks_review_id_seq_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX acceptance_review_marks_review_id_seq_unique ON public.acceptance_review_marks USING btree (review_id, seq);


--
-- Name: acceptance_review_marks_route_key_review_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX acceptance_review_marks_route_key_review_id_idx ON public.acceptance_review_marks USING btree (route_key, review_id);


--
-- Name: acceptance_review_marks_screenshot_file_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX acceptance_review_marks_screenshot_file_id_idx ON public.acceptance_review_marks USING btree (screenshot_file_id) WHERE (screenshot_file_id IS NOT NULL);


--
-- Name: acceptance_reviews_one_draft_per_user_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX acceptance_reviews_one_draft_per_user_unique ON public.acceptance_reviews USING btree (site_id, user_id) WHERE (status = 'draft'::text);


--
-- Name: acceptance_reviews_site_id_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX acceptance_reviews_site_id_created_at_idx ON public.acceptance_reviews USING btree (site_id, created_at);


--
-- Name: acceptance_reviews_task_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX acceptance_reviews_task_id_idx ON public.acceptance_reviews USING btree (task_id);


--
-- Name: acceptance_reviews_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX acceptance_reviews_user_id_idx ON public.acceptance_reviews USING btree (user_id);


--
-- Name: acceptance_reviews_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX acceptance_reviews_workspace_id_idx ON public.acceptance_reviews USING btree (workspace_id);


--
-- Name: acceptances_personal_subject_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX acceptances_personal_subject_unique ON public.acceptances USING btree (user_id, subject_type, subject_id) WHERE (workspace_id IS NULL);


--
-- Name: acceptances_project_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX acceptances_project_id_idx ON public.acceptances USING btree (project_id);


--
-- Name: acceptances_status_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX acceptances_status_idx ON public.acceptances USING btree (status);


--
-- Name: acceptances_subject_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX acceptances_subject_idx ON public.acceptances USING btree (subject_type, subject_id);


--
-- Name: acceptances_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX acceptances_user_id_idx ON public.acceptances USING btree (user_id);


--
-- Name: acceptances_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX acceptances_workspace_id_idx ON public.acceptances USING btree (workspace_id);


--
-- Name: acceptances_workspace_subject_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX acceptances_workspace_subject_unique ON public.acceptances USING btree (workspace_id, subject_type, subject_id) WHERE (workspace_id IS NOT NULL);


--
-- Name: acceptances_workspace_visibility_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX acceptances_workspace_visibility_idx ON public.acceptances USING btree (workspace_id, visibility, user_id);


--
-- Name: account_userId_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX "account_userId_idx" ON public.accounts USING btree (user_id);


--
-- Name: agent_account_bindings_account_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_account_bindings_account_id_idx ON public.agent_account_bindings USING btree (account_id);


--
-- Name: agent_account_bindings_agent_account_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_account_bindings_agent_account_unique ON public.agent_account_bindings USING btree (agent_id, account_id);


--
-- Name: agent_account_bindings_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_account_bindings_agent_id_idx ON public.agent_account_bindings USING btree (agent_id);


--
-- Name: agent_account_bindings_agent_pinned_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_account_bindings_agent_pinned_unique ON public.agent_account_bindings USING btree (agent_id) WHERE (role = 'pinned'::text);


--
-- Name: agent_account_bindings_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_account_bindings_user_id_idx ON public.agent_account_bindings USING btree (user_id);


--
-- Name: agent_account_bindings_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_account_bindings_workspace_id_idx ON public.agent_account_bindings USING btree (workspace_id);


--
-- Name: agent_account_pool_members_account_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_account_pool_members_account_id_idx ON public.agent_account_pool_members USING btree (account_id);


--
-- Name: agent_account_pool_members_pool_account_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_account_pool_members_pool_account_unique ON public.agent_account_pool_members USING btree (pool_id, account_id);


--
-- Name: agent_account_pool_members_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_account_pool_members_user_id_idx ON public.agent_account_pool_members USING btree (user_id);


--
-- Name: agent_account_pool_members_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_account_pool_members_workspace_id_idx ON public.agent_account_pool_members USING btree (workspace_id);


--
-- Name: agent_account_pools_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_account_pools_user_id_idx ON public.agent_account_pools USING btree (user_id);


--
-- Name: agent_account_pools_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_account_pools_workspace_id_idx ON public.agent_account_pools USING btree (workspace_id);


--
-- Name: agent_accounts_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_accounts_agent_id_idx ON public.agent_accounts USING btree (agent_id);


--
-- Name: agent_accounts_agent_kind_provider_identifier_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_accounts_agent_kind_provider_identifier_unique ON public.agent_accounts USING btree (agent_id, kind, provider, identifier) WHERE (status <> 'revoked'::text);


--
-- Name: agent_accounts_provider_identifier_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_accounts_provider_identifier_unique ON public.agent_accounts USING btree (provider, identifier) WHERE (status <> 'revoked'::text);


--
-- Name: agent_accounts_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_accounts_user_id_idx ON public.agent_accounts USING btree (user_id);


--
-- Name: agent_accounts_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_accounts_workspace_id_idx ON public.agent_accounts USING btree (workspace_id);


--
-- Name: agent_bot_providers_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_bot_providers_agent_id_idx ON public.agent_bot_providers USING btree (agent_id);


--
-- Name: agent_bot_providers_platform_app_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_bot_providers_platform_app_id_unique ON public.agent_bot_providers USING btree (platform, application_id);


--
-- Name: agent_bot_providers_platform_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_bot_providers_platform_idx ON public.agent_bot_providers USING btree (platform);


--
-- Name: agent_bot_providers_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_bot_providers_user_id_idx ON public.agent_bot_providers USING btree (user_id);


--
-- Name: agent_bot_providers_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_bot_providers_workspace_id_idx ON public.agent_bot_providers USING btree (workspace_id);


--
-- Name: agent_cron_jobs_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_cron_jobs_agent_id_idx ON public.agent_cron_jobs USING btree (agent_id);


--
-- Name: agent_cron_jobs_enabled_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_cron_jobs_enabled_idx ON public.agent_cron_jobs USING btree (enabled);


--
-- Name: agent_cron_jobs_group_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_cron_jobs_group_id_idx ON public.agent_cron_jobs USING btree (group_id);


--
-- Name: agent_cron_jobs_last_executed_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_cron_jobs_last_executed_at_idx ON public.agent_cron_jobs USING btree (last_executed_at);


--
-- Name: agent_cron_jobs_remaining_executions_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_cron_jobs_remaining_executions_idx ON public.agent_cron_jobs USING btree (remaining_executions);


--
-- Name: agent_cron_jobs_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_cron_jobs_user_id_idx ON public.agent_cron_jobs USING btree (user_id);


--
-- Name: agent_cron_jobs_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_cron_jobs_workspace_id_idx ON public.agent_cron_jobs USING btree (workspace_id);


--
-- Name: agent_deliveries_agent_id_settled_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_deliveries_agent_id_settled_at_idx ON public.agent_deliveries USING btree (agent_id, settled_at);


--
-- Name: agent_deliveries_parent_delivery_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_deliveries_parent_delivery_id_idx ON public.agent_deliveries USING btree (parent_delivery_id) WHERE (parent_delivery_id IS NOT NULL);


--
-- Name: agent_deliveries_project_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_deliveries_project_id_idx ON public.agent_deliveries USING btree (project_id) WHERE (project_id IS NOT NULL);


--
-- Name: agent_deliveries_subject_agent_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_deliveries_subject_agent_unique ON public.agent_deliveries USING btree (subject_type, subject_id, agent_id);


--
-- Name: agent_deliveries_task_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_deliveries_task_id_idx ON public.agent_deliveries USING btree (task_id) WHERE (task_id IS NOT NULL);


--
-- Name: agent_deliveries_user_id_settled_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_deliveries_user_id_settled_at_idx ON public.agent_deliveries USING btree (user_id, settled_at);


--
-- Name: agent_deliveries_workspace_id_settled_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_deliveries_workspace_id_settled_at_idx ON public.agent_deliveries USING btree (workspace_id, settled_at) WHERE (workspace_id IS NOT NULL);


--
-- Name: agent_delivery_works_delivery_id_work_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_delivery_works_delivery_id_work_id_unique ON public.agent_delivery_works USING btree (delivery_id, work_id);


--
-- Name: agent_delivery_works_work_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_delivery_works_work_id_idx ON public.agent_delivery_works USING btree (work_id);


--
-- Name: agent_delivery_works_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_delivery_works_workspace_id_idx ON public.agent_delivery_works USING btree (workspace_id) WHERE (workspace_id IS NOT NULL);


--
-- Name: agent_device_account_bindings_account_device_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_device_account_bindings_account_device_idx ON public.agent_device_account_bindings USING btree (account_id, device_id);


--
-- Name: agent_device_account_bindings_agent_device_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_device_account_bindings_agent_device_unique ON public.agent_device_account_bindings USING btree (agent_id, device_id);


--
-- Name: agent_device_account_bindings_device_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_device_account_bindings_device_id_idx ON public.agent_device_account_bindings USING btree (device_id);


--
-- Name: agent_device_account_bindings_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_device_account_bindings_user_id_idx ON public.agent_device_account_bindings USING btree (user_id);


--
-- Name: agent_device_account_bindings_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_device_account_bindings_workspace_id_idx ON public.agent_device_account_bindings USING btree (workspace_id);


--
-- Name: agent_documents_access_public_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_documents_access_public_idx ON public.agent_documents USING btree (access_public);


--
-- Name: agent_documents_access_self_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_documents_access_self_idx ON public.agent_documents USING btree (access_self);


--
-- Name: agent_documents_access_shared_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_documents_access_shared_idx ON public.agent_documents USING btree (access_shared);


--
-- Name: agent_documents_agent_autoload_deleted_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_documents_agent_autoload_deleted_idx ON public.agent_documents USING btree (agent_id, deleted_at, policy_load);


--
-- Name: agent_documents_agent_document_user_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_documents_agent_document_user_unique ON public.agent_documents USING btree (agent_id, document_id, user_id);


--
-- Name: agent_documents_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_documents_agent_id_idx ON public.agent_documents USING btree (agent_id);


--
-- Name: agent_documents_agent_load_position_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_documents_agent_load_position_idx ON public.agent_documents USING btree (agent_id, policy_load_position);


--
-- Name: agent_documents_deleted_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_documents_deleted_at_idx ON public.agent_documents USING btree (deleted_at);


--
-- Name: agent_documents_deleted_by_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_documents_deleted_by_agent_id_idx ON public.agent_documents USING btree (deleted_by_agent_id) WHERE (deleted_by_agent_id IS NOT NULL);


--
-- Name: agent_documents_deleted_by_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_documents_deleted_by_user_id_idx ON public.agent_documents USING btree (deleted_by_user_id);


--
-- Name: agent_documents_document_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_documents_document_id_idx ON public.agent_documents USING btree (document_id);


--
-- Name: agent_documents_policy_load_format_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_documents_policy_load_format_idx ON public.agent_documents USING btree (policy_load_format);


--
-- Name: agent_documents_policy_load_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_documents_policy_load_idx ON public.agent_documents USING btree (policy_load);


--
-- Name: agent_documents_policy_load_position_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_documents_policy_load_position_idx ON public.agent_documents USING btree (policy_load_position);


--
-- Name: agent_documents_policy_load_rule_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_documents_policy_load_rule_idx ON public.agent_documents USING btree (policy_load_rule);


--
-- Name: agent_documents_template_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_documents_template_id_idx ON public.agent_documents USING btree (template_id);


--
-- Name: agent_documents_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_documents_user_id_idx ON public.agent_documents USING btree (user_id);


--
-- Name: agent_documents_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_documents_workspace_id_idx ON public.agent_documents USING btree (workspace_id);


--
-- Name: agent_eval_benchmarks_identifier_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_eval_benchmarks_identifier_user_id_unique ON public.agent_eval_benchmarks USING btree (identifier, user_id) WHERE (workspace_id IS NULL);


--
-- Name: agent_eval_benchmarks_identifier_workspace_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_eval_benchmarks_identifier_workspace_id_unique ON public.agent_eval_benchmarks USING btree (workspace_id, identifier) WHERE (workspace_id IS NOT NULL);


--
-- Name: agent_eval_benchmarks_is_system_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_benchmarks_is_system_idx ON public.agent_eval_benchmarks USING btree (is_system);


--
-- Name: agent_eval_benchmarks_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_benchmarks_user_id_idx ON public.agent_eval_benchmarks USING btree (user_id);


--
-- Name: agent_eval_benchmarks_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_benchmarks_workspace_id_idx ON public.agent_eval_benchmarks USING btree (workspace_id);


--
-- Name: agent_eval_datasets_benchmark_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_datasets_benchmark_id_idx ON public.agent_eval_datasets USING btree (benchmark_id);


--
-- Name: agent_eval_datasets_identifier_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_eval_datasets_identifier_user_id_unique ON public.agent_eval_datasets USING btree (identifier, user_id) WHERE (workspace_id IS NULL);


--
-- Name: agent_eval_datasets_identifier_workspace_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_eval_datasets_identifier_workspace_id_unique ON public.agent_eval_datasets USING btree (workspace_id, identifier) WHERE (workspace_id IS NOT NULL);


--
-- Name: agent_eval_datasets_source_experiment_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_datasets_source_experiment_id_idx ON public.agent_eval_datasets USING btree (source_experiment_id);


--
-- Name: agent_eval_datasets_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_datasets_user_id_idx ON public.agent_eval_datasets USING btree (user_id);


--
-- Name: agent_eval_datasets_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_datasets_workspace_id_idx ON public.agent_eval_datasets USING btree (workspace_id);


--
-- Name: agent_eval_environments_identifier_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_eval_environments_identifier_user_id_unique ON public.agent_eval_environments USING btree (identifier, user_id) WHERE ((identifier IS NOT NULL) AND (workspace_id IS NULL));


--
-- Name: agent_eval_environments_identifier_workspace_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_eval_environments_identifier_workspace_id_unique ON public.agent_eval_environments USING btree (identifier, workspace_id) WHERE ((identifier IS NOT NULL) AND (workspace_id IS NOT NULL));


--
-- Name: agent_eval_environments_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_environments_user_id_idx ON public.agent_eval_environments USING btree (user_id);


--
-- Name: agent_eval_environments_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_environments_workspace_id_idx ON public.agent_eval_environments USING btree (workspace_id);


--
-- Name: agent_eval_experiment_benchmarks_benchmark_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_experiment_benchmarks_benchmark_id_idx ON public.agent_eval_experiment_benchmarks USING btree (benchmark_id);


--
-- Name: agent_eval_experiment_benchmarks_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_experiment_benchmarks_user_id_idx ON public.agent_eval_experiment_benchmarks USING btree (user_id);


--
-- Name: agent_eval_experiment_benchmarks_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_experiment_benchmarks_workspace_id_idx ON public.agent_eval_experiment_benchmarks USING btree (workspace_id);


--
-- Name: agent_eval_experiments_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_experiments_user_id_idx ON public.agent_eval_experiments USING btree (user_id);


--
-- Name: agent_eval_experiments_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_experiments_workspace_id_idx ON public.agent_eval_experiments USING btree (workspace_id);


--
-- Name: agent_eval_memories_attempt_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_memories_attempt_id_idx ON public.agent_eval_memories USING btree (attempt_id);


-- +goose StatementBegin
--
-- Name: agent_eval_memories_bm25_idx; Type: INDEX; Schema: public; Owner: -
--

DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_search') THEN
    EXECUTE $bm25$
CREATE INDEX agent_eval_memories_bm25_idx ON public.agent_eval_memories USING bm25 (id, title, summary, details, payload, layer, user_id, attempt_id) WITH (key_field=id, text_fields='{
          "title":      {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "summary":    {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "details":    {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "layer":      {"fast": true, "tokenizer": {"type": "keyword"}},
          "user_id":    {"fast": true, "tokenizer": {"type": "keyword"}},
          "attempt_id": {"fast": true, "tokenizer": {"type": "keyword"}}
        }', json_fields='{
          "payload": {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}}
        }')
    $bm25$;
  END IF;
END $$;
-- +goose StatementEnd



--
-- Name: agent_eval_memories_run_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_memories_run_id_idx ON public.agent_eval_memories USING btree (run_id);


--
-- Name: agent_eval_memories_thread_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_memories_thread_id_idx ON public.agent_eval_memories USING btree (thread_id);


--
-- Name: agent_eval_memories_topic_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_memories_topic_id_idx ON public.agent_eval_memories USING btree (topic_id);


--
-- Name: agent_eval_memories_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_memories_user_id_idx ON public.agent_eval_memories USING btree (user_id);


--
-- Name: agent_eval_memories_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_memories_workspace_id_idx ON public.agent_eval_memories USING btree (workspace_id);


--
-- Name: agent_eval_run_topics_run_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_run_topics_run_id_idx ON public.agent_eval_run_topics USING btree (run_id);


--
-- Name: agent_eval_run_topics_test_case_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_run_topics_test_case_id_idx ON public.agent_eval_run_topics USING btree (test_case_id);


--
-- Name: agent_eval_run_topics_topic_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_run_topics_topic_id_idx ON public.agent_eval_run_topics USING btree (topic_id);


--
-- Name: agent_eval_run_topics_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_run_topics_user_id_idx ON public.agent_eval_run_topics USING btree (user_id);


--
-- Name: agent_eval_run_topics_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_run_topics_workspace_id_idx ON public.agent_eval_run_topics USING btree (workspace_id);


--
-- Name: agent_eval_runs_dataset_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_runs_dataset_id_idx ON public.agent_eval_runs USING btree (dataset_id);


--
-- Name: agent_eval_runs_experiment_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_runs_experiment_id_idx ON public.agent_eval_runs USING btree (experiment_id);


--
-- Name: agent_eval_runs_parent_run_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_runs_parent_run_id_idx ON public.agent_eval_runs USING btree (parent_run_id);


--
-- Name: agent_eval_runs_status_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_runs_status_idx ON public.agent_eval_runs USING btree (status);


--
-- Name: agent_eval_runs_target_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_runs_target_agent_id_idx ON public.agent_eval_runs USING btree (target_agent_id);


--
-- Name: agent_eval_runs_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_runs_user_id_idx ON public.agent_eval_runs USING btree (user_id);


--
-- Name: agent_eval_runs_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_runs_workspace_id_idx ON public.agent_eval_runs USING btree (workspace_id);


--
-- Name: agent_eval_test_cases_dataset_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_test_cases_dataset_id_idx ON public.agent_eval_test_cases USING btree (dataset_id);


--
-- Name: agent_eval_test_cases_environment_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_test_cases_environment_id_idx ON public.agent_eval_test_cases USING btree (environment_id);


--
-- Name: agent_eval_test_cases_sort_order_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_test_cases_sort_order_idx ON public.agent_eval_test_cases USING btree (sort_order);


--
-- Name: agent_eval_test_cases_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_test_cases_user_id_idx ON public.agent_eval_test_cases USING btree (user_id);


--
-- Name: agent_eval_test_cases_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_eval_test_cases_workspace_id_idx ON public.agent_eval_test_cases USING btree (workspace_id);


--
-- Name: agent_history_job_agents_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_history_job_agents_agent_id_idx ON public.agent_history_job_agents USING btree (agent_id);


--
-- Name: agent_history_job_agents_job_id_agent_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_history_job_agents_job_id_agent_id_unique ON public.agent_history_job_agents USING btree (job_id, agent_id);


--
-- Name: agent_history_job_groups_group_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_history_job_groups_group_id_idx ON public.agent_history_job_groups USING btree (group_id);


--
-- Name: agent_history_job_groups_job_id_group_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_history_job_groups_job_id_group_id_unique ON public.agent_history_job_groups USING btree (job_id, group_id);


--
-- Name: agent_history_job_topics_job_id_topic_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_history_job_topics_job_id_topic_id_unique ON public.agent_history_job_topics USING btree (job_id, topic_id);


--
-- Name: agent_history_job_topics_pick_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_history_job_topics_pick_idx ON public.agent_history_job_topics USING btree (job_id, priority, activity_at);


--
-- Name: agent_history_job_topics_topic_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_history_job_topics_topic_id_idx ON public.agent_history_job_topics USING btree (topic_id);


--
-- Name: agent_history_jobs_source_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_history_jobs_source_user_id_idx ON public.agent_history_jobs USING btree (source_user_id);


--
-- Name: agent_history_jobs_source_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_history_jobs_source_workspace_id_idx ON public.agent_history_jobs USING btree (source_workspace_id);


--
-- Name: agent_history_jobs_status_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_history_jobs_status_idx ON public.agent_history_jobs USING btree (status);


--
-- Name: agent_history_jobs_target_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_history_jobs_target_user_id_idx ON public.agent_history_jobs USING btree (target_user_id);


--
-- Name: agent_history_jobs_target_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_history_jobs_target_workspace_id_idx ON public.agent_history_jobs USING btree (target_workspace_id);


--
-- Name: agent_inbox_messages_account_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_inbox_messages_account_created_at_idx ON public.agent_inbox_messages USING btree (account_id, created_at);


--
-- Name: agent_inbox_messages_account_sender_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_inbox_messages_account_sender_created_at_idx ON public.agent_inbox_messages USING btree (account_id, sender, created_at);


--
-- Name: agent_inbox_messages_account_thread_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_inbox_messages_account_thread_idx ON public.agent_inbox_messages USING btree (account_id, thread_key);


--
-- Name: agent_inbox_messages_agent_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_inbox_messages_agent_created_at_idx ON public.agent_inbox_messages USING btree (agent_id, created_at);


--
-- Name: agent_inbox_messages_agent_received_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_inbox_messages_agent_received_at_idx ON public.agent_inbox_messages USING btree (agent_id, received_at);


--
-- Name: agent_inbox_messages_source_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_inbox_messages_source_unique ON public.agent_inbox_messages USING btree (source_type, source_id);


--
-- Name: agent_inbox_messages_topic_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_inbox_messages_topic_id_idx ON public.agent_inbox_messages USING btree (topic_id);


--
-- Name: agent_inbox_messages_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_inbox_messages_user_id_idx ON public.agent_inbox_messages USING btree (user_id);


--
-- Name: agent_intervention_resolutions_owner_batch_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_intervention_resolutions_owner_batch_idx ON public.agent_intervention_resolutions USING btree (user_id, workspace_id, batch_id);


--
-- Name: agent_intervention_resolutions_request_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_intervention_resolutions_request_unique ON public.agent_intervention_resolutions USING btree (resolution_request_id);


--
-- Name: agent_intervention_resolutions_status_created_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_intervention_resolutions_status_created_idx ON public.agent_intervention_resolutions USING btree (status, created_at);


--
-- Name: agent_interventions_activity_key_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_interventions_activity_key_idx ON public.agent_interventions USING btree (user_id, activity_key);


--
-- Name: agent_interventions_operation_batch_item_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_interventions_operation_batch_item_unique ON public.agent_interventions USING btree (operation_id, batch_id, item_index);


--
-- Name: agent_interventions_operation_batch_tool_call_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_interventions_operation_batch_tool_call_unique ON public.agent_interventions USING btree (operation_id, batch_id, tool_call_id);


--
-- Name: agent_interventions_owner_activity_item_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_interventions_owner_activity_item_unique ON public.agent_interventions USING btree (user_id, activity_key, item_index);


--
-- Name: agent_interventions_owner_batch_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_interventions_owner_batch_idx ON public.agent_interventions USING btree (user_id, workspace_id, batch_id, item_index);


--
-- Name: agent_interventions_owner_status_deadline_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_interventions_owner_status_deadline_idx ON public.agent_interventions USING btree (user_id, workspace_id, status, deadline);


--
-- Name: agent_interventions_resolution_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_interventions_resolution_id_idx ON public.agent_interventions USING btree (resolution_id);


--
-- Name: agent_interventions_review_token_hash_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_interventions_review_token_hash_unique ON public.agent_interventions USING btree (review_token_hash);


--
-- Name: agent_interventions_status_deadline_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_interventions_status_deadline_idx ON public.agent_interventions USING btree (status, deadline);


--
-- Name: agent_label_assignments_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_label_assignments_agent_id_idx ON public.agent_label_assignments USING btree (agent_id);


--
-- Name: agent_label_assignments_label_id_agent_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_label_assignments_label_id_agent_id_unique ON public.agent_label_assignments USING btree (label_id, agent_id);


--
-- Name: agent_label_assignments_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_label_assignments_user_id_idx ON public.agent_label_assignments USING btree (user_id);


--
-- Name: agent_label_assignments_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_label_assignments_workspace_id_idx ON public.agent_label_assignments USING btree (workspace_id);


--
-- Name: agent_labels_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_labels_user_id_idx ON public.agent_labels USING btree (user_id);


--
-- Name: agent_labels_user_id_name_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_labels_user_id_name_unique ON public.agent_labels USING btree (user_id, name) WHERE ((workspace_id IS NULL) AND (archived = false));


--
-- Name: agent_labels_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_labels_workspace_id_idx ON public.agent_labels USING btree (workspace_id);


--
-- Name: agent_labels_workspace_id_name_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_labels_workspace_id_name_unique ON public.agent_labels USING btree (workspace_id, name) WHERE ((workspace_id IS NOT NULL) AND (archived = false));


--
-- Name: agent_mails_account_provider_message_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_mails_account_provider_message_unique ON public.agent_mails USING btree (account_id, provider_message_id);


--
-- Name: agent_mails_account_thread_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_mails_account_thread_idx ON public.agent_mails USING btree (account_id, thread_key);


--
-- Name: agent_mails_agent_delivered_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_mails_agent_delivered_at_idx ON public.agent_mails USING btree (agent_id, delivered_at);


--
-- Name: agent_mails_signal_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_mails_signal_id_idx ON public.agent_mails USING btree (signal_id);


--
-- Name: agent_mails_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_mails_user_id_idx ON public.agent_mails USING btree (user_id);


--
-- Name: agent_operations_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_operations_agent_id_idx ON public.agent_operations USING btree (agent_id);


--
-- Name: agent_operations_chat_group_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_operations_chat_group_id_idx ON public.agent_operations USING btree (chat_group_id);


--
-- Name: agent_operations_metadata_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_operations_metadata_idx ON public.agent_operations USING gin (metadata);


--
-- Name: agent_operations_parent_operation_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_operations_parent_operation_id_idx ON public.agent_operations USING btree (parent_operation_id);


--
-- Name: agent_operations_running_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_operations_running_created_at_idx ON public.agent_operations USING btree (created_at) WHERE (status = 'running'::text);


--
-- Name: agent_operations_status_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_operations_status_idx ON public.agent_operations USING btree (status);


--
-- Name: agent_operations_task_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_operations_task_id_idx ON public.agent_operations USING btree (task_id);


--
-- Name: agent_operations_thread_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_operations_thread_id_idx ON public.agent_operations USING btree (thread_id);


--
-- Name: agent_operations_topic_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_operations_topic_id_idx ON public.agent_operations USING btree (topic_id);


--
-- Name: agent_operations_user_id_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_operations_user_id_created_at_idx ON public.agent_operations USING btree (user_id, created_at);


--
-- Name: agent_operations_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_operations_user_id_idx ON public.agent_operations USING btree (user_id);


--
-- Name: agent_operations_waiting_for_human_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_operations_waiting_for_human_created_at_idx ON public.agent_operations USING btree (created_at) WHERE (status = 'waiting_for_human'::text);


--
-- Name: agent_operations_workspace_id_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_operations_workspace_id_created_at_idx ON public.agent_operations USING btree (workspace_id, created_at);


--
-- Name: agent_operations_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_operations_workspace_id_idx ON public.agent_operations USING btree (workspace_id);


--
-- Name: agent_provider_account_logins_device_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_provider_account_logins_device_id_idx ON public.agent_provider_account_logins USING btree (device_id);


--
-- Name: agent_provider_account_logins_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_provider_account_logins_user_id_idx ON public.agent_provider_account_logins USING btree (user_id);


--
-- Name: agent_provider_account_logins_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_provider_account_logins_workspace_id_idx ON public.agent_provider_account_logins USING btree (workspace_id);


--
-- Name: agent_provider_accounts_identity_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_provider_accounts_identity_unique ON public.agent_provider_accounts USING btree (user_id, provider, external_account_id) WHERE ((external_account_id IS NOT NULL) AND (workspace_id IS NULL));


--
-- Name: agent_provider_accounts_identity_workspace_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_provider_accounts_identity_workspace_unique ON public.agent_provider_accounts USING btree (provider, external_account_id, workspace_id) WHERE ((external_account_id IS NOT NULL) AND (workspace_id IS NOT NULL));


--
-- Name: agent_provider_accounts_token_expires_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_provider_accounts_token_expires_at_idx ON public.agent_provider_accounts USING btree (token_expires_at);


--
-- Name: agent_provider_accounts_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_provider_accounts_user_id_idx ON public.agent_provider_accounts USING btree (user_id);


--
-- Name: agent_provider_accounts_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_provider_accounts_workspace_id_idx ON public.agent_provider_accounts USING btree (workspace_id);


--
-- Name: agent_provider_accounts_workspace_visibility_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_provider_accounts_workspace_visibility_idx ON public.agent_provider_accounts USING btree (workspace_id, visibility, user_id);


--
-- Name: agent_quota_calibrations_account_type_scope_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_quota_calibrations_account_type_scope_idx ON public.agent_quota_calibrations USING btree (account_id, limit_type, scope_key, calibrated_at);


--
-- Name: agent_quota_calibrations_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_quota_calibrations_user_id_idx ON public.agent_quota_calibrations USING btree (user_id);


--
-- Name: agent_quota_calibrations_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_quota_calibrations_workspace_id_idx ON public.agent_quota_calibrations USING btree (workspace_id);


--
-- Name: agent_quota_snapshots_account_captured_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_quota_snapshots_account_captured_idx ON public.agent_quota_snapshots USING btree (account_id, captured_at);


--
-- Name: agent_quota_snapshots_account_type_scope_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_quota_snapshots_account_type_scope_idx ON public.agent_quota_snapshots USING btree (account_id, limit_type, scope_key, captured_at);


--
-- Name: agent_quota_snapshots_resets_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_quota_snapshots_resets_at_idx ON public.agent_quota_snapshots USING btree (resets_at);


--
-- Name: agent_quota_snapshots_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_quota_snapshots_user_id_idx ON public.agent_quota_snapshots USING btree (user_id);


--
-- Name: agent_quota_snapshots_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_quota_snapshots_workspace_id_idx ON public.agent_quota_snapshots USING btree (workspace_id);


--
-- Name: agent_quota_usage_ledger_account_model_occurred_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_quota_usage_ledger_account_model_occurred_idx ON public.agent_quota_usage_ledger USING btree (account_id, model, occurred_at);


--
-- Name: agent_quota_usage_ledger_account_occurred_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_quota_usage_ledger_account_occurred_idx ON public.agent_quota_usage_ledger USING btree (account_id, occurred_at);


--
-- Name: agent_quota_usage_ledger_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_quota_usage_ledger_agent_id_idx ON public.agent_quota_usage_ledger USING btree (agent_id) WHERE (agent_id IS NOT NULL);


--
-- Name: agent_quota_usage_ledger_external_event_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_quota_usage_ledger_external_event_unique ON public.agent_quota_usage_ledger USING btree (external_event_id) WHERE (external_event_id IS NOT NULL);


--
-- Name: agent_quota_usage_ledger_message_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_quota_usage_ledger_message_id_idx ON public.agent_quota_usage_ledger USING btree (message_id);


--
-- Name: agent_quota_usage_ledger_operation_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_quota_usage_ledger_operation_id_idx ON public.agent_quota_usage_ledger USING btree (operation_id);


--
-- Name: agent_quota_usage_ledger_topic_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_quota_usage_ledger_topic_id_idx ON public.agent_quota_usage_ledger USING btree (topic_id) WHERE (topic_id IS NOT NULL);


--
-- Name: agent_quota_usage_ledger_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_quota_usage_ledger_user_id_idx ON public.agent_quota_usage_ledger USING btree (user_id);


--
-- Name: agent_quota_usage_ledger_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_quota_usage_ledger_workspace_id_idx ON public.agent_quota_usage_ledger USING btree (workspace_id);


--
-- Name: agent_quota_windows_account_resets_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_quota_windows_account_resets_idx ON public.agent_quota_windows USING btree (account_id, resets_at);


--
-- Name: agent_quota_windows_natural_key_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_quota_windows_natural_key_unique ON public.agent_quota_windows USING btree (account_id, limit_type, scope_key, resets_at);


--
-- Name: agent_quota_windows_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_quota_windows_user_id_idx ON public.agent_quota_windows USING btree (user_id);


--
-- Name: agent_quota_windows_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_quota_windows_workspace_id_idx ON public.agent_quota_windows USING btree (workspace_id);


--
-- Name: agent_share_grants_share_user_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_share_grants_share_user_unique ON public.agent_share_grants USING btree (share_id, user_id);


--
-- Name: agent_share_grants_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_share_grants_user_id_idx ON public.agent_share_grants USING btree (user_id);


--
-- Name: agent_shares_agent_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_shares_agent_id_unique ON public.agent_shares USING btree (agent_id);


--
-- Name: agent_shares_visibility_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_shares_visibility_idx ON public.agent_shares USING btree (visibility);


--
-- Name: agent_skill_bindings_agent_id_skill_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_skill_bindings_agent_id_skill_id_unique ON public.agent_skill_bindings USING btree (agent_id, skill_id);


--
-- Name: agent_skill_bindings_skill_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_skill_bindings_skill_id_idx ON public.agent_skill_bindings USING btree (skill_id);


--
-- Name: agent_skill_bindings_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_skill_bindings_user_id_idx ON public.agent_skill_bindings USING btree (user_id);


--
-- Name: agent_skill_bindings_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_skill_bindings_workspace_id_idx ON public.agent_skill_bindings USING btree (workspace_id);


--
-- Name: agent_skill_versions_skill_id_version_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_skill_versions_skill_id_version_unique ON public.agent_skill_versions USING btree (skill_id, version);


--
-- Name: agent_skill_versions_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_skill_versions_user_id_idx ON public.agent_skill_versions USING btree (user_id);


--
-- Name: agent_skill_versions_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_skill_versions_workspace_id_idx ON public.agent_skill_versions USING btree (workspace_id);


--
-- Name: agent_skill_versions_zip_hash_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_skill_versions_zip_hash_idx ON public.agent_skill_versions USING btree (zip_file_hash);


--
-- Name: agent_skills_draft_document_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_skills_draft_document_id_idx ON public.agent_skills USING btree (draft_document_id);


--
-- Name: agent_skills_identifier_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_skills_identifier_idx ON public.agent_skills USING btree (identifier);


--
-- Name: agent_skills_owner_agent_id_name_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_skills_owner_agent_id_name_unique ON public.agent_skills USING btree (owner_agent_id, name) WHERE (owner_agent_id IS NOT NULL);


--
-- Name: agent_skills_source_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_skills_source_idx ON public.agent_skills USING btree (source);


--
-- Name: agent_skills_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_skills_user_id_idx ON public.agent_skills USING btree (user_id);


--
-- Name: agent_skills_user_id_name_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_skills_user_id_name_unique ON public.agent_skills USING btree (user_id, name) WHERE ((workspace_id IS NULL) AND (owner_agent_id IS NULL));


--
-- Name: agent_skills_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_skills_workspace_id_idx ON public.agent_skills USING btree (workspace_id);


--
-- Name: agent_skills_workspace_id_name_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agent_skills_workspace_id_name_unique ON public.agent_skills USING btree (workspace_id, name) WHERE ((workspace_id IS NOT NULL) AND (owner_agent_id IS NULL));


--
-- Name: agent_skills_zip_hash_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agent_skills_zip_hash_idx ON public.agent_skills USING btree (zip_file_hash);


-- +goose StatementBegin
--
-- Name: agents_bm25_idx; Type: INDEX; Schema: public; Owner: -
--

DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_search') THEN
    EXECUTE $bm25$
CREATE INDEX agents_bm25_idx ON public.agents USING bm25 (id, title, description, slug, tags, system_role, user_id) WITH (key_field=id, text_fields='{
          "title":       {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "description": {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "slug":        {"tokenizer": {"type": "icu"}},
          "system_role": {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "user_id":     {"fast": true, "tokenizer": {"type": "keyword"}}
        }', json_fields='{
          "tags": {"tokenizer": {"type": "icu"}}
        }')
    $bm25$;
  END IF;
END $$;
-- +goose StatementEnd



--
-- Name: agents_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agents_created_at_idx ON public.agents USING btree (created_at);


--
-- Name: agents_description_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agents_description_idx ON public.agents USING btree (description);


--
-- Name: agents_files_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agents_files_agent_id_idx ON public.agents_files USING btree (agent_id);


--
-- Name: agents_files_file_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agents_files_file_id_idx ON public.agents_files USING btree (file_id);


--
-- Name: agents_files_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agents_files_user_id_idx ON public.agents_files USING btree (user_id);


--
-- Name: agents_files_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agents_files_workspace_id_idx ON public.agents_files USING btree (workspace_id);


--
-- Name: agents_knowledge_bases_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agents_knowledge_bases_agent_id_idx ON public.agents_knowledge_bases USING btree (agent_id);


--
-- Name: agents_knowledge_bases_knowledge_base_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agents_knowledge_bases_knowledge_base_id_idx ON public.agents_knowledge_bases USING btree (knowledge_base_id);


--
-- Name: agents_knowledge_bases_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agents_knowledge_bases_user_id_idx ON public.agents_knowledge_bases USING btree (user_id);


--
-- Name: agents_knowledge_bases_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agents_knowledge_bases_workspace_id_idx ON public.agents_knowledge_bases USING btree (workspace_id);


--
-- Name: agents_session_group_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agents_session_group_id_idx ON public.agents USING btree (session_group_id);


--
-- Name: agents_slug_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agents_slug_user_id_unique ON public.agents USING btree (slug, user_id) WHERE (workspace_id IS NULL);


--
-- Name: agents_slug_workspace_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX agents_slug_workspace_id_unique ON public.agents USING btree (workspace_id, slug) WHERE (workspace_id IS NOT NULL);


--
-- Name: agents_title_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agents_title_idx ON public.agents USING btree (title);


--
-- Name: agents_to_sessions_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agents_to_sessions_agent_id_idx ON public.agents_to_sessions USING btree (agent_id);


--
-- Name: agents_to_sessions_session_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agents_to_sessions_session_id_idx ON public.agents_to_sessions USING btree (session_id);


--
-- Name: agents_to_sessions_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agents_to_sessions_user_id_idx ON public.agents_to_sessions USING btree (user_id);


--
-- Name: agents_to_sessions_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agents_to_sessions_workspace_id_idx ON public.agents_to_sessions USING btree (workspace_id);


--
-- Name: agents_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agents_user_id_idx ON public.agents USING btree (user_id);


--
-- Name: agents_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agents_workspace_id_idx ON public.agents USING btree (workspace_id);


--
-- Name: agents_workspace_visibility_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX agents_workspace_visibility_idx ON public.agents USING btree (workspace_id, visibility, user_id);


--
-- Name: ai_models_id_provider_id_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX ai_models_id_provider_id_user_id_unique ON public.ai_models USING btree (id, provider_id, user_id) WHERE (workspace_id IS NULL);


--
-- Name: ai_models_id_provider_id_user_id_workspace_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX ai_models_id_provider_id_user_id_workspace_id_unique ON public.ai_models USING btree (id, provider_id, user_id, workspace_id) WHERE (workspace_id IS NOT NULL);


--
-- Name: ai_models_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ai_models_user_id_idx ON public.ai_models USING btree (user_id);


--
-- Name: ai_models_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ai_models_workspace_id_idx ON public.ai_models USING btree (workspace_id);


--
-- Name: ai_providers_id_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX ai_providers_id_user_id_unique ON public.ai_providers USING btree (id, user_id) WHERE (workspace_id IS NULL);


--
-- Name: ai_providers_id_user_id_workspace_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX ai_providers_id_user_id_workspace_id_unique ON public.ai_providers USING btree (id, user_id, workspace_id) WHERE (workspace_id IS NOT NULL);


--
-- Name: ai_providers_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ai_providers_user_id_idx ON public.ai_providers USING btree (user_id);


--
-- Name: ai_providers_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ai_providers_workspace_id_idx ON public.ai_providers USING btree (workspace_id);


--
-- Name: api_keys_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX api_keys_user_id_idx ON public.api_keys USING btree (user_id);


--
-- Name: api_keys_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX api_keys_workspace_id_idx ON public.api_keys USING btree (workspace_id);


--
-- Name: artboard_boards_acceptance_flow_node_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX artboard_boards_acceptance_flow_node_id_unique ON public.artboard_boards USING btree (acceptance_flow_node_id) WHERE (acceptance_flow_node_id IS NOT NULL);


--
-- Name: artboard_boards_artboard_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_boards_artboard_id_idx ON public.artboard_boards USING btree (artboard_id);


--
-- Name: artboard_boards_group_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_boards_group_id_idx ON public.artboard_boards USING btree (group_id) WHERE (group_id IS NOT NULL);


--
-- Name: artboard_boards_page_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_boards_page_id_idx ON public.artboard_boards USING btree (page_id);


--
-- Name: artboard_boards_project_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_boards_project_id_idx ON public.artboard_boards USING btree (project_id) WHERE (project_id IS NOT NULL);


--
-- Name: artboard_boards_round_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_boards_round_id_idx ON public.artboard_boards USING btree (round_id) WHERE (round_id IS NOT NULL);


--
-- Name: artboard_boards_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_boards_user_id_idx ON public.artboard_boards USING btree (user_id);


--
-- Name: artboard_boards_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_boards_workspace_id_idx ON public.artboard_boards USING btree (workspace_id) WHERE (workspace_id IS NOT NULL);


--
-- Name: artboard_comments_artboard_id_author_user_id_client_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX artboard_comments_artboard_id_author_user_id_client_id_unique ON public.artboard_comments USING btree (artboard_id, author_user_id, client_id);


--
-- Name: artboard_comments_artboard_id_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_comments_artboard_id_created_at_idx ON public.artboard_comments USING btree (artboard_id, created_at);


--
-- Name: artboard_comments_author_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_comments_author_agent_id_idx ON public.artboard_comments USING btree (author_agent_id) WHERE (author_agent_id IS NOT NULL);


--
-- Name: artboard_comments_board_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_comments_board_id_idx ON public.artboard_comments USING btree (board_id);


--
-- Name: artboard_comments_group_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_comments_group_id_idx ON public.artboard_comments USING btree (group_id) WHERE (group_id IS NOT NULL);


--
-- Name: artboard_comments_page_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_comments_page_id_idx ON public.artboard_comments USING btree (page_id);


--
-- Name: artboard_comments_parent_comment_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_comments_parent_comment_id_idx ON public.artboard_comments USING btree (parent_comment_id);


--
-- Name: artboard_comments_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_comments_user_id_idx ON public.artboard_comments USING btree (user_id);


--
-- Name: artboard_comments_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_comments_workspace_id_idx ON public.artboard_comments USING btree (workspace_id) WHERE (workspace_id IS NOT NULL);


--
-- Name: artboard_edges_acceptance_flow_edge_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX artboard_edges_acceptance_flow_edge_id_unique ON public.artboard_edges USING btree (acceptance_flow_edge_id) WHERE (acceptance_flow_edge_id IS NOT NULL);


--
-- Name: artboard_edges_artboard_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_edges_artboard_id_idx ON public.artboard_edges USING btree (artboard_id);


--
-- Name: artboard_edges_source_board_id_default_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX artboard_edges_source_board_id_default_unique ON public.artboard_edges USING btree (source_board_id) WHERE (is_default = true);


--
-- Name: artboard_edges_source_board_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_edges_source_board_id_idx ON public.artboard_edges USING btree (source_board_id);


--
-- Name: artboard_edges_target_board_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_edges_target_board_id_idx ON public.artboard_edges USING btree (target_board_id);


--
-- Name: artboard_edges_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_edges_user_id_idx ON public.artboard_edges USING btree (user_id);


--
-- Name: artboard_edges_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_edges_workspace_id_idx ON public.artboard_edges USING btree (workspace_id) WHERE (workspace_id IS NOT NULL);


--
-- Name: artboard_groups_artboard_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_groups_artboard_id_idx ON public.artboard_groups USING btree (artboard_id);


--
-- Name: artboard_groups_page_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_groups_page_id_idx ON public.artboard_groups USING btree (page_id);


--
-- Name: artboard_groups_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_groups_user_id_idx ON public.artboard_groups USING btree (user_id);


--
-- Name: artboard_groups_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_groups_workspace_id_idx ON public.artboard_groups USING btree (workspace_id) WHERE (workspace_id IS NOT NULL);


--
-- Name: artboard_pages_artboard_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_pages_artboard_id_idx ON public.artboard_pages USING btree (artboard_id);


--
-- Name: artboard_pages_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_pages_user_id_idx ON public.artboard_pages USING btree (user_id);


--
-- Name: artboard_pages_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_pages_workspace_id_idx ON public.artboard_pages USING btree (workspace_id) WHERE (workspace_id IS NOT NULL);


--
-- Name: artboard_rounds_artboard_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_rounds_artboard_id_idx ON public.artboard_rounds USING btree (artboard_id);


--
-- Name: artboard_rounds_chosen_board_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_rounds_chosen_board_id_idx ON public.artboard_rounds USING btree (chosen_board_id) WHERE (chosen_board_id IS NOT NULL);


--
-- Name: artboard_rounds_page_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_rounds_page_id_idx ON public.artboard_rounds USING btree (page_id);


--
-- Name: artboard_rounds_recommended_board_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_rounds_recommended_board_id_idx ON public.artboard_rounds USING btree (recommended_board_id) WHERE (recommended_board_id IS NOT NULL);


--
-- Name: artboard_rounds_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_rounds_user_id_idx ON public.artboard_rounds USING btree (user_id);


--
-- Name: artboard_rounds_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboard_rounds_workspace_id_idx ON public.artboard_rounds USING btree (workspace_id) WHERE (workspace_id IS NOT NULL);


--
-- Name: artboards_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboards_created_at_idx ON public.artboards USING btree (created_at);


--
-- Name: artboards_phase_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboards_phase_idx ON public.artboards USING btree (phase);


--
-- Name: artboards_project_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboards_project_id_idx ON public.artboards USING btree (project_id);


--
-- Name: artboards_task_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboards_task_id_idx ON public.artboards USING btree (task_id) WHERE (task_id IS NOT NULL);


--
-- Name: artboards_topic_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboards_topic_id_idx ON public.artboards USING btree (topic_id) WHERE (topic_id IS NOT NULL);


--
-- Name: artboards_updated_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboards_updated_at_idx ON public.artboards USING btree (updated_at);


--
-- Name: artboards_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboards_user_id_idx ON public.artboards USING btree (user_id);


--
-- Name: artboards_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX artboards_workspace_id_idx ON public.artboards USING btree (workspace_id) WHERE (workspace_id IS NOT NULL);


--
-- Name: async_tasks_inference_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX async_tasks_inference_id_idx ON public.async_tasks USING btree (inference_id);


--
-- Name: async_tasks_metadata_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX async_tasks_metadata_idx ON public.async_tasks USING gin (metadata);


--
-- Name: async_tasks_parent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX async_tasks_parent_id_idx ON public.async_tasks USING btree (parent_id);


--
-- Name: async_tasks_type_status_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX async_tasks_type_status_idx ON public.async_tasks USING btree (type, status);


--
-- Name: async_tasks_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX async_tasks_user_id_idx ON public.async_tasks USING btree (user_id);


--
-- Name: async_tasks_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX async_tasks_workspace_id_idx ON public.async_tasks USING btree (workspace_id);


--
-- Name: auth_session_userId_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX "auth_session_userId_idx" ON public.auth_sessions USING btree (user_id);


--
-- Name: briefs_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX briefs_agent_id_idx ON public.briefs USING btree (agent_id);


--
-- Name: briefs_cron_job_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX briefs_cron_job_id_idx ON public.briefs USING btree (cron_job_id);


--
-- Name: briefs_priority_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX briefs_priority_idx ON public.briefs USING btree (priority);


--
-- Name: briefs_task_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX briefs_task_id_idx ON public.briefs USING btree (task_id);


--
-- Name: briefs_trigger_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX briefs_trigger_idx ON public.briefs USING btree (trigger);


--
-- Name: briefs_type_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX briefs_type_idx ON public.briefs USING btree (type);


--
-- Name: briefs_unresolved_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX briefs_unresolved_idx ON public.briefs USING btree (user_id, resolved_at);


--
-- Name: briefs_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX briefs_user_id_idx ON public.briefs USING btree (user_id);


--
-- Name: briefs_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX briefs_workspace_id_idx ON public.briefs USING btree (workspace_id);


--
-- Name: channel_agent_grants_grantee_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_agent_grants_grantee_idx ON public.channel_agent_grants USING btree (grantee_member_id);


--
-- Name: channel_agent_grants_live_scope_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX channel_agent_grants_live_scope_unique ON public.channel_agent_grants USING btree (member_id, COALESCE((grantee_member_id)::text, ''::text), COALESCE(thread_id, ''::text)) WHERE (status = ANY (ARRAY['pending'::text, 'approved'::text]));


--
-- Name: channel_agent_grants_owner_status_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_agent_grants_owner_status_idx ON public.channel_agent_grants USING btree (owner_id, status);


--
-- Name: channel_audit_channel_event_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_audit_channel_event_idx ON public.channel_audit USING btree (channel_id, event, created_at);


--
-- Name: channel_audit_target_event_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_audit_target_event_idx ON public.channel_audit USING btree (target_id, event, created_at);


--
-- Name: channel_credential_grants_agent_key_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_credential_grants_agent_key_idx ON public.channel_credential_grants USING btree (agent_id, key);


--
-- Name: channel_credential_grants_channel_thread_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_credential_grants_channel_thread_idx ON public.channel_credential_grants USING btree (channel_id, thread_id);


--
-- Name: channel_credential_grants_grantor_created_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_credential_grants_grantor_created_idx ON public.channel_credential_grants USING btree (grantor_id, created_at);


--
-- Name: channel_credential_grants_grantor_credential_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_credential_grants_grantor_credential_idx ON public.channel_credential_grants USING btree (grantor_id, credential_id);


--
-- Name: channel_credential_grants_live_scope_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX channel_credential_grants_live_scope_unique ON public.channel_credential_grants USING btree (grantor_id, agent_id, key, scope, COALESCE(channel_id, ''::text), COALESCE(thread_id, ''::text)) WHERE ((revoked_at IS NULL) AND (scope <> 'once'::text));


--
-- Name: channel_credential_grants_source_message_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_credential_grants_source_message_idx ON public.channel_credential_grants USING btree (source_message_id);


--
-- Name: channel_jobs_active_directory_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_jobs_active_directory_idx ON public.channel_jobs USING btree (device_id, working_directory) WHERE writer_held;


--
-- Name: channel_jobs_channel_status_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_jobs_channel_status_idx ON public.channel_jobs USING btree (channel_id, status);


--
-- Name: channel_jobs_channel_version_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_jobs_channel_version_idx ON public.channel_jobs USING btree (channel_id, version);


--
-- Name: channel_jobs_continuation_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_jobs_continuation_idx ON public.channel_jobs USING btree (member_id, requester_member_id, thread_id, claimed_at);


--
-- Name: channel_jobs_delivery_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX channel_jobs_delivery_unique ON public.channel_jobs USING btree (message_id, member_id);


--
-- Name: channel_jobs_lease_expires_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_jobs_lease_expires_idx ON public.channel_jobs USING btree (lease_expires_at) WHERE (writer_held AND (isolated_at IS NULL));


--
-- Name: channel_jobs_member_queue_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_jobs_member_queue_idx ON public.channel_jobs USING btree (member_id, status, created_at);


--
-- Name: channel_jobs_topic_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_jobs_topic_idx ON public.channel_jobs USING btree (topic_id, published_message_id);


--
-- Name: channel_member_grants_member_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX channel_member_grants_member_unique ON public.channel_member_grants USING btree (member_id);


--
-- Name: channel_member_grants_owner_status_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_member_grants_owner_status_idx ON public.channel_member_grants USING btree (device_owner_id, status);


--
-- Name: channel_members_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_members_agent_id_idx ON public.channel_members USING btree (agent_id);


--
-- Name: channel_members_channel_user_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX channel_members_channel_user_unique ON public.channel_members USING btree (channel_id, user_id) WHERE (user_id IS NOT NULL);


--
-- Name: channel_members_channel_version_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_members_channel_version_idx ON public.channel_members USING btree (channel_id, version);


--
-- Name: channel_members_section_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_members_section_id_idx ON public.channel_members USING btree (section_id) WHERE (section_id IS NOT NULL);


--
-- Name: channel_members_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_members_user_id_idx ON public.channel_members USING btree (user_id);


--
-- Name: channel_message_favorites_channel_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_message_favorites_channel_id_idx ON public.channel_message_favorites USING btree (channel_id) WHERE (channel_id IS NOT NULL);


--
-- Name: channel_message_favorites_message_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_message_favorites_message_id_idx ON public.channel_message_favorites USING btree (message_id) WHERE (message_id IS NOT NULL);


--
-- Name: channel_message_favorites_user_created_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_message_favorites_user_created_idx ON public.channel_message_favorites USING btree (user_id, created_at DESC NULLS LAST);


--
-- Name: channel_message_favorites_user_message_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX channel_message_favorites_user_message_unique ON public.channel_message_favorites USING btree (user_id, message_id) WHERE (message_id IS NOT NULL);


--
-- Name: channel_message_files_file_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_message_files_file_idx ON public.channel_message_files USING btree (file_id);


--
-- Name: channel_message_pins_channel_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_message_pins_channel_id_idx ON public.channel_message_pins USING btree (channel_id);


--
-- Name: channel_message_pins_channel_message_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX channel_message_pins_channel_message_unique ON public.channel_message_pins USING btree (channel_id, message_id);


--
-- Name: channel_message_reactions_channel_member_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_message_reactions_channel_member_idx ON public.channel_message_reactions USING btree (channel_id, member_id);


--
-- Name: channel_message_reactions_message_member_emoji_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX channel_message_reactions_message_member_emoji_unique ON public.channel_message_reactions USING btree (message_id, member_id, emoji);


--
-- Name: channel_messages_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_messages_agent_id_idx ON public.channel_messages USING btree (agent_id) WHERE (agent_id IS NOT NULL);


--
-- Name: channel_messages_channel_version_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_messages_channel_version_idx ON public.channel_messages USING btree (channel_id, version);


--
-- Name: channel_messages_request_key_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX channel_messages_request_key_unique ON public.channel_messages USING btree (channel_id, request_key);


--
-- Name: channel_messages_request_sequence_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_messages_request_sequence_idx ON public.channel_messages USING btree (channel_id, thread_id, sequence) WHERE (routing_status <> 'reply'::text);


--
-- Name: channel_messages_routing_pending_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_messages_routing_pending_idx ON public.channel_messages USING btree (channel_id, id) WHERE (routing_status = 'pending'::text);


--
-- Name: channel_messages_sequence_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX channel_messages_sequence_unique ON public.channel_messages USING btree (channel_id, sequence);


--
-- Name: channel_messages_thread_sequence_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_messages_thread_sequence_idx ON public.channel_messages USING btree (channel_id, thread_id, sequence);


--
-- Name: channel_sections_user_id_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_sections_user_id_workspace_id_idx ON public.channel_sections USING btree (user_id, workspace_id);


--
-- Name: channel_threads_channel_version_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channel_threads_channel_version_idx ON public.channel_threads USING btree (channel_id, version);


--
-- Name: channel_threads_root_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX channel_threads_root_unique ON public.channel_threads USING btree (channel_id, root_message_id) WHERE (is_deleted IS NOT TRUE);


--
-- Name: channels_agent_pair_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX channels_agent_pair_unique ON public.channels USING btree (agent_pair_key, user_id, COALESCE(workspace_id, ''::text)) WHERE (agent_pair_key IS NOT NULL);


--
-- Name: channels_direct_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX channels_direct_unique ON public.channels USING btree (agent_id, user_id, COALESCE(workspace_id, ''::text)) WHERE (agent_id IS NOT NULL);


--
-- Name: channels_project_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channels_project_id_idx ON public.channels USING btree (project_id) WHERE (project_id IS NOT NULL);


--
-- Name: channels_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channels_user_id_idx ON public.channels USING btree (user_id);


--
-- Name: channels_workspace_visibility_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX channels_workspace_visibility_idx ON public.channels USING btree (workspace_id, visibility);


--
-- Name: chat_groups_agents_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX chat_groups_agents_agent_id_idx ON public.chat_groups_agents USING btree (agent_id);


--
-- Name: chat_groups_agents_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX chat_groups_agents_user_id_idx ON public.chat_groups_agents USING btree (user_id);


--
-- Name: chat_groups_agents_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX chat_groups_agents_workspace_id_idx ON public.chat_groups_agents USING btree (workspace_id);


-- +goose StatementBegin
--
-- Name: chat_groups_bm25_idx; Type: INDEX; Schema: public; Owner: -
--

DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_search') THEN
    EXECUTE $bm25$
CREATE INDEX chat_groups_bm25_idx ON public.chat_groups USING bm25 (id, title, description, content, user_id) WITH (key_field=id, text_fields='{
          "title":       {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "description": {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "content":     {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "user_id":     {"fast": true, "tokenizer": {"type": "keyword"}}
        }')
    $bm25$;
  END IF;
END $$;
-- +goose StatementEnd



--
-- Name: chat_groups_client_id_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX chat_groups_client_id_user_id_unique ON public.chat_groups USING btree (client_id, user_id);


--
-- Name: chat_groups_group_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX chat_groups_group_id_idx ON public.chat_groups USING btree (group_id);


--
-- Name: chat_groups_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX chat_groups_user_id_idx ON public.chat_groups USING btree (user_id);


--
-- Name: chat_groups_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX chat_groups_workspace_id_idx ON public.chat_groups USING btree (workspace_id);


--
-- Name: chat_groups_workspace_visibility_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX chat_groups_workspace_visibility_idx ON public.chat_groups USING btree (workspace_id, visibility, user_id);


--
-- Name: chunks_client_id_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX chunks_client_id_user_id_unique ON public.chunks USING btree (client_id, user_id);


--
-- Name: chunks_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX chunks_user_id_idx ON public.chunks USING btree (user_id);


--
-- Name: chunks_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX chunks_workspace_id_idx ON public.chunks USING btree (workspace_id);


--
-- Name: client_id_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX client_id_user_id_unique ON public.agents USING btree (client_id, user_id);


--
-- Name: custom_emojis_file_hash_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX custom_emojis_file_hash_idx ON public.custom_emojis USING btree (file_hash);


--
-- Name: custom_emojis_pack_id_name_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX custom_emojis_pack_id_name_unique ON public.custom_emojis USING btree (pack_id, name) WHERE (removed_at IS NULL);


--
-- Name: custom_emojis_pack_id_sort_order_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX custom_emojis_pack_id_sort_order_idx ON public.custom_emojis USING btree (pack_id, sort_order);


--
-- Name: dashboard_items_dashboard_id_sort_order_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX dashboard_items_dashboard_id_sort_order_idx ON public.dashboard_items USING btree (dashboard_id, sort_order);


--
-- Name: dashboard_items_dashboard_id_widget_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX dashboard_items_dashboard_id_widget_id_unique ON public.dashboard_items USING btree (dashboard_id, widget_id);


--
-- Name: dashboard_items_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX dashboard_items_user_id_idx ON public.dashboard_items USING btree (user_id);


--
-- Name: dashboard_items_widget_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX dashboard_items_widget_id_idx ON public.dashboard_items USING btree (widget_id);


--
-- Name: dashboard_items_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX dashboard_items_workspace_id_idx ON public.dashboard_items USING btree (workspace_id);


--
-- Name: dashboards_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX dashboards_agent_id_idx ON public.dashboards USING btree (agent_id) WHERE (agent_id IS NOT NULL);


--
-- Name: dashboards_agent_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX dashboards_agent_idx ON public.dashboards USING btree (agent_id, sort_order) WHERE ((agent_id IS NOT NULL) AND (is_deleted IS NOT TRUE));


--
-- Name: dashboards_personal_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX dashboards_personal_idx ON public.dashboards USING btree (user_id, sort_order) WHERE ((workspace_id IS NULL) AND (project_id IS NULL) AND (agent_id IS NULL) AND (is_deleted IS NOT TRUE));


--
-- Name: dashboards_project_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX dashboards_project_idx ON public.dashboards USING btree (project_id, sort_order) WHERE ((project_id IS NOT NULL) AND (agent_id IS NULL) AND (is_deleted IS NOT TRUE));


--
-- Name: dashboards_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX dashboards_user_id_idx ON public.dashboards USING btree (user_id);


--
-- Name: dashboards_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX dashboards_workspace_id_idx ON public.dashboards USING btree (workspace_id);


--
-- Name: dashboards_workspace_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX dashboards_workspace_idx ON public.dashboards USING btree (workspace_id, sort_order) WHERE ((workspace_id IS NOT NULL) AND (project_id IS NULL) AND (agent_id IS NULL) AND (is_deleted IS NOT TRUE));


--
-- Name: device_exec_grants_lookup_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX device_exec_grants_lookup_idx ON public.device_exec_grants USING btree (workspace_id, device_id, grantee_id) WHERE (revoked_at IS NULL);


--
-- Name: devices_user_id_device_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX devices_user_id_device_id_unique ON public.devices USING btree (user_id, device_id) WHERE (workspace_id IS NULL);


--
-- Name: devices_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX devices_user_id_idx ON public.devices USING btree (user_id);


--
-- Name: devices_workspace_id_device_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX devices_workspace_id_device_id_unique ON public.devices USING btree (workspace_id, device_id) WHERE (workspace_id IS NOT NULL);


--
-- Name: devices_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX devices_workspace_id_idx ON public.devices USING btree (workspace_id);


--
-- Name: devices_workspace_visibility_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX devices_workspace_visibility_idx ON public.devices USING btree (workspace_id, visibility, user_id);


--
-- Name: document_chunks_chunk_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX document_chunks_chunk_id_idx ON public.document_chunks USING btree (chunk_id);


--
-- Name: document_chunks_document_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX document_chunks_document_id_idx ON public.document_chunks USING btree (document_id);


--
-- Name: document_chunks_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX document_chunks_user_id_idx ON public.document_chunks USING btree (user_id);


--
-- Name: document_chunks_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX document_chunks_workspace_id_idx ON public.document_chunks USING btree (workspace_id);


--
-- Name: document_comment_mentions_comment_id_mentioned_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX document_comment_mentions_comment_id_mentioned_user_id_unique ON public.document_comment_mentions USING btree (comment_id, mentioned_user_id);


--
-- Name: document_comment_mentions_mentioned_user_id_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX document_comment_mentions_mentioned_user_id_created_at_idx ON public.document_comment_mentions USING btree (mentioned_user_id, created_at);


--
-- Name: document_comment_mentions_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX document_comment_mentions_workspace_id_idx ON public.document_comment_mentions USING btree (workspace_id);


--
-- Name: document_comments_author_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX document_comments_author_user_id_idx ON public.document_comments USING btree (author_user_id);


--
-- Name: document_comments_document_id_author_user_id_client_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX document_comments_document_id_author_user_id_client_id_unique ON public.document_comments USING btree (document_id, author_user_id, client_id);


--
-- Name: document_comments_document_id_created_at_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX document_comments_document_id_created_at_id_idx ON public.document_comments USING btree (document_id, created_at, id);


--
-- Name: document_comments_parent_comment_id_created_at_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX document_comments_parent_comment_id_created_at_id_idx ON public.document_comments USING btree (parent_comment_id, created_at, id);


--
-- Name: document_comments_reply_to_comment_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX document_comments_reply_to_comment_id_idx ON public.document_comments USING btree (reply_to_comment_id);


--
-- Name: document_comments_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX document_comments_workspace_id_idx ON public.document_comments USING btree (workspace_id);


--
-- Name: document_histories_document_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX document_histories_document_id_idx ON public.document_histories USING btree (document_id);


--
-- Name: document_histories_saved_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX document_histories_saved_at_idx ON public.document_histories USING btree (saved_at);


--
-- Name: document_histories_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX document_histories_user_id_idx ON public.document_histories USING btree (user_id);


--
-- Name: document_histories_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX document_histories_workspace_id_idx ON public.document_histories USING btree (workspace_id);


--
-- Name: document_likes_document_id_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX document_likes_document_id_created_at_idx ON public.document_likes USING btree (document_id, created_at);


--
-- Name: document_likes_document_id_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX document_likes_document_id_user_id_unique ON public.document_likes USING btree (document_id, user_id);


--
-- Name: document_likes_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX document_likes_user_id_idx ON public.document_likes USING btree (user_id);


--
-- Name: document_likes_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX document_likes_workspace_id_idx ON public.document_likes USING btree (workspace_id);


--
-- Name: document_shares_document_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX document_shares_document_id_unique ON public.document_shares USING btree (document_id);


--
-- Name: document_shares_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX document_shares_user_id_idx ON public.document_shares USING btree (user_id);


--
-- Name: document_shares_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX document_shares_workspace_id_idx ON public.document_shares USING btree (workspace_id);


-- +goose StatementBegin
--
-- Name: documents_bm25_idx; Type: INDEX; Schema: public; Owner: -
--

DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_search') THEN
    EXECUTE $bm25$
CREATE INDEX documents_bm25_idx ON public.documents USING bm25 (id, title, description, content, slug, user_id, file_type, source_type) WITH (key_field=id, text_fields='{
          "title":       {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "description": {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "content":     {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "slug":        {"tokenizer": {"type": "icu"}},
          "user_id":     {"fast": true, "tokenizer": {"type": "keyword"}},
          "file_type":   {"fast": true, "tokenizer": {"type": "keyword"}},
          "source_type": {"fast": true, "tokenizer": {"type": "keyword"}}
        }')
    $bm25$;
  END IF;
END $$;
-- +goose StatementEnd



--
-- Name: documents_client_id_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX documents_client_id_user_id_unique ON public.documents USING btree (client_id, user_id);


--
-- Name: documents_file_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX documents_file_id_idx ON public.documents USING btree (file_id);


--
-- Name: documents_file_type_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX documents_file_type_idx ON public.documents USING btree (file_type);


--
-- Name: documents_knowledge_base_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX documents_knowledge_base_id_idx ON public.documents USING btree (knowledge_base_id);


--
-- Name: documents_parent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX documents_parent_id_idx ON public.documents USING btree (parent_id);


--
-- Name: documents_slug_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX documents_slug_user_id_unique ON public.documents USING btree (slug, user_id) WHERE ((workspace_id IS NULL) AND (slug IS NOT NULL));


--
-- Name: documents_slug_workspace_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX documents_slug_workspace_id_unique ON public.documents USING btree (workspace_id, slug) WHERE (workspace_id IS NOT NULL);


--
-- Name: documents_source_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX documents_source_idx ON public.documents USING btree (source);


--
-- Name: documents_source_type_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX documents_source_type_idx ON public.documents USING btree (source_type);


--
-- Name: documents_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX documents_user_id_idx ON public.documents USING btree (user_id);


--
-- Name: documents_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX documents_workspace_id_idx ON public.documents USING btree (workspace_id);


--
-- Name: documents_workspace_visibility_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX documents_workspace_visibility_idx ON public.documents USING btree (workspace_id, visibility, user_id);


--
-- Name: embeddings_chunk_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX embeddings_chunk_id_idx ON public.embeddings USING btree (chunk_id);


--
-- Name: embeddings_client_id_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX embeddings_client_id_user_id_unique ON public.embeddings USING btree (client_id, user_id);


--
-- Name: embeddings_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX embeddings_user_id_idx ON public.embeddings USING btree (user_id);


--
-- Name: embeddings_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX embeddings_workspace_id_idx ON public.embeddings USING btree (workspace_id);


--
-- Name: emoji_packs_user_favorites_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX emoji_packs_user_favorites_unique ON public.emoji_packs USING btree (user_id) WHERE ((kind = 'favorites'::text) AND (removed_at IS NULL));


--
-- Name: emoji_packs_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX emoji_packs_user_id_idx ON public.emoji_packs USING btree (user_id);


--
-- Name: emoji_packs_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX emoji_packs_workspace_id_idx ON public.emoji_packs USING btree (workspace_id);


--
-- Name: environment_instances_device_path_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX environment_instances_device_path_unique ON public.environment_instances USING btree (device_id, working_directory) WHERE (device_id IS NOT NULL);


--
-- Name: environment_instances_environment_id_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX environment_instances_environment_id_id_unique ON public.environment_instances USING btree (environment_id, id);


--
-- Name: environment_instances_environment_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX environment_instances_environment_id_idx ON public.environment_instances USING btree (environment_id);


--
-- Name: environment_instances_provider_path_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX environment_instances_provider_path_unique ON public.environment_instances USING btree (kind, provider, provider_scope, provider_resource_id, working_directory) WHERE (device_id IS NULL);


--
-- Name: environments_project_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX environments_project_id_unique ON public.environments USING btree (project_id) WHERE (project_id IS NOT NULL);


--
-- Name: environments_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX environments_user_id_idx ON public.environments USING btree (user_id);


--
-- Name: environments_user_name_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX environments_user_name_unique ON public.environments USING btree (user_id, name) WHERE ((workspace_id IS NULL) AND (project_id IS NULL));


--
-- Name: environments_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX environments_workspace_id_idx ON public.environments USING btree (workspace_id);


--
-- Name: environments_workspace_user_name_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX environments_workspace_user_name_unique ON public.environments USING btree (workspace_id, user_id, name) WHERE ((workspace_id IS NOT NULL) AND (project_id IS NULL));


--
-- Name: environments_workspace_visibility_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX environments_workspace_visibility_idx ON public.environments USING btree (workspace_id, visibility, user_id);


--
-- Name: expertise_bindings_agent_domain_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX expertise_bindings_agent_domain_unique ON public.expertise_bindings USING btree (agent_id, domain_id) WHERE (agent_id IS NOT NULL);


--
-- Name: expertise_bindings_domain_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX expertise_bindings_domain_idx ON public.expertise_bindings USING btree (domain_id);


--
-- Name: expertise_bindings_project_domain_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX expertise_bindings_project_domain_unique ON public.expertise_bindings USING btree (project_id, domain_id) WHERE (project_id IS NOT NULL);


--
-- Name: expertise_bindings_user_domain_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX expertise_bindings_user_domain_unique ON public.expertise_bindings USING btree (bound_user_id, domain_id) WHERE (bound_user_id IS NOT NULL);


--
-- Name: expertise_bindings_workspace_domain_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX expertise_bindings_workspace_domain_unique ON public.expertise_bindings USING btree (bound_workspace_id, domain_id) WHERE (bound_workspace_id IS NOT NULL);


--
-- Name: expertise_bindings_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX expertise_bindings_workspace_id_idx ON public.expertise_bindings USING btree (workspace_id);


--
-- Name: expertise_domain_snapshots_domain_captured_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX expertise_domain_snapshots_domain_captured_idx ON public.expertise_domain_snapshots USING btree (domain_id, captured_at);


--
-- Name: expertise_domain_snapshots_domain_run_index_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX expertise_domain_snapshots_domain_run_index_unique ON public.expertise_domain_snapshots USING btree (domain_id, run_index);


--
-- Name: expertise_domain_snapshots_pending_fit_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX expertise_domain_snapshots_pending_fit_idx ON public.expertise_domain_snapshots USING btree (domain_id) WHERE (fit_computed_at IS NULL);


--
-- Name: expertise_domains_parent_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX expertise_domains_parent_idx ON public.expertise_domains USING btree (parent_domain_id);


--
-- Name: expertise_domains_slug_user_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX expertise_domains_slug_user_unique ON public.expertise_domains USING btree (slug, user_id) WHERE (workspace_id IS NULL);


--
-- Name: expertise_domains_slug_workspace_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX expertise_domains_slug_workspace_unique ON public.expertise_domains USING btree (workspace_id, slug) WHERE (workspace_id IS NOT NULL);


--
-- Name: expertise_domains_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX expertise_domains_user_id_idx ON public.expertise_domains USING btree (user_id);


--
-- Name: expertise_domains_workspace_visibility_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX expertise_domains_workspace_visibility_idx ON public.expertise_domains USING btree (workspace_id, visibility);


--
-- Name: expertise_hits_domain_outcome_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX expertise_hits_domain_outcome_idx ON public.expertise_hits USING btree (domain_id, outcome);


--
-- Name: expertise_hits_lesson_created_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX expertise_hits_lesson_created_idx ON public.expertise_hits USING btree (lesson_id, created_at);


--
-- Name: expertise_hits_operation_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX expertise_hits_operation_idx ON public.expertise_hits USING btree (operation_id);


--
-- Name: expertise_hits_run_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX expertise_hits_run_idx ON public.expertise_hits USING btree (run_id);


--
-- Name: expertise_hits_source_message_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX expertise_hits_source_message_idx ON public.expertise_hits USING btree (source_message_id) WHERE (source_message_id IS NOT NULL);


--
-- Name: expertise_insights_domain_status_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX expertise_insights_domain_status_idx ON public.expertise_insights USING btree (domain_id, status);


--
-- Name: expertise_insights_user_status_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX expertise_insights_user_status_idx ON public.expertise_insights USING btree (user_id, status);


--
-- Name: expertise_insights_workspace_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX expertise_insights_workspace_idx ON public.expertise_insights USING btree (workspace_id);


--
-- Name: expertise_lesson_revisions_lesson_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX expertise_lesson_revisions_lesson_idx ON public.expertise_lesson_revisions USING btree (lesson_id);


--
-- Name: expertise_lesson_revisions_lesson_revision_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX expertise_lesson_revisions_lesson_revision_unique ON public.expertise_lesson_revisions USING btree (lesson_id, revision);


--
-- Name: expertise_lessons_compiled_criterion_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX expertise_lessons_compiled_criterion_idx ON public.expertise_lessons USING btree (compiled_criterion_id);


--
-- Name: expertise_lessons_domain_code_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX expertise_lessons_domain_code_unique ON public.expertise_lessons USING btree (domain_id, code);


--
-- Name: expertise_lessons_domain_layer_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX expertise_lessons_domain_layer_idx ON public.expertise_lessons USING btree (domain_id, layer);


--
-- Name: expertise_lessons_domain_status_hits_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX expertise_lessons_domain_status_hits_idx ON public.expertise_lessons USING btree (domain_id, status, hit_count);


--
-- Name: expertise_runs_actor_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX expertise_runs_actor_idx ON public.expertise_runs USING btree (actor_type, actor_id);


--
-- Name: expertise_runs_domain_reflection_key_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX expertise_runs_domain_reflection_key_unique ON public.expertise_runs USING btree (domain_id, reflection_key) WHERE (reflection_key IS NOT NULL);


--
-- Name: expertise_runs_domain_run_index_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX expertise_runs_domain_run_index_unique ON public.expertise_runs USING btree (domain_id, run_index);


--
-- Name: expertise_runs_domain_started_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX expertise_runs_domain_started_idx ON public.expertise_runs USING btree (domain_id, started_at);


--
-- Name: expertise_runs_subject_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX expertise_runs_subject_idx ON public.expertise_runs USING btree (subject_type, subject_id);


--
-- Name: file_chunks_chunk_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX file_chunks_chunk_id_idx ON public.file_chunks USING btree (chunk_id);


--
-- Name: file_chunks_file_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX file_chunks_file_id_idx ON public.file_chunks USING btree (file_id);


--
-- Name: file_chunks_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX file_chunks_user_id_idx ON public.file_chunks USING btree (user_id);


--
-- Name: file_chunks_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX file_chunks_workspace_id_idx ON public.file_chunks USING btree (workspace_id);


--
-- Name: file_hash_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX file_hash_idx ON public.files USING btree (file_hash);


--
-- Name: file_shares_file_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX file_shares_file_id_unique ON public.file_shares USING btree (file_id);


--
-- Name: file_shares_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX file_shares_user_id_idx ON public.file_shares USING btree (user_id);


--
-- Name: file_shares_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX file_shares_workspace_id_idx ON public.file_shares USING btree (workspace_id);


--
-- Name: file_uploads_file_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX file_uploads_file_id_idx ON public.file_uploads USING btree (file_id) WHERE (file_id IS NOT NULL);


--
-- Name: file_uploads_live_pathname_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX file_uploads_live_pathname_unique ON public.file_uploads USING btree (pathname) WHERE (status = ANY (ARRAY['active'::text, 'cleaning'::text]));


--
-- Name: file_uploads_status_expires_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX file_uploads_status_expires_at_idx ON public.file_uploads USING btree (status, expires_at);


--
-- Name: file_uploads_status_updated_at_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX file_uploads_status_updated_at_id_idx ON public.file_uploads USING btree (status, updated_at, id);


--
-- Name: file_uploads_user_scope_status_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX file_uploads_user_scope_status_idx ON public.file_uploads USING btree (user_id, workspace_id, status);


--
-- Name: file_uploads_workspace_status_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX file_uploads_workspace_status_idx ON public.file_uploads USING btree (workspace_id, status);


-- +goose StatementBegin
--
-- Name: files_bm25_idx; Type: INDEX; Schema: public; Owner: -
--

DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_search') THEN
    EXECUTE $bm25$
CREATE INDEX files_bm25_idx ON public.files USING bm25 (id, name, user_id, file_type) WITH (key_field=id, text_fields='{
          "name":      {"tokenizer": {"type": "icu"}},
          "user_id":   {"fast": true, "tokenizer": {"type": "keyword"}},
          "file_type": {"fast": true, "tokenizer": {"type": "keyword"}}
        }')
    $bm25$;
  END IF;
END $$;
-- +goose StatementEnd



--
-- Name: files_chunk_task_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX files_chunk_task_id_idx ON public.files USING btree (chunk_task_id);


--
-- Name: files_client_id_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX files_client_id_user_id_unique ON public.files USING btree (client_id, user_id);


--
-- Name: files_embedding_task_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX files_embedding_task_id_idx ON public.files USING btree (embedding_task_id);


--
-- Name: files_parent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX files_parent_id_idx ON public.files USING btree (parent_id);


--
-- Name: files_to_sessions_file_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX files_to_sessions_file_id_idx ON public.files_to_sessions USING btree (file_id);


--
-- Name: files_to_sessions_session_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX files_to_sessions_session_id_idx ON public.files_to_sessions USING btree (session_id);


--
-- Name: files_to_sessions_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX files_to_sessions_user_id_idx ON public.files_to_sessions USING btree (user_id);


--
-- Name: files_to_sessions_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX files_to_sessions_workspace_id_idx ON public.files_to_sessions USING btree (workspace_id);


--
-- Name: files_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX files_user_id_idx ON public.files USING btree (user_id);


--
-- Name: files_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX files_workspace_id_idx ON public.files USING btree (workspace_id);


--
-- Name: files_workspace_visibility_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX files_workspace_visibility_idx ON public.files USING btree (workspace_id, visibility, user_id);


--
-- Name: fts_search_sync_outbox_claim_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX fts_search_sync_outbox_claim_idx ON public.fts_search_sync_outbox USING btree (priority, available_at, revision) WHERE (dead_at IS NULL);


--
-- Name: fts_search_sync_outbox_dead_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX fts_search_sync_outbox_dead_idx ON public.fts_search_sync_outbox USING btree (dead_at) WHERE (dead_at IS NOT NULL);


--
-- Name: fts_search_sync_outbox_entity_document_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX fts_search_sync_outbox_entity_document_id_unique ON public.fts_search_sync_outbox USING btree (entity, document_id);


--
-- Name: fts_search_sync_outbox_lease_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX fts_search_sync_outbox_lease_idx ON public.fts_search_sync_outbox USING btree (locked_until) WHERE ((dead_at IS NULL) AND (locked_until IS NOT NULL));


--
-- Name: generation_batches_topic_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX generation_batches_topic_id_idx ON public.generation_batches USING btree (generation_topic_id);


--
-- Name: generation_batches_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX generation_batches_user_id_idx ON public.generation_batches USING btree (user_id);


--
-- Name: generation_batches_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX generation_batches_workspace_id_idx ON public.generation_batches USING btree (workspace_id);


--
-- Name: generation_topics_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX generation_topics_user_id_idx ON public.generation_topics USING btree (user_id);


--
-- Name: generation_topics_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX generation_topics_workspace_id_idx ON public.generation_topics USING btree (workspace_id);


--
-- Name: generation_topics_workspace_visibility_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX generation_topics_workspace_visibility_idx ON public.generation_topics USING btree (workspace_id, visibility, user_id);


--
-- Name: generations_batch_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX generations_batch_id_idx ON public.generations USING btree (generation_batch_id);


--
-- Name: generations_file_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX generations_file_id_idx ON public.generations USING btree (file_id);


--
-- Name: generations_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX generations_user_id_idx ON public.generations USING btree (user_id);


--
-- Name: generations_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX generations_workspace_id_idx ON public.generations USING btree (workspace_id);


--
-- Name: global_files_creator_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX global_files_creator_idx ON public.global_files USING btree (creator);


--
-- Name: goal_edges_goal_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goal_edges_goal_id_idx ON public.goal_edges USING btree (goal_id);


--
-- Name: goal_edges_source_target_kind_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX goal_edges_source_target_kind_unique ON public.goal_edges USING btree (source_node_id, target_node_id, kind);


--
-- Name: goal_edges_target_node_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goal_edges_target_node_id_idx ON public.goal_edges USING btree (target_node_id);


--
-- Name: goal_events_entity_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goal_events_entity_idx ON public.goal_events USING btree (entity_type, entity_id);


--
-- Name: goal_events_goal_id_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goal_events_goal_id_created_at_idx ON public.goal_events USING btree (goal_id, created_at);


--
-- Name: goal_events_operation_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goal_events_operation_id_idx ON public.goal_events USING btree (operation_id);


--
-- Name: goal_events_task_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goal_events_task_id_idx ON public.goal_events USING btree (task_id);


--
-- Name: goal_node_decisions_node_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX goal_node_decisions_node_id_unique ON public.goal_node_decisions USING btree (node_id);


--
-- Name: goal_node_decisions_requested_user_id_status_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goal_node_decisions_requested_user_id_status_idx ON public.goal_node_decisions USING btree (requested_user_id, status);


--
-- Name: goal_node_decisions_resolved_by_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goal_node_decisions_resolved_by_agent_id_idx ON public.goal_node_decisions USING btree (resolved_by_agent_id) WHERE (resolved_by_agent_id IS NOT NULL);


--
-- Name: goal_node_decisions_resolved_by_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goal_node_decisions_resolved_by_user_id_idx ON public.goal_node_decisions USING btree (resolved_by_user_id);


--
-- Name: goal_node_decisions_status_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goal_node_decisions_status_idx ON public.goal_node_decisions USING btree (status);


--
-- Name: goal_node_work_versions_node_version_relation_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX goal_node_work_versions_node_version_relation_unique ON public.goal_node_work_versions USING btree (node_id, work_version_id, relation);


--
-- Name: goal_node_work_versions_work_version_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goal_node_work_versions_work_version_id_idx ON public.goal_node_work_versions USING btree (work_version_id);


--
-- Name: goal_nodes_created_by_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goal_nodes_created_by_agent_id_idx ON public.goal_nodes USING btree (created_by_agent_id) WHERE (created_by_agent_id IS NOT NULL);


--
-- Name: goal_nodes_created_by_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goal_nodes_created_by_user_id_idx ON public.goal_nodes USING btree (created_by_user_id);


--
-- Name: goal_nodes_goal_id_kind_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goal_nodes_goal_id_kind_idx ON public.goal_nodes USING btree (goal_id, kind);


--
-- Name: goal_nodes_goal_id_status_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goal_nodes_goal_id_status_idx ON public.goal_nodes USING btree (goal_id, status);


--
-- Name: goal_nodes_task_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX goal_nodes_task_id_unique ON public.goal_nodes USING btree (task_id) WHERE (task_id IS NOT NULL);


--
-- Name: goal_shares_goal_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX goal_shares_goal_id_unique ON public.goal_shares USING btree (goal_id);


--
-- Name: goal_shares_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goal_shares_user_id_idx ON public.goal_shares USING btree (user_id);


--
-- Name: goal_shares_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goal_shares_workspace_id_idx ON public.goal_shares USING btree (workspace_id);


--
-- Name: goal_subscriptions_confirmed_version_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goal_subscriptions_confirmed_version_id_idx ON public.goal_subscriptions USING btree (confirmed_version_id);


--
-- Name: goal_subscriptions_goal_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goal_subscriptions_goal_id_idx ON public.goal_subscriptions USING btree (goal_id);


--
-- Name: goal_subscriptions_goal_widget_metric_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX goal_subscriptions_goal_widget_metric_unique ON public.goal_subscriptions USING btree (goal_id, widget_id, metric_id) WHERE (metric_id IS NOT NULL);


--
-- Name: goal_subscriptions_goal_widget_result_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX goal_subscriptions_goal_widget_result_unique ON public.goal_subscriptions USING btree (goal_id, widget_id) WHERE (metric_id IS NULL);


--
-- Name: goal_subscriptions_metric_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goal_subscriptions_metric_id_idx ON public.goal_subscriptions USING btree (metric_id);


--
-- Name: goal_subscriptions_personal_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goal_subscriptions_personal_idx ON public.goal_subscriptions USING btree (user_id, goal_id) WHERE (workspace_id IS NULL);


--
-- Name: goal_subscriptions_reconcile_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goal_subscriptions_reconcile_idx ON public.goal_subscriptions USING btree (updated_at, id) WHERE (enabled = true);


--
-- Name: goal_subscriptions_widget_enabled_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goal_subscriptions_widget_enabled_idx ON public.goal_subscriptions USING btree (widget_id, workspace_id, user_id) WHERE (enabled = true);


--
-- Name: goal_subscriptions_workspace_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goal_subscriptions_workspace_idx ON public.goal_subscriptions USING btree (workspace_id, goal_id);


--
-- Name: goal_traces_final_status_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goal_traces_final_status_idx ON public.goal_traces USING btree (final_status);


--
-- Name: goal_traces_started_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goal_traces_started_at_idx ON public.goal_traces USING btree (started_at);


--
-- Name: goals_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goals_agent_id_idx ON public.goals USING btree (agent_id);


--
-- Name: goals_project_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goals_project_id_idx ON public.goals USING btree (project_id);


--
-- Name: goals_status_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goals_status_idx ON public.goals USING btree (status);


--
-- Name: goals_subject_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goals_subject_idx ON public.goals USING btree (subject_type, subject_id);


--
-- Name: goals_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goals_user_id_idx ON public.goals USING btree (user_id);


--
-- Name: goals_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goals_workspace_id_idx ON public.goals USING btree (workspace_id);


--
-- Name: goals_workspace_visibility_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX goals_workspace_visibility_idx ON public.goals USING btree (workspace_id, visibility, user_id);


--
-- Name: idx_deliveries_channel; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_deliveries_channel ON public.notification_deliveries USING btree (channel);


--
-- Name: idx_deliveries_notification; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_deliveries_notification ON public.notification_deliveries USING btree (notification_id);


--
-- Name: idx_deliveries_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_deliveries_status ON public.notification_deliveries USING btree (status);


--
-- Name: idx_notifications_archived_cleanup; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_notifications_archived_cleanup ON public.notifications USING btree (updated_at, created_at, id) WHERE (is_archived = true);


--
-- Name: idx_notifications_dedupe; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_notifications_dedupe ON public.notifications USING btree (user_id, dedupe_key);


--
-- Name: idx_notifications_user; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_notifications_user ON public.notifications USING btree (user_id);


--
-- Name: idx_notifications_user_active; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_notifications_user_active ON public.notifications USING btree (user_id, created_at) WHERE (is_archived = false);


--
-- Name: idx_notifications_user_unread; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_notifications_user_unread ON public.notifications USING btree (user_id) WHERE ((is_read = false) AND (is_archived = false));


--
-- Name: idx_notifications_user_workspace; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_notifications_user_workspace ON public.notifications USING btree (user_id, workspace_id);


--
-- Name: idx_notifications_workspace_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_notifications_workspace_id ON public.notifications USING btree (workspace_id);


--
-- Name: idx_push_live_activities_last_seen; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_push_live_activities_last_seen ON public.push_live_activities USING btree (last_seen_at);


--
-- Name: idx_push_live_activities_user_activity; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_push_live_activities_user_activity ON public.push_live_activities USING btree (user_id, activity_key);


--
-- Name: idx_push_live_activities_user_device_activity; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_push_live_activities_user_device_activity ON public.push_live_activities USING btree (user_id, device_id, activity_key);


--
-- Name: idx_push_live_activities_user_operation; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_push_live_activities_user_operation ON public.push_live_activities USING btree (user_id, operation_id);


--
-- Name: idx_push_tokens_last_seen; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_push_tokens_last_seen ON public.push_tokens USING btree (last_seen_at);


--
-- Name: idx_push_tokens_user; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_push_tokens_user ON public.push_tokens USING btree (user_id);


--
-- Name: idx_push_tokens_user_device; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_push_tokens_user_device ON public.push_tokens USING btree (user_id, device_id);


--
-- Name: inbound_webhooks_agent_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX inbound_webhooks_agent_idx ON public.inbound_webhooks USING btree (agent_id);


--
-- Name: inbound_webhooks_connector_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX inbound_webhooks_connector_idx ON public.inbound_webhooks USING btree (connector_id);


--
-- Name: inbound_webhooks_next_maintenance_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX inbound_webhooks_next_maintenance_idx ON public.inbound_webhooks USING btree (next_maintenance_at) WHERE (next_maintenance_at IS NOT NULL);


--
-- Name: inbound_webhooks_topic_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX inbound_webhooks_topic_idx ON public.inbound_webhooks USING btree (topic_id);


--
-- Name: inbound_webhooks_user_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX inbound_webhooks_user_idx ON public.inbound_webhooks USING btree (user_id);


--
-- Name: inbound_webhooks_user_kind_dedupe_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX inbound_webhooks_user_kind_dedupe_unique ON public.inbound_webhooks USING btree (user_id, kind, dedupe_key) WHERE (dedupe_key IS NOT NULL);


--
-- Name: inbound_webhooks_workspace_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX inbound_webhooks_workspace_idx ON public.inbound_webhooks USING btree (workspace_id);


--
-- Name: knowledge_base_files_file_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX knowledge_base_files_file_id_idx ON public.knowledge_base_files USING btree (file_id);


--
-- Name: knowledge_base_files_kb_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX knowledge_base_files_kb_id_idx ON public.knowledge_base_files USING btree (knowledge_base_id);


--
-- Name: knowledge_base_files_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX knowledge_base_files_user_id_idx ON public.knowledge_base_files USING btree (user_id);


--
-- Name: knowledge_base_files_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX knowledge_base_files_workspace_id_idx ON public.knowledge_base_files USING btree (workspace_id);


-- +goose StatementBegin
--
-- Name: knowledge_bases_bm25_idx; Type: INDEX; Schema: public; Owner: -
--

DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_search') THEN
    EXECUTE $bm25$
CREATE INDEX knowledge_bases_bm25_idx ON public.knowledge_bases USING bm25 (id, name, description, user_id) WITH (key_field=id, text_fields='{
          "name":        {"tokenizer": {"type": "icu"}},
          "description": {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "user_id":     {"fast": true, "tokenizer": {"type": "keyword"}}
        }')
    $bm25$;
  END IF;
END $$;
-- +goose StatementEnd



--
-- Name: knowledge_bases_client_id_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX knowledge_bases_client_id_user_id_unique ON public.knowledge_bases USING btree (client_id, user_id);


--
-- Name: knowledge_bases_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX knowledge_bases_user_id_idx ON public.knowledge_bases USING btree (user_id);


--
-- Name: knowledge_bases_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX knowledge_bases_workspace_id_idx ON public.knowledge_bases USING btree (workspace_id);


--
-- Name: knowledge_bases_workspace_visibility_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX knowledge_bases_workspace_visibility_idx ON public.knowledge_bases USING btree (workspace_id, visibility, user_id);


--
-- Name: linear_connections_org_personal_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX linear_connections_org_personal_unique ON public.linear_connections USING btree (organization_id, user_id) WHERE (workspace_id IS NULL);


--
-- Name: linear_connections_org_workspace_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX linear_connections_org_workspace_unique ON public.linear_connections USING btree (organization_id, user_id, workspace_id) WHERE (workspace_id IS NOT NULL);


--
-- Name: linear_connections_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX linear_connections_user_id_idx ON public.linear_connections USING btree (user_id);


--
-- Name: linear_connections_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX linear_connections_workspace_id_idx ON public.linear_connections USING btree (workspace_id);


--
-- Name: linear_sync_rules_connection_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX linear_sync_rules_connection_id_idx ON public.linear_sync_rules USING btree (connection_id);


--
-- Name: linear_sync_rules_project_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX linear_sync_rules_project_id_idx ON public.linear_sync_rules USING btree (project_id);


--
-- Name: linear_sync_rules_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX linear_sync_rules_user_id_idx ON public.linear_sync_rules USING btree (user_id);


--
-- Name: linear_sync_rules_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX linear_sync_rules_workspace_id_idx ON public.linear_sync_rules USING btree (workspace_id);


--
-- Name: live_surface_runs_surface_created_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX live_surface_runs_surface_created_idx ON public.live_surface_runs USING btree (surface_id, created_at);


--
-- Name: live_surface_runs_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX live_surface_runs_user_id_idx ON public.live_surface_runs USING btree (user_id);


--
-- Name: live_surfaces_updated_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX live_surfaces_updated_at_idx ON public.live_surfaces USING btree (updated_at);


--
-- Name: live_surfaces_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX live_surfaces_user_id_idx ON public.live_surfaces USING btree (user_id);


--
-- Name: live_surfaces_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX live_surfaces_workspace_id_idx ON public.live_surfaces USING btree (workspace_id) WHERE (workspace_id IS NOT NULL);


--
-- Name: llm_generation_tracing_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX llm_generation_tracing_agent_id_idx ON public.llm_generation_tracing USING btree (agent_id);


--
-- Name: llm_generation_tracing_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX llm_generation_tracing_created_at_idx ON public.llm_generation_tracing USING btree (created_at);


--
-- Name: llm_generation_tracing_error_code_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX llm_generation_tracing_error_code_idx ON public.llm_generation_tracing USING btree (error_code);


--
-- Name: llm_generation_tracing_feedback_signal_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX llm_generation_tracing_feedback_signal_idx ON public.llm_generation_tracing USING btree (feedback_signal);


--
-- Name: llm_generation_tracing_model_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX llm_generation_tracing_model_idx ON public.llm_generation_tracing USING btree (model);


--
-- Name: llm_generation_tracing_prompt_version_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX llm_generation_tracing_prompt_version_idx ON public.llm_generation_tracing USING btree (prompt_version);


--
-- Name: llm_generation_tracing_provider_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX llm_generation_tracing_provider_idx ON public.llm_generation_tracing USING btree (provider);


--
-- Name: llm_generation_tracing_scenario_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX llm_generation_tracing_scenario_idx ON public.llm_generation_tracing USING btree (scenario);


--
-- Name: llm_generation_tracing_success_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX llm_generation_tracing_success_idx ON public.llm_generation_tracing USING btree (success);


--
-- Name: llm_generation_tracing_topic_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX llm_generation_tracing_topic_id_idx ON public.llm_generation_tracing USING btree (topic_id);


--
-- Name: llm_generation_tracing_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX llm_generation_tracing_user_id_idx ON public.llm_generation_tracing USING btree (user_id);


--
-- Name: llm_generation_tracing_validation_failed_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX llm_generation_tracing_validation_failed_idx ON public.llm_generation_tracing USING btree (validation_failed);


--
-- Name: llm_generation_tracing_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX llm_generation_tracing_workspace_id_idx ON public.llm_generation_tracing USING btree (workspace_id);


--
-- Name: meeting_minutes_document_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX meeting_minutes_document_id_idx ON public.meeting_minutes USING btree (document_id);


--
-- Name: meeting_minutes_meeting_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX meeting_minutes_meeting_id_unique ON public.meeting_minutes USING btree (meeting_id);


--
-- Name: meeting_segments_meeting_id_source_seq_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX meeting_segments_meeting_id_source_seq_unique ON public.meeting_segments USING btree (meeting_id, source, seq);


--
-- Name: meeting_segments_meeting_id_source_start_ms_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX meeting_segments_meeting_id_source_start_ms_idx ON public.meeting_segments USING btree (meeting_id, source, start_ms);


--
-- Name: meeting_segments_speaker_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX meeting_segments_speaker_id_idx ON public.meeting_segments USING btree (speaker_id);


--
-- Name: meeting_speakers_meeting_id_label_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX meeting_speakers_meeting_id_label_unique ON public.meeting_speakers USING btree (meeting_id, label);


--
-- Name: meetings_audio_file_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX meetings_audio_file_id_idx ON public.meetings USING btree (audio_file_id);


--
-- Name: meetings_user_id_workspace_id_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX meetings_user_id_workspace_id_created_at_idx ON public.meetings USING btree (user_id, workspace_id, created_at);


--
-- Name: meetings_workspace_id_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX meetings_workspace_id_created_at_idx ON public.meetings USING btree (workspace_id, created_at);


--
-- Name: message_chunks_message_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX message_chunks_message_id_idx ON public.message_chunks USING btree (message_id);


--
-- Name: message_chunks_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX message_chunks_user_id_idx ON public.message_chunks USING btree (user_id);


--
-- Name: message_chunks_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX message_chunks_workspace_id_idx ON public.message_chunks USING btree (workspace_id);


--
-- Name: message_client_id_user_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX message_client_id_user_unique ON public.messages USING btree (client_id, user_id);


--
-- Name: message_groups_client_id_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX message_groups_client_id_user_id_unique ON public.message_groups USING btree (client_id, user_id);


--
-- Name: message_groups_parent_group_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX message_groups_parent_group_id_idx ON public.message_groups USING btree (parent_group_id);


--
-- Name: message_groups_parent_message_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX message_groups_parent_message_id_idx ON public.message_groups USING btree (parent_message_id);


--
-- Name: message_groups_topic_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX message_groups_topic_id_idx ON public.message_groups USING btree (topic_id);


--
-- Name: message_groups_type_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX message_groups_type_idx ON public.message_groups USING btree (type);


--
-- Name: message_groups_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX message_groups_user_id_idx ON public.message_groups USING btree (user_id);


--
-- Name: message_groups_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX message_groups_workspace_id_idx ON public.message_groups USING btree (workspace_id);


--
-- Name: message_plugins_client_id_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX message_plugins_client_id_user_id_unique ON public.message_plugins USING btree (client_id, user_id);


--
-- Name: message_plugins_tool_call_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX message_plugins_tool_call_id_idx ON public.message_plugins USING btree (tool_call_id);


--
-- Name: message_plugins_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX message_plugins_user_id_idx ON public.message_plugins USING btree (user_id);


--
-- Name: message_plugins_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX message_plugins_workspace_id_idx ON public.message_plugins USING btree (workspace_id);


--
-- Name: message_queries_client_id_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX message_queries_client_id_user_id_unique ON public.message_queries USING btree (client_id, user_id);


--
-- Name: message_queries_embeddings_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX message_queries_embeddings_id_idx ON public.message_queries USING btree (embeddings_id);


--
-- Name: message_queries_message_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX message_queries_message_id_idx ON public.message_queries USING btree (message_id);


--
-- Name: message_queries_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX message_queries_user_id_idx ON public.message_queries USING btree (user_id);


--
-- Name: message_queries_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX message_queries_workspace_id_idx ON public.message_queries USING btree (workspace_id);


--
-- Name: message_query_chunks_message_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX message_query_chunks_message_id_idx ON public.message_query_chunks USING btree (id);


--
-- Name: message_query_chunks_query_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX message_query_chunks_query_id_idx ON public.message_query_chunks USING btree (query_id);


--
-- Name: message_query_chunks_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX message_query_chunks_user_id_idx ON public.message_query_chunks USING btree (user_id);


--
-- Name: message_query_chunks_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX message_query_chunks_workspace_id_idx ON public.message_query_chunks USING btree (workspace_id);


--
-- Name: message_translates_client_id_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX message_translates_client_id_user_id_unique ON public.message_translates USING btree (client_id, user_id);


--
-- Name: message_translates_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX message_translates_user_id_idx ON public.message_translates USING btree (user_id);


--
-- Name: message_translates_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX message_translates_workspace_id_idx ON public.message_translates USING btree (workspace_id);


--
-- Name: message_tts_client_id_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX message_tts_client_id_user_id_unique ON public.message_tts USING btree (client_id, user_id);


--
-- Name: message_tts_file_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX message_tts_file_id_idx ON public.message_tts USING btree (file_id);


--
-- Name: message_tts_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX message_tts_user_id_idx ON public.message_tts USING btree (user_id);


--
-- Name: message_tts_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX message_tts_workspace_id_idx ON public.message_tts USING btree (workspace_id);


--
-- Name: messages_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX messages_agent_id_idx ON public.messages USING btree (agent_id);


-- +goose StatementBegin
--
-- Name: messages_bm25_idx; Type: INDEX; Schema: public; Owner: -
--

DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_search') THEN
    EXECUTE $bm25$
CREATE INDEX messages_bm25_idx ON public.messages USING bm25 (id, content, summary, user_id, role) WITH (key_field=id, text_fields='{
          "content": {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "summary": {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "user_id": {"fast": true, "tokenizer": {"type": "keyword"}},
          "role":    {"fast": true, "tokenizer": {"type": "keyword"}}
        }')
    $bm25$;
  END IF;
END $$;
-- +goose StatementEnd



--
-- Name: messages_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX messages_created_at_idx ON public.messages USING btree (created_at);


--
-- Name: messages_files_message_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX messages_files_message_id_idx ON public.messages_files USING btree (message_id);


--
-- Name: messages_files_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX messages_files_user_id_idx ON public.messages_files USING btree (user_id);


--
-- Name: messages_files_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX messages_files_workspace_id_idx ON public.messages_files USING btree (workspace_id);


--
-- Name: messages_group_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX messages_group_id_idx ON public.messages USING btree (group_id);


--
-- Name: messages_message_group_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX messages_message_group_id_idx ON public.messages USING btree (message_group_id);


--
-- Name: messages_parent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX messages_parent_id_idx ON public.messages USING btree (parent_id);


--
-- Name: messages_quota_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX messages_quota_id_idx ON public.messages USING btree (quota_id);


--
-- Name: messages_session_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX messages_session_id_idx ON public.messages USING btree (session_id);


--
-- Name: messages_target_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX messages_target_id_idx ON public.messages USING btree (target_id) WHERE (target_id IS NOT NULL);


--
-- Name: messages_thread_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX messages_thread_id_idx ON public.messages USING btree (thread_id);


--
-- Name: messages_topic_id_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX messages_topic_id_created_at_idx ON public.messages USING btree (topic_id, created_at);


--
-- Name: messages_topic_id_updated_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX messages_topic_id_updated_at_idx ON public.messages USING btree (topic_id, updated_at);


--
-- Name: messages_usage_cost_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX messages_usage_cost_idx ON public.messages USING btree ((((usage ->> 'cost'::text))::numeric));


--
-- Name: messages_usage_total_tokens_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX messages_usage_total_tokens_idx ON public.messages USING btree ((((usage ->> 'totalTokens'::text))::numeric));


--
-- Name: messages_user_id_created_at_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX messages_user_id_created_at_id_idx ON public.messages USING btree (user_id, created_at, id) WHERE ((role)::text = ANY ((ARRAY['user'::character varying, 'assistant'::character varying])::text[]));


--
-- Name: messages_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX messages_user_id_idx ON public.messages USING btree (user_id);


--
-- Name: messages_user_id_topic_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX messages_user_id_topic_id_idx ON public.messages USING btree (user_id, topic_id);


--
-- Name: messages_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX messages_workspace_id_idx ON public.messages USING btree (workspace_id);


--
-- Name: messenger_account_links_active_agent_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX messenger_account_links_active_agent_idx ON public.messenger_account_links USING btree (active_agent_id);


--
-- Name: messenger_account_links_platform_tenant_application_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX messenger_account_links_platform_tenant_application_unique ON public.messenger_account_links USING btree (platform, tenant_id, application_id) WHERE (application_id IS NOT NULL);


--
-- Name: messenger_account_links_platform_tenant_user_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX messenger_account_links_platform_tenant_user_unique ON public.messenger_account_links USING btree (platform, tenant_id, platform_user_id);


--
-- Name: messenger_account_links_user_platform_tenant_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX messenger_account_links_user_platform_tenant_unique ON public.messenger_account_links USING btree (user_id, platform, tenant_id);


--
-- Name: messenger_account_links_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX messenger_account_links_workspace_id_idx ON public.messenger_account_links USING btree (workspace_id);


--
-- Name: messenger_installations_platform_app_tenant_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX messenger_installations_platform_app_tenant_unique ON public.messenger_installations USING btree (platform, application_id, tenant_id);


--
-- Name: messenger_installations_platform_tenant_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX messenger_installations_platform_tenant_idx ON public.messenger_installations USING btree (platform, tenant_id);


--
-- Name: messenger_installations_token_expires_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX messenger_installations_token_expires_at_idx ON public.messenger_installations USING btree (token_expires_at);


--
-- Name: metric_points_series_time_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX metric_points_series_time_idx ON public.metric_points USING btree (metric_id, observed_at);


--
-- Name: metric_points_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX metric_points_user_id_idx ON public.metric_points USING btree (user_id);


--
-- Name: metric_points_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX metric_points_workspace_id_idx ON public.metric_points USING btree (workspace_id);


--
-- Name: metrics_subject_key_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX metrics_subject_key_unique ON public.metrics USING btree (subject_type, subject_id, key);


--
-- Name: metrics_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX metrics_user_id_idx ON public.metrics USING btree (user_id);


--
-- Name: metrics_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX metrics_workspace_id_idx ON public.metrics USING btree (workspace_id);


--
-- Name: nextauth_accounts_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX nextauth_accounts_user_id_idx ON public.nextauth_accounts USING btree (user_id);


--
-- Name: nextauth_sessions_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX nextauth_sessions_user_id_idx ON public.nextauth_sessions USING btree (user_id);


--
-- Name: oidc_access_tokens_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX oidc_access_tokens_user_id_idx ON public.oidc_access_tokens USING btree (user_id);


--
-- Name: oidc_authorization_codes_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX oidc_authorization_codes_user_id_idx ON public.oidc_authorization_codes USING btree (user_id);


--
-- Name: oidc_clients_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX oidc_clients_user_id_idx ON public.oidc_clients USING btree (user_id);


--
-- Name: oidc_clients_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX oidc_clients_workspace_id_idx ON public.oidc_clients USING btree (workspace_id);


--
-- Name: oidc_device_codes_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX oidc_device_codes_user_id_idx ON public.oidc_device_codes USING btree (user_id);


--
-- Name: oidc_grants_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX oidc_grants_user_id_idx ON public.oidc_grants USING btree (user_id);


--
-- Name: oidc_refresh_tokens_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX oidc_refresh_tokens_user_id_idx ON public.oidc_refresh_tokens USING btree (user_id);


--
-- Name: oidc_sessions_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX oidc_sessions_user_id_idx ON public.oidc_sessions USING btree (user_id);


--
-- Name: passkey_credential_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX passkey_credential_id_unique ON public.passkey USING btree ("credentialID");


--
-- Name: passkey_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX passkey_user_id_idx ON public.passkey USING btree ("userId");


--
-- Name: project_agents_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX project_agents_agent_id_idx ON public.project_agents USING btree (agent_id);


--
-- Name: project_agents_project_id_agent_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX project_agents_project_id_agent_id_unique ON public.project_agents USING btree (project_id, agent_id);


--
-- Name: project_agents_project_id_sort_order_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX project_agents_project_id_sort_order_idx ON public.project_agents USING btree (project_id, sort_order);


--
-- Name: project_agents_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX project_agents_workspace_id_idx ON public.project_agents USING btree (workspace_id);


--
-- Name: project_chat_groups_chat_group_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX project_chat_groups_chat_group_id_idx ON public.project_chat_groups USING btree (chat_group_id);


--
-- Name: project_chat_groups_project_id_chat_group_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX project_chat_groups_project_id_chat_group_id_unique ON public.project_chat_groups USING btree (project_id, chat_group_id);


--
-- Name: project_chat_groups_project_id_sort_order_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX project_chat_groups_project_id_sort_order_idx ON public.project_chat_groups USING btree (project_id, sort_order);


--
-- Name: project_chat_groups_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX project_chat_groups_workspace_id_idx ON public.project_chat_groups USING btree (workspace_id);


--
-- Name: project_completion_reviews_project_id_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX project_completion_reviews_project_id_created_at_idx ON public.project_completion_reviews USING btree (project_id, created_at);


--
-- Name: project_completion_reviews_project_id_round_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX project_completion_reviews_project_id_round_unique ON public.project_completion_reviews USING btree (project_id, round);


--
-- Name: project_completion_reviews_reviewer_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX project_completion_reviews_reviewer_user_id_idx ON public.project_completion_reviews USING btree (reviewer_user_id);


--
-- Name: project_completion_reviews_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX project_completion_reviews_workspace_id_idx ON public.project_completion_reviews USING btree (workspace_id);


--
-- Name: project_environments_added_by_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX project_environments_added_by_user_id_idx ON public.project_environments USING btree (added_by_user_id);


--
-- Name: project_environments_default_instance_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX project_environments_default_instance_id_idx ON public.project_environments USING btree (default_instance_id);


--
-- Name: project_environments_environment_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX project_environments_environment_id_idx ON public.project_environments USING btree (environment_id);


--
-- Name: project_environments_project_default_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX project_environments_project_default_unique ON public.project_environments USING btree (project_id) WHERE (is_default = true);


--
-- Name: project_environments_project_environment_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX project_environments_project_environment_unique ON public.project_environments USING btree (project_id, environment_id);


--
-- Name: project_environments_project_sort_order_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX project_environments_project_sort_order_idx ON public.project_environments USING btree (project_id, sort_order);


--
-- Name: project_environments_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX project_environments_workspace_id_idx ON public.project_environments USING btree (workspace_id);


--
-- Name: project_knowledge_bases_knowledge_base_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX project_knowledge_bases_knowledge_base_id_idx ON public.project_knowledge_bases USING btree (knowledge_base_id);


--
-- Name: project_knowledge_bases_project_id_knowledge_base_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX project_knowledge_bases_project_id_knowledge_base_id_unique ON public.project_knowledge_bases USING btree (project_id, knowledge_base_id);


--
-- Name: project_knowledge_bases_project_id_sort_order_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX project_knowledge_bases_project_id_sort_order_idx ON public.project_knowledge_bases USING btree (project_id, sort_order);


--
-- Name: project_knowledge_bases_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX project_knowledge_bases_workspace_id_idx ON public.project_knowledge_bases USING btree (workspace_id);


--
-- Name: project_members_project_user_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX project_members_project_user_unique ON public.project_members USING btree (project_id, user_id);


--
-- Name: project_members_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX project_members_user_id_idx ON public.project_members USING btree (user_id);


--
-- Name: project_members_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX project_members_workspace_id_idx ON public.project_members USING btree (workspace_id);


--
-- Name: project_sites_project_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX project_sites_project_id_idx ON public.project_sites USING btree (project_id);


--
-- Name: project_sites_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX project_sites_workspace_id_idx ON public.project_sites USING btree (workspace_id);


--
-- Name: project_working_directories_device_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX project_working_directories_device_id_idx ON public.project_working_directories USING btree (device_id);


--
-- Name: project_working_directories_project_device_path_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX project_working_directories_project_device_path_unique ON public.project_working_directories USING btree (project_id, device_id, path);


--
-- Name: project_working_directories_project_primary_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX project_working_directories_project_primary_unique ON public.project_working_directories USING btree (project_id) WHERE (is_primary = true);


--
-- Name: project_working_directories_project_sort_order_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX project_working_directories_project_sort_order_idx ON public.project_working_directories USING btree (project_id, sort_order);


--
-- Name: project_working_directories_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX project_working_directories_workspace_id_idx ON public.project_working_directories USING btree (workspace_id);


--
-- Name: project_works_project_id_sort_order_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX project_works_project_id_sort_order_idx ON public.project_works USING btree (project_id, sort_order);


--
-- Name: project_works_project_id_work_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX project_works_project_id_work_id_unique ON public.project_works USING btree (project_id, work_id);


--
-- Name: project_works_work_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX project_works_work_id_idx ON public.project_works USING btree (work_id);


--
-- Name: project_works_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX project_works_workspace_id_idx ON public.project_works USING btree (workspace_id);


--
-- Name: projects_coordinator_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX projects_coordinator_agent_id_idx ON public.projects USING btree (coordinator_agent_id);


--
-- Name: projects_identifier_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX projects_identifier_user_id_unique ON public.projects USING btree (identifier, user_id) WHERE (workspace_id IS NULL);


--
-- Name: projects_identifier_workspace_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX projects_identifier_workspace_id_unique ON public.projects USING btree (workspace_id, identifier) WHERE (workspace_id IS NOT NULL);


--
-- Name: projects_slug_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX projects_slug_user_id_unique ON public.projects USING btree (slug, user_id) WHERE (workspace_id IS NULL);


--
-- Name: projects_slug_workspace_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX projects_slug_workspace_id_unique ON public.projects USING btree (workspace_id, slug) WHERE (workspace_id IS NOT NULL);


--
-- Name: projects_status_updated_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX projects_status_updated_at_idx ON public.projects USING btree (status, updated_at);


--
-- Name: projects_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX projects_user_id_idx ON public.projects USING btree (user_id);


--
-- Name: projects_user_id_sort_order_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX projects_user_id_sort_order_idx ON public.projects USING btree (user_id, sort_order);


--
-- Name: projects_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX projects_workspace_id_idx ON public.projects USING btree (workspace_id);


--
-- Name: projects_workspace_id_sort_order_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX projects_workspace_id_sort_order_idx ON public.projects USING btree (workspace_id, sort_order);


--
-- Name: projects_workspace_visibility_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX projects_workspace_visibility_idx ON public.projects USING btree (workspace_id, visibility, user_id);


--
-- Name: rag_eval_dataset_records_dataset_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX rag_eval_dataset_records_dataset_id_idx ON public.rag_eval_dataset_records USING btree (dataset_id);


--
-- Name: rag_eval_dataset_records_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX rag_eval_dataset_records_user_id_idx ON public.rag_eval_dataset_records USING btree (user_id);


--
-- Name: rag_eval_dataset_records_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX rag_eval_dataset_records_workspace_id_idx ON public.rag_eval_dataset_records USING btree (workspace_id);


--
-- Name: rag_eval_datasets_knowledge_base_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX rag_eval_datasets_knowledge_base_id_idx ON public.rag_eval_datasets USING btree (knowledge_base_id);


--
-- Name: rag_eval_datasets_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX rag_eval_datasets_user_id_idx ON public.rag_eval_datasets USING btree (user_id);


--
-- Name: rag_eval_datasets_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX rag_eval_datasets_workspace_id_idx ON public.rag_eval_datasets USING btree (workspace_id);


--
-- Name: rag_eval_evaluation_records_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX rag_eval_evaluation_records_user_id_idx ON public.rag_eval_evaluation_records USING btree (user_id);


--
-- Name: rag_eval_evaluation_records_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX rag_eval_evaluation_records_workspace_id_idx ON public.rag_eval_evaluation_records USING btree (workspace_id);


--
-- Name: rag_eval_evaluations_dataset_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX rag_eval_evaluations_dataset_id_idx ON public.rag_eval_evaluations USING btree (dataset_id);


--
-- Name: rag_eval_evaluations_knowledge_base_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX rag_eval_evaluations_knowledge_base_id_idx ON public.rag_eval_evaluations USING btree (knowledge_base_id);


--
-- Name: rag_eval_evaluations_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX rag_eval_evaluations_user_id_idx ON public.rag_eval_evaluations USING btree (user_id);


--
-- Name: rag_eval_evaluations_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX rag_eval_evaluations_workspace_id_idx ON public.rag_eval_evaluations USING btree (workspace_id);


--
-- Name: rbac_role_permissions_permission_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX rbac_role_permissions_permission_id_idx ON public.rbac_role_permissions USING btree (permission_id);


--
-- Name: rbac_role_permissions_role_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX rbac_role_permissions_role_id_idx ON public.rbac_role_permissions USING btree (role_id);


--
-- Name: rbac_roles_name_workspace_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX rbac_roles_name_workspace_unique ON public.rbac_roles USING btree (name, COALESCE(workspace_id, ''::text));


--
-- Name: rbac_roles_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX rbac_roles_workspace_id_idx ON public.rbac_roles USING btree (workspace_id);


--
-- Name: rbac_user_roles_role_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX rbac_user_roles_role_id_idx ON public.rbac_user_roles USING btree (role_id);


--
-- Name: rbac_user_roles_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX rbac_user_roles_user_id_idx ON public.rbac_user_roles USING btree (user_id);


--
-- Name: rbac_user_roles_user_role_scope_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX rbac_user_roles_user_role_scope_unique ON public.rbac_user_roles USING btree (user_id, role_id, COALESCE(workspace_id, ''::text));


--
-- Name: rbac_user_roles_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX rbac_user_roles_workspace_id_idx ON public.rbac_user_roles USING btree (workspace_id);


--
-- Name: resource_permissions_created_by_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX resource_permissions_created_by_idx ON public.resource_permissions USING btree (created_by);


--
-- Name: resource_permissions_resource_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX resource_permissions_resource_idx ON public.resource_permissions USING btree (resource_type, resource_id);


--
-- Name: resource_permissions_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX resource_permissions_user_id_idx ON public.resource_permissions USING btree (user_id);


--
-- Name: resource_permissions_workspace_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX resource_permissions_workspace_idx ON public.resource_permissions USING btree (workspace_id);


--
-- Name: resource_permissions_workspace_resource_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX resource_permissions_workspace_resource_unique ON public.resource_permissions USING btree (workspace_id, resource_type, resource_id) WHERE (user_id IS NULL);


--
-- Name: resource_permissions_workspace_resource_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX resource_permissions_workspace_resource_user_id_unique ON public.resource_permissions USING btree (workspace_id, resource_type, resource_id, user_id) WHERE (user_id IS NOT NULL);


--
-- Name: resource_permissions_workspace_user_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX resource_permissions_workspace_user_idx ON public.resource_permissions USING btree (workspace_id, user_id);


--
-- Name: resource_transfer_requests_pending_resource_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX resource_transfer_requests_pending_resource_unique ON public.resource_transfer_requests USING btree (resource_type, resource_id) WHERE ((status = 'pending'::text) AND (recipient_id IS NOT NULL));


--
-- Name: resource_transfer_requests_recipient_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX resource_transfer_requests_recipient_idx ON public.resource_transfer_requests USING btree (recipient_id, status);


--
-- Name: resource_transfer_requests_workspace_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX resource_transfer_requests_workspace_idx ON public.resource_transfer_requests USING btree (workspace_id);


--
-- Name: scm_change_requests_acceptance_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX scm_change_requests_acceptance_id_idx ON public.scm_change_requests USING btree (acceptance_id);


--
-- Name: scm_change_requests_head_sha_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX scm_change_requests_head_sha_idx ON public.scm_change_requests USING btree (head_sha);


--
-- Name: scm_change_requests_installation_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX scm_change_requests_installation_id_idx ON public.scm_change_requests USING btree (installation_id);


--
-- Name: scm_change_requests_provider_repo_number_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX scm_change_requests_provider_repo_number_unique ON public.scm_change_requests USING btree (provider, repo_full_name, number);


--
-- Name: scm_change_requests_task_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX scm_change_requests_task_id_idx ON public.scm_change_requests USING btree (task_id) WHERE (task_id IS NOT NULL);


--
-- Name: scm_change_requests_topic_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX scm_change_requests_topic_id_idx ON public.scm_change_requests USING btree (topic_id);


--
-- Name: scm_change_requests_user_updated_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX scm_change_requests_user_updated_at_idx ON public.scm_change_requests USING btree (user_id, updated_at);


--
-- Name: scm_change_requests_work_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX scm_change_requests_work_id_idx ON public.scm_change_requests USING btree (work_id);


--
-- Name: scm_change_requests_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX scm_change_requests_workspace_id_idx ON public.scm_change_requests USING btree (workspace_id);


--
-- Name: scm_identities_provider_external_user_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX scm_identities_provider_external_user_unique ON public.scm_identities USING btree (provider, external_user_id);


--
-- Name: scm_identities_provider_user_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX scm_identities_provider_user_unique ON public.scm_identities USING btree (provider, user_id);


--
-- Name: scm_identities_token_expires_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX scm_identities_token_expires_at_idx ON public.scm_identities USING btree (token_expires_at);


--
-- Name: scm_installations_provider_account_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX scm_installations_provider_account_idx ON public.scm_installations USING btree (provider, account_login);


--
-- Name: scm_installations_provider_installation_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX scm_installations_provider_installation_unique ON public.scm_installations USING btree (provider, installation_id);


--
-- Name: scm_installations_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX scm_installations_user_id_idx ON public.scm_installations USING btree (user_id);


--
-- Name: scm_installations_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX scm_installations_workspace_id_idx ON public.scm_installations USING btree (workspace_id);


--
-- Name: scm_webhook_deliveries_provider_delivery_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX scm_webhook_deliveries_provider_delivery_unique ON public.scm_webhook_deliveries USING btree (provider, delivery_id);


--
-- Name: scm_webhook_deliveries_received_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX scm_webhook_deliveries_received_at_idx ON public.scm_webhook_deliveries USING btree (received_at);


--
-- Name: session_groups_client_id_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX session_groups_client_id_user_id_unique ON public.session_groups USING btree (client_id, user_id);


--
-- Name: session_groups_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX session_groups_user_id_idx ON public.session_groups USING btree (user_id);


--
-- Name: session_groups_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX session_groups_workspace_id_idx ON public.session_groups USING btree (workspace_id);


--
-- Name: session_groups_workspace_visibility_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX session_groups_workspace_visibility_idx ON public.session_groups USING btree (workspace_id, visibility, user_id);


--
-- Name: sessions_client_id_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX sessions_client_id_user_id_unique ON public.sessions USING btree (client_id, user_id);


--
-- Name: sessions_group_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX sessions_group_id_idx ON public.sessions USING btree (group_id);


--
-- Name: sessions_id_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX sessions_id_user_id_idx ON public.sessions USING btree (id, user_id);


--
-- Name: sessions_slug_workspace_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX sessions_slug_workspace_id_unique ON public.sessions USING btree (workspace_id, slug) WHERE (workspace_id IS NOT NULL);


--
-- Name: sessions_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX sessions_user_id_idx ON public.sessions USING btree (user_id);


--
-- Name: sessions_user_id_updated_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX sessions_user_id_updated_at_idx ON public.sessions USING btree (user_id, updated_at);


--
-- Name: sessions_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX sessions_workspace_id_idx ON public.sessions USING btree (workspace_id);


--
-- Name: signal_decision_labels_decision_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX signal_decision_labels_decision_created_at_idx ON public.signal_decision_labels USING btree (decision_id, created_at);


--
-- Name: signal_decisions_agent_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX signal_decisions_agent_created_at_idx ON public.signal_decisions USING btree (agent_id, created_at);


--
-- Name: signal_decisions_signal_agent_pipeline_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX signal_decisions_signal_agent_pipeline_unique ON public.signal_decisions USING btree (signal_id, agent_id, pipeline_version);


--
-- Name: signal_decisions_signal_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX signal_decisions_signal_id_idx ON public.signal_decisions USING btree (signal_id);


--
-- Name: signal_decisions_topic_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX signal_decisions_topic_id_idx ON public.signal_decisions USING btree (topic_id) WHERE (topic_id IS NOT NULL);


--
-- Name: signal_decisions_user_scope_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX signal_decisions_user_scope_created_at_idx ON public.signal_decisions USING btree (user_id, scope_key, created_at);


--
-- Name: signals_account_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX signals_account_created_at_idx ON public.signals USING btree (account_id, created_at);


--
-- Name: signals_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX signals_agent_id_idx ON public.signals USING btree (agent_id) WHERE (agent_id IS NOT NULL);


--
-- Name: signals_payload_unpurged_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX signals_payload_unpurged_created_at_idx ON public.signals USING btree (created_at) WHERE (payload_purged_at IS NULL);


--
-- Name: signals_source_external_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX signals_source_external_id_unique ON public.signals USING btree (source, external_id);


--
-- Name: signals_status_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX signals_status_created_at_idx ON public.signals USING btree (status, created_at);


--
-- Name: signals_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX signals_user_id_idx ON public.signals USING btree (user_id);


--
-- Name: signals_user_scope_source_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX signals_user_scope_source_created_at_idx ON public.signals USING btree (user_id, scope_key, source, created_at);


--
-- Name: slug_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX slug_user_id_unique ON public.sessions USING btree (slug, user_id) WHERE (workspace_id IS NULL);


--
-- Name: system_bot_providers_platform_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX system_bot_providers_platform_unique ON public.system_bot_providers USING btree (platform);


--
-- Name: task_activities_actor_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_activities_actor_agent_id_idx ON public.task_activities USING btree (actor_agent_id) WHERE (actor_agent_id IS NOT NULL);


--
-- Name: task_activities_task_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_activities_task_id_idx ON public.task_activities USING btree (task_id);


--
-- Name: task_activities_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_activities_user_id_idx ON public.task_activities USING btree (user_id);


--
-- Name: task_activities_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_activities_workspace_id_idx ON public.task_activities USING btree (workspace_id);


--
-- Name: task_activities_workspace_visibility_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_activities_workspace_visibility_idx ON public.task_activities USING btree (workspace_id, visibility, user_id);


--
-- Name: task_comments_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_comments_agent_id_idx ON public.task_comments USING btree (author_agent_id);


--
-- Name: task_comments_author_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_comments_author_user_id_idx ON public.task_comments USING btree (author_user_id);


--
-- Name: task_comments_brief_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_comments_brief_id_idx ON public.task_comments USING btree (brief_id);


--
-- Name: task_comments_task_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_comments_task_id_idx ON public.task_comments USING btree (task_id);


--
-- Name: task_comments_topic_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_comments_topic_id_idx ON public.task_comments USING btree (topic_id);


--
-- Name: task_comments_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_comments_user_id_idx ON public.task_comments USING btree (user_id);


--
-- Name: task_comments_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_comments_workspace_id_idx ON public.task_comments USING btree (workspace_id);


--
-- Name: task_comments_workspace_visibility_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_comments_workspace_visibility_idx ON public.task_comments USING btree (workspace_id, visibility, user_id);


--
-- Name: task_dependencies_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_dependencies_workspace_id_idx ON public.task_dependencies USING btree (workspace_id);


--
-- Name: task_deps_depends_on_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_deps_depends_on_id_idx ON public.task_dependencies USING btree (depends_on_id);


--
-- Name: task_deps_task_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_deps_task_id_idx ON public.task_dependencies USING btree (task_id);


--
-- Name: task_deps_unique_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX task_deps_unique_idx ON public.task_dependencies USING btree (task_id, depends_on_id);


--
-- Name: task_deps_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_deps_user_id_idx ON public.task_dependencies USING btree (user_id);


--
-- Name: task_deps_workspace_visibility_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_deps_workspace_visibility_idx ON public.task_dependencies USING btree (workspace_id, visibility, user_id);


--
-- Name: task_docs_document_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_docs_document_id_idx ON public.task_documents USING btree (document_id);


--
-- Name: task_docs_task_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_docs_task_id_idx ON public.task_documents USING btree (task_id);


--
-- Name: task_docs_unique_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX task_docs_unique_idx ON public.task_documents USING btree (task_id, document_id);


--
-- Name: task_docs_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_docs_user_id_idx ON public.task_documents USING btree (user_id);


--
-- Name: task_docs_workspace_visibility_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_docs_workspace_visibility_idx ON public.task_documents USING btree (workspace_id, visibility, user_id);


--
-- Name: task_documents_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_documents_workspace_id_idx ON public.task_documents USING btree (workspace_id);


--
-- Name: task_external_links_container_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_external_links_container_idx ON public.task_external_links USING btree (provider, external_container_id);


--
-- Name: task_external_links_personal_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX task_external_links_personal_unique ON public.task_external_links USING btree (user_id, provider, external_id) WHERE (workspace_id IS NULL);


--
-- Name: task_external_links_task_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX task_external_links_task_id_unique ON public.task_external_links USING btree (task_id);


--
-- Name: task_external_links_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_external_links_user_id_idx ON public.task_external_links USING btree (user_id);


--
-- Name: task_external_links_workspace_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX task_external_links_workspace_unique ON public.task_external_links USING btree (workspace_id, provider, external_id) WHERE (workspace_id IS NOT NULL);


--
-- Name: task_label_links_label_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_label_links_label_id_idx ON public.task_label_links USING btree (label_id);


--
-- Name: task_label_links_task_id_label_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX task_label_links_task_id_label_id_unique ON public.task_label_links USING btree (task_id, label_id);


--
-- Name: task_label_links_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_label_links_user_id_idx ON public.task_label_links USING btree (user_id);


--
-- Name: task_label_links_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_label_links_workspace_id_idx ON public.task_label_links USING btree (workspace_id);


--
-- Name: task_labels_parent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_labels_parent_id_idx ON public.task_labels USING btree (parent_id);


--
-- Name: task_labels_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_labels_user_id_idx ON public.task_labels USING btree (user_id);


--
-- Name: task_labels_user_id_name_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX task_labels_user_id_name_unique ON public.task_labels USING btree (user_id, lower(name)) WHERE (workspace_id IS NULL);


--
-- Name: task_labels_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_labels_workspace_id_idx ON public.task_labels USING btree (workspace_id);


--
-- Name: task_labels_workspace_id_name_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX task_labels_workspace_id_name_unique ON public.task_labels USING btree (workspace_id, lower(name)) WHERE (workspace_id IS NOT NULL);


--
-- Name: task_topics_running_operation_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_topics_running_operation_id_idx ON public.task_topics USING btree (operation_id) WHERE (status = 'running'::text);


--
-- Name: task_topics_status_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_topics_status_idx ON public.task_topics USING btree (task_id, status);


--
-- Name: task_topics_task_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_topics_task_id_idx ON public.task_topics USING btree (task_id);


--
-- Name: task_topics_topic_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_topics_topic_id_idx ON public.task_topics USING btree (topic_id);


--
-- Name: task_topics_unique_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX task_topics_unique_idx ON public.task_topics USING btree (task_id, topic_id);


--
-- Name: task_topics_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_topics_user_id_idx ON public.task_topics USING btree (user_id);


--
-- Name: task_topics_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_topics_workspace_id_idx ON public.task_topics USING btree (workspace_id);


--
-- Name: task_topics_workspace_visibility_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX task_topics_workspace_visibility_idx ON public.task_topics USING btree (workspace_id, visibility, user_id);


--
-- Name: tasks_assignee_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX tasks_assignee_agent_id_idx ON public.tasks USING btree (assignee_agent_id);


--
-- Name: tasks_assignee_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX tasks_assignee_user_id_idx ON public.tasks USING btree (assignee_user_id);


--
-- Name: tasks_automation_mode_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX tasks_automation_mode_idx ON public.tasks USING btree (automation_mode);


--
-- Name: tasks_created_by_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX tasks_created_by_agent_id_idx ON public.tasks USING btree (created_by_agent_id);


--
-- Name: tasks_created_by_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX tasks_created_by_user_id_idx ON public.tasks USING btree (created_by_user_id);


--
-- Name: tasks_current_topic_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX tasks_current_topic_id_idx ON public.tasks USING btree (current_topic_id) WHERE (current_topic_id IS NOT NULL);


--
-- Name: tasks_heartbeat_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX tasks_heartbeat_idx ON public.tasks USING btree (status, last_heartbeat_at);


--
-- Name: tasks_identifier_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX tasks_identifier_idx ON public.tasks USING btree (identifier, created_by_user_id) WHERE (workspace_id IS NULL);


--
-- Name: tasks_identifier_workspace_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX tasks_identifier_workspace_id_unique ON public.tasks USING btree (workspace_id, identifier) WHERE (workspace_id IS NOT NULL);


--
-- Name: tasks_parent_task_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX tasks_parent_task_id_idx ON public.tasks USING btree (parent_task_id);


--
-- Name: tasks_priority_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX tasks_priority_idx ON public.tasks USING btree (priority);


--
-- Name: tasks_project_id_status_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX tasks_project_id_status_idx ON public.tasks USING btree (project_id, status);


--
-- Name: tasks_status_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX tasks_status_idx ON public.tasks USING btree (status);


--
-- Name: tasks_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX tasks_workspace_id_idx ON public.tasks USING btree (workspace_id);


--
-- Name: tasks_workspace_visibility_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX tasks_workspace_visibility_idx ON public.tasks USING btree (workspace_id, visibility, created_by_user_id);


--
-- Name: threads_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX threads_agent_id_idx ON public.threads USING btree (agent_id);


--
-- Name: threads_client_id_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX threads_client_id_user_id_unique ON public.threads USING btree (client_id, user_id);


--
-- Name: threads_group_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX threads_group_id_idx ON public.threads USING btree (group_id);


--
-- Name: threads_parent_thread_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX threads_parent_thread_id_idx ON public.threads USING btree (parent_thread_id);


--
-- Name: threads_topic_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX threads_topic_id_idx ON public.threads USING btree (topic_id);


--
-- Name: threads_type_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX threads_type_idx ON public.threads USING btree (type);


--
-- Name: threads_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX threads_user_id_idx ON public.threads USING btree (user_id);


--
-- Name: threads_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX threads_workspace_id_idx ON public.threads USING btree (workspace_id);


--
-- Name: topic_analyses_topic_version_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX topic_analyses_topic_version_unique ON public.topic_analyses USING btree (topic_id, taxonomy_version);


--
-- Name: topic_analyses_user_id_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topic_analyses_user_id_created_at_idx ON public.topic_analyses USING btree (user_id, created_at);


--
-- Name: topic_analyses_version_category_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topic_analyses_version_category_idx ON public.topic_analyses USING btree (taxonomy_version, category);


--
-- Name: topic_analyses_workspace_id_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topic_analyses_workspace_id_created_at_idx ON public.topic_analyses USING btree (workspace_id, created_at) WHERE (workspace_id IS NOT NULL);


--
-- Name: topic_comment_mentions_comment_id_mentioned_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX topic_comment_mentions_comment_id_mentioned_user_id_unique ON public.topic_comment_mentions USING btree (comment_id, mentioned_user_id);


--
-- Name: topic_comment_mentions_mentioned_user_id_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topic_comment_mentions_mentioned_user_id_created_at_idx ON public.topic_comment_mentions USING btree (mentioned_user_id, created_at);


--
-- Name: topic_comment_mentions_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topic_comment_mentions_workspace_id_idx ON public.topic_comment_mentions USING btree (workspace_id);


--
-- Name: topic_comments_author_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topic_comments_author_user_id_idx ON public.topic_comments USING btree (author_user_id);


--
-- Name: topic_comments_message_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topic_comments_message_id_idx ON public.topic_comments USING btree (message_id);


--
-- Name: topic_comments_moderated_by_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topic_comments_moderated_by_user_id_idx ON public.topic_comments USING btree (moderated_by_user_id);


--
-- Name: topic_comments_moderation_expires_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topic_comments_moderation_expires_at_idx ON public.topic_comments USING btree (moderation_expires_at);


--
-- Name: topic_comments_parent_comment_id_created_at_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topic_comments_parent_comment_id_created_at_id_idx ON public.topic_comments USING btree (parent_comment_id, created_at, id);


--
-- Name: topic_comments_topic_id_author_user_id_client_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX topic_comments_topic_id_author_user_id_client_id_unique ON public.topic_comments USING btree (topic_id, author_user_id, client_id);


--
-- Name: topic_comments_topic_id_created_at_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topic_comments_topic_id_created_at_id_idx ON public.topic_comments USING btree (topic_id, created_at, id);


--
-- Name: topic_comments_topic_id_message_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topic_comments_topic_id_message_id_idx ON public.topic_comments USING btree (topic_id, message_id);


--
-- Name: topic_comments_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topic_comments_workspace_id_idx ON public.topic_comments USING btree (workspace_id);


--
-- Name: topic_documents_document_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topic_documents_document_id_idx ON public.topic_documents USING btree (document_id);


--
-- Name: topic_documents_topic_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topic_documents_topic_id_idx ON public.topic_documents USING btree (topic_id);


--
-- Name: topic_documents_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topic_documents_user_id_idx ON public.topic_documents USING btree (user_id);


--
-- Name: topic_documents_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topic_documents_workspace_id_idx ON public.topic_documents USING btree (workspace_id);


--
-- Name: topic_shares_topic_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX topic_shares_topic_id_unique ON public.topic_shares USING btree (topic_id);


--
-- Name: topic_shares_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topic_shares_user_id_idx ON public.topic_shares USING btree (user_id);


--
-- Name: topic_shares_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topic_shares_workspace_id_idx ON public.topic_shares USING btree (workspace_id);


--
-- Name: topics_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topics_agent_id_idx ON public.topics USING btree (agent_id);


-- +goose StatementBegin
--
-- Name: topics_bm25_idx; Type: INDEX; Schema: public; Owner: -
--

DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_search') THEN
    EXECUTE $bm25$
CREATE INDEX topics_bm25_idx ON public.topics USING bm25 (id, title, content, description, user_id) WITH (key_field=id, text_fields='{
          "title":       {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "content":     {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "description": {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "user_id":     {"fast": true, "tokenizer": {"type": "keyword"}}
        }')
    $bm25$;
  END IF;
END $$;
-- +goose StatementEnd



--
-- Name: topics_client_id_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX topics_client_id_user_id_unique ON public.topics USING btree (client_id, user_id);


--
-- Name: topics_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topics_created_at_idx ON public.topics USING btree (created_at);


--
-- Name: topics_extract_status_gin_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topics_extract_status_gin_idx ON public.topics USING gin (((metadata -> 'userMemoryExtractStatus'::text)) jsonb_path_ops);


--
-- Name: topics_group_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topics_group_id_idx ON public.topics USING btree (group_id);


--
-- Name: topics_id_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topics_id_user_id_idx ON public.topics USING btree (id, user_id);


--
-- Name: topics_model_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topics_model_idx ON public.topics USING btree (model);


--
-- Name: topics_project_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topics_project_id_idx ON public.topics USING btree (project_id) WHERE (project_id IS NOT NULL);


--
-- Name: topics_project_working_directory_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topics_project_working_directory_id_idx ON public.topics USING btree (project_working_directory_id) WHERE (project_working_directory_id IS NOT NULL);


--
-- Name: topics_provider_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topics_provider_idx ON public.topics USING btree (provider);


--
-- Name: topics_sender_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topics_sender_id_idx ON public.topics USING btree (sender_id);


--
-- Name: topics_session_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topics_session_id_idx ON public.topics USING btree (session_id);


--
-- Name: topics_status_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topics_status_idx ON public.topics USING btree (status);


--
-- Name: topics_trigger_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topics_trigger_idx ON public.topics USING btree (trigger);


--
-- Name: topics_user_id_completed_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topics_user_id_completed_at_idx ON public.topics USING btree (user_id, completed_at);


--
-- Name: topics_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topics_user_id_idx ON public.topics USING btree (user_id);


--
-- Name: topics_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX topics_workspace_id_idx ON public.topics USING btree (workspace_id);


--
-- Name: trash_items_deleted_by_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX trash_items_deleted_by_user_id_idx ON public.trash_items USING btree (deleted_by_user_id);


--
-- Name: trash_items_expires_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX trash_items_expires_at_idx ON public.trash_items USING btree (expires_at) WHERE (root_id IS NULL);


--
-- Name: trash_items_personal_listing_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX trash_items_personal_listing_idx ON public.trash_items USING btree (user_id, deleted_at) WHERE ((root_id IS NULL) AND (workspace_id IS NULL));


--
-- Name: trash_items_resource_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX trash_items_resource_unique ON public.trash_items USING btree (resource_type, resource_id);


--
-- Name: trash_items_root_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX trash_items_root_id_idx ON public.trash_items USING btree (root_id);


--
-- Name: trash_items_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX trash_items_user_id_idx ON public.trash_items USING btree (user_id);


--
-- Name: trash_items_workspace_listing_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX trash_items_workspace_listing_idx ON public.trash_items USING btree (workspace_id, deleted_at) WHERE ((root_id IS NULL) AND (workspace_id IS NOT NULL));


--
-- Name: two_factor_secret_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX two_factor_secret_idx ON public.two_factor USING btree (secret);


--
-- Name: two_factor_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX two_factor_user_id_idx ON public.two_factor USING btree (user_id);


--
-- Name: unstructured_chunks_client_id_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX unstructured_chunks_client_id_user_id_unique ON public.unstructured_chunks USING btree (client_id, user_id);


--
-- Name: unstructured_chunks_composite_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX unstructured_chunks_composite_id_idx ON public.unstructured_chunks USING btree (composite_id);


--
-- Name: unstructured_chunks_file_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX unstructured_chunks_file_id_idx ON public.unstructured_chunks USING btree (file_id);


--
-- Name: unstructured_chunks_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX unstructured_chunks_user_id_idx ON public.unstructured_chunks USING btree (user_id);


--
-- Name: unstructured_chunks_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX unstructured_chunks_workspace_id_idx ON public.unstructured_chunks USING btree (workspace_id);


--
-- Name: user_connector_tools_connector_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_connector_tools_connector_id_idx ON public.user_connector_tools USING btree (user_connector_id);


--
-- Name: user_connector_tools_connector_tool_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX user_connector_tools_connector_tool_unique ON public.user_connector_tools USING btree (user_connector_id, tool_name);


--
-- Name: user_connector_tools_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_connector_tools_user_id_idx ON public.user_connector_tools USING btree (user_id);


--
-- Name: user_connector_tools_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_connector_tools_workspace_id_idx ON public.user_connector_tools USING btree (workspace_id);


--
-- Name: user_connectors_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_connectors_agent_id_idx ON public.user_connectors USING btree (agent_id);


--
-- Name: user_connectors_agent_identifier_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_connectors_agent_identifier_idx ON public.user_connectors USING btree (agent_id, identifier) WHERE (agent_id IS NOT NULL);


--
-- Name: user_connectors_personal_identifier_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_connectors_personal_identifier_idx ON public.user_connectors USING btree (user_id, identifier) WHERE ((workspace_id IS NULL) AND (agent_id IS NULL));


--
-- Name: user_connectors_token_expires_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_connectors_token_expires_at_idx ON public.user_connectors USING btree (token_expires_at);


--
-- Name: user_connectors_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_connectors_user_id_idx ON public.user_connectors USING btree (user_id);


--
-- Name: user_connectors_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_connectors_workspace_id_idx ON public.user_connectors USING btree (workspace_id);


--
-- Name: user_connectors_workspace_identifier_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_connectors_workspace_identifier_idx ON public.user_connectors USING btree (user_id, workspace_id, identifier) WHERE ((workspace_id IS NOT NULL) AND (agent_id IS NULL));


--
-- Name: user_contact_requests_addressee_status_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_contact_requests_addressee_status_idx ON public.user_contact_requests USING btree (addressee_id, status);


--
-- Name: user_contact_requests_pending_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX user_contact_requests_pending_unique ON public.user_contact_requests USING btree (requester_id, addressee_id) WHERE ((status = 'pending'::text) AND (workspace_id IS NULL));


--
-- Name: user_contact_requests_requester_status_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_contact_requests_requester_status_idx ON public.user_contact_requests USING btree (requester_id, status);


--
-- Name: user_contact_requests_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_contact_requests_workspace_id_idx ON public.user_contact_requests USING btree (workspace_id);


--
-- Name: user_contact_requests_workspace_pending_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX user_contact_requests_workspace_pending_unique ON public.user_contact_requests USING btree (workspace_id, requester_id, addressee_id) WHERE ((status = 'pending'::text) AND (workspace_id IS NOT NULL));


--
-- Name: user_contact_tag_assignments_contact_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_contact_tag_assignments_contact_id_idx ON public.user_contact_tag_assignments USING btree (contact_id);


--
-- Name: user_contact_tag_assignments_tag_id_contact_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX user_contact_tag_assignments_tag_id_contact_id_unique ON public.user_contact_tag_assignments USING btree (tag_id, contact_id);


--
-- Name: user_contact_tag_assignments_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_contact_tag_assignments_user_id_idx ON public.user_contact_tag_assignments USING btree (user_id);


--
-- Name: user_contact_tags_user_id_name_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX user_contact_tags_user_id_name_unique ON public.user_contact_tags USING btree (user_id, name);


--
-- Name: user_contacts_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_contacts_agent_id_idx ON public.user_contacts USING btree (agent_id);


--
-- Name: user_contacts_agent_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX user_contacts_agent_unique ON public.user_contacts USING btree (user_id, agent_id) WHERE ((agent_id IS NOT NULL) AND (workspace_id IS NULL));


--
-- Name: user_contacts_contact_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_contacts_contact_user_id_idx ON public.user_contacts USING btree (contact_user_id);


--
-- Name: user_contacts_user_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX user_contacts_user_unique ON public.user_contacts USING btree (user_id, contact_user_id) WHERE ((contact_user_id IS NOT NULL) AND (workspace_id IS NULL));


--
-- Name: user_contacts_workspace_agent_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX user_contacts_workspace_agent_unique ON public.user_contacts USING btree (workspace_id, agent_id) WHERE ((agent_id IS NOT NULL) AND (workspace_id IS NOT NULL));


--
-- Name: user_contacts_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_contacts_workspace_id_idx ON public.user_contacts USING btree (workspace_id);


--
-- Name: user_contacts_workspace_user_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX user_contacts_workspace_user_unique ON public.user_contacts USING btree (workspace_id, user_id, contact_user_id) WHERE ((contact_user_id IS NOT NULL) AND (workspace_id IS NOT NULL));


--
-- Name: user_emoji_packs_pack_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_emoji_packs_pack_id_idx ON public.user_emoji_packs USING btree (pack_id);


--
-- Name: user_emoji_packs_user_id_pack_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX user_emoji_packs_user_id_pack_id_unique ON public.user_emoji_packs USING btree (user_id, pack_id);


--
-- Name: user_favorites_personal_target_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX user_favorites_personal_target_unique ON public.user_favorites USING btree (user_id, type, target_id) WHERE (workspace_id IS NULL);


--
-- Name: user_favorites_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_favorites_user_id_idx ON public.user_favorites USING btree (user_id);


--
-- Name: user_favorites_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_favorites_workspace_id_idx ON public.user_favorites USING btree (workspace_id);


--
-- Name: user_favorites_workspace_target_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX user_favorites_workspace_target_unique ON public.user_favorites USING btree (user_id, workspace_id, type, target_id) WHERE (workspace_id IS NOT NULL);


--
-- Name: user_installed_plugins_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_installed_plugins_workspace_id_idx ON public.user_installed_plugins USING btree (workspace_id);


-- +goose StatementBegin
--
-- Name: user_memories_activities_bm25_idx; Type: INDEX; Schema: public; Owner: -
--

DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_search') THEN
    EXECUTE $bm25$
CREATE INDEX user_memories_activities_bm25_idx ON public.user_memories_activities USING bm25 (id, notes, narrative, feedback, type, status, user_id) WITH (key_field=id, text_fields='{
          "notes":     {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "narrative": {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "feedback":  {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "type":      {"fast": true, "tokenizer": {"type": "keyword"}},
          "status":    {"fast": true, "tokenizer": {"type": "keyword"}},
          "user_id":   {"fast": true, "tokenizer": {"type": "keyword"}}
        }')
    $bm25$;
  END IF;
END $$;
-- +goose StatementEnd



--
-- Name: user_memories_activities_dossier_id_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_activities_dossier_id_index ON public.user_memories_activities USING btree (dossier_id) WHERE (dossier_id IS NOT NULL);


--
-- Name: user_memories_activities_feedback_vector_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_activities_feedback_vector_index ON public.user_memories_activities USING hnsw (feedback_vector public.vector_cosine_ops);


--
-- Name: user_memories_activities_narrative_vector_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_activities_narrative_vector_index ON public.user_memories_activities USING hnsw (narrative_vector public.vector_cosine_ops);


--
-- Name: user_memories_activities_status_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_activities_status_index ON public.user_memories_activities USING btree (status);


--
-- Name: user_memories_activities_type_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_activities_type_index ON public.user_memories_activities USING btree (type);


--
-- Name: user_memories_activities_user_id_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_activities_user_id_index ON public.user_memories_activities USING btree (user_id);


--
-- Name: user_memories_activities_user_memory_id_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_activities_user_memory_id_index ON public.user_memories_activities USING btree (user_memory_id);


-- +goose StatementBegin
--
-- Name: user_memories_bm25_idx; Type: INDEX; Schema: public; Owner: -
--

DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_search') THEN
    EXECUTE $bm25$
CREATE INDEX user_memories_bm25_idx ON public.user_memories USING bm25 (id, title, summary, details, memory_layer, memory_category, status, user_id) WITH (key_field=id, text_fields='{
          "title":           {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "summary":         {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "details":         {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "memory_layer":    {"fast": true, "tokenizer": {"type": "keyword"}},
          "memory_category": {"fast": true, "tokenizer": {"type": "keyword"}},
          "status":          {"fast": true, "tokenizer": {"type": "keyword"}},
          "user_id":         {"fast": true, "tokenizer": {"type": "keyword"}}
        }')
    $bm25$;
  END IF;
END $$;
-- +goose StatementEnd



--
-- Name: user_memories_context_projects_context_id_project_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX user_memories_context_projects_context_id_project_id_unique ON public.user_memories_context_projects USING btree (context_id, project_id);


--
-- Name: user_memories_context_projects_project_id_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_context_projects_project_id_index ON public.user_memories_context_projects USING btree (project_id);


--
-- Name: user_memories_context_projects_user_id_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_context_projects_user_id_index ON public.user_memories_context_projects USING btree (user_id);


-- +goose StatementBegin
--
-- Name: user_memories_contexts_bm25_idx; Type: INDEX; Schema: public; Owner: -
--

DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_search') THEN
    EXECUTE $bm25$
CREATE INDEX user_memories_contexts_bm25_idx ON public.user_memories_contexts USING bm25 (id, title, description, current_status, type, user_id) WITH (key_field=id, text_fields='{
          "title":          {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "description":    {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "current_status": {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "type":           {"fast": true, "tokenizer": {"type": "keyword"}},
          "user_id":        {"fast": true, "tokenizer": {"type": "keyword"}}
        }')
    $bm25$;
  END IF;
END $$;
-- +goose StatementEnd



--
-- Name: user_memories_contexts_description_vector_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_contexts_description_vector_index ON public.user_memories_contexts USING hnsw (description_vector public.vector_cosine_ops);


--
-- Name: user_memories_contexts_type_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_contexts_type_index ON public.user_memories_contexts USING btree (type);


--
-- Name: user_memories_contexts_user_id_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_contexts_user_id_index ON public.user_memories_contexts USING btree (user_id);


--
-- Name: user_memories_contexts_user_id_last_evidence_at_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_contexts_user_id_last_evidence_at_index ON public.user_memories_contexts USING btree (user_id, last_evidence_at);


--
-- Name: user_memories_contexts_user_memory_id_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_contexts_user_memory_id_index ON public.user_memories_contexts USING btree (user_memory_id);


--
-- Name: user_memories_contexts_user_memory_ids_gin_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_contexts_user_memory_ids_gin_idx ON public.user_memories_contexts USING gin (user_memory_ids);


--
-- Name: user_memories_details_vector_1024_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_details_vector_1024_index ON public.user_memories USING hnsw (details_vector_1024 public.vector_cosine_ops);


--
-- Name: user_memories_dossiers_agent_id_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_dossiers_agent_id_index ON public.user_memories_dossiers USING btree (agent_id);


--
-- Name: user_memories_dossiers_context_id_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_dossiers_context_id_index ON public.user_memories_dossiers USING btree (context_id);


--
-- Name: user_memories_dossiers_project_id_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_dossiers_project_id_index ON public.user_memories_dossiers USING btree (project_id);


--
-- Name: user_memories_dossiers_summary_vector_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_dossiers_summary_vector_index ON public.user_memories_dossiers USING hnsw (summary_vector public.vector_cosine_ops);


--
-- Name: user_memories_dossiers_user_id_last_evidence_at_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_dossiers_user_id_last_evidence_at_index ON public.user_memories_dossiers USING btree (user_id, last_evidence_at);


--
-- Name: user_memories_dossiers_user_memory_id_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_dossiers_user_memory_id_index ON public.user_memories_dossiers USING btree (user_memory_id);


--
-- Name: user_memories_dossiers_workspace_visibility_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_dossiers_workspace_visibility_idx ON public.user_memories_dossiers USING btree (workspace_id, visibility, user_id);


--
-- Name: user_memories_edges_source_target_relation_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX user_memories_edges_source_target_relation_unique ON public.user_memories_edges USING btree (source_memory_id, target_memory_id, relation);


--
-- Name: user_memories_edges_target_memory_id_relation_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_edges_target_memory_id_relation_index ON public.user_memories_edges USING btree (target_memory_id, relation);


--
-- Name: user_memories_edges_user_id_relation_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_edges_user_id_relation_index ON public.user_memories_edges USING btree (user_id, relation);


--
-- Name: user_memories_edges_workspace_id_relation_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_edges_workspace_id_relation_index ON public.user_memories_edges USING btree (workspace_id, relation);


--
-- Name: user_memories_entities_agent_id_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_entities_agent_id_index ON public.user_memories_entities USING btree (agent_id);


--
-- Name: user_memories_entities_description_vector_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_entities_description_vector_index ON public.user_memories_entities USING hnsw (description_vector public.vector_cosine_ops);


--
-- Name: user_memories_entities_parent_entity_id_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_entities_parent_entity_id_index ON public.user_memories_entities USING btree (parent_entity_id);


--
-- Name: user_memories_entities_project_id_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_entities_project_id_index ON public.user_memories_entities USING btree (project_id);


--
-- Name: user_memories_entities_user_id_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_entities_user_id_index ON public.user_memories_entities USING btree (user_id);


--
-- Name: user_memories_entities_user_id_self_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX user_memories_entities_user_id_self_unique ON public.user_memories_entities USING btree (user_id) WHERE is_self;


--
-- Name: user_memories_entities_user_memory_id_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_entities_user_memory_id_index ON public.user_memories_entities USING btree (user_memory_id);


--
-- Name: user_memories_entities_workspace_visibility_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_entities_workspace_visibility_idx ON public.user_memories_entities USING btree (workspace_id, visibility, user_id);


--
-- Name: user_memories_entity_names_entity_id_normalized_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX user_memories_entity_names_entity_id_normalized_unique ON public.user_memories_entity_names USING btree (entity_id, normalized);


--
-- Name: user_memories_entity_names_user_id_normalized_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_entity_names_user_id_normalized_index ON public.user_memories_entity_names USING btree (user_id, normalized);


--
-- Name: user_memories_entity_names_workspace_id_normalized_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_entity_names_workspace_id_normalized_index ON public.user_memories_entity_names USING btree (workspace_id, normalized);


--
-- Name: user_memories_experiences_action_vector_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_experiences_action_vector_index ON public.user_memories_experiences USING hnsw (action_vector public.vector_cosine_ops);


-- +goose StatementBegin
--
-- Name: user_memories_experiences_bm25_idx; Type: INDEX; Schema: public; Owner: -
--

DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_search') THEN
    EXECUTE $bm25$
CREATE INDEX user_memories_experiences_bm25_idx ON public.user_memories_experiences USING bm25 (id, situation, reasoning, possible_outcome, action, key_learning, type, user_id) WITH (key_field=id, text_fields='{
          "situation":        {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "reasoning":        {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "possible_outcome": {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "action":           {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "key_learning":     {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "type":             {"fast": true, "tokenizer": {"type": "keyword"}},
          "user_id":          {"fast": true, "tokenizer": {"type": "keyword"}}
        }')
    $bm25$;
  END IF;
END $$;
-- +goose StatementEnd



--
-- Name: user_memories_experiences_key_learning_vector_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_experiences_key_learning_vector_index ON public.user_memories_experiences USING hnsw (key_learning_vector public.vector_cosine_ops);


--
-- Name: user_memories_experiences_situation_vector_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_experiences_situation_vector_index ON public.user_memories_experiences USING hnsw (situation_vector public.vector_cosine_ops);


--
-- Name: user_memories_experiences_type_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_experiences_type_index ON public.user_memories_experiences USING btree (type);


--
-- Name: user_memories_experiences_user_id_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_experiences_user_id_index ON public.user_memories_experiences USING btree (user_id);


--
-- Name: user_memories_experiences_user_memory_id_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_experiences_user_memory_id_index ON public.user_memories_experiences USING btree (user_memory_id);


-- +goose StatementBegin
--
-- Name: user_memories_identities_bm25_idx; Type: INDEX; Schema: public; Owner: -
--

DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_search') THEN
    EXECUTE $bm25$
CREATE INDEX user_memories_identities_bm25_idx ON public.user_memories_identities USING bm25 (id, description, role, type, relationship, user_id) WITH (key_field=id, text_fields='{
          "description":  {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "role":         {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "type":         {"fast": true, "tokenizer": {"type": "keyword"}},
          "relationship": {"fast": true, "tokenizer": {"type": "keyword"}},
          "user_id":      {"fast": true, "tokenizer": {"type": "keyword"}}
        }')
    $bm25$;
  END IF;
END $$;
-- +goose StatementEnd



--
-- Name: user_memories_identities_description_vector_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_identities_description_vector_index ON public.user_memories_identities USING hnsw (description_vector public.vector_cosine_ops);


--
-- Name: user_memories_identities_entity_id_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_identities_entity_id_index ON public.user_memories_identities USING btree (entity_id);


--
-- Name: user_memories_identities_type_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_identities_type_index ON public.user_memories_identities USING btree (type);


--
-- Name: user_memories_identities_user_id_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_identities_user_id_index ON public.user_memories_identities USING btree (user_id);


--
-- Name: user_memories_identities_user_memory_id_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_identities_user_memory_id_index ON public.user_memories_identities USING btree (user_memory_id);


--
-- Name: user_memories_operations_user_id_state_created_at_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_operations_user_id_state_created_at_index ON public.user_memories_operations USING btree (user_id, state, created_at);


--
-- Name: user_memories_operations_workspace_id_state_created_at_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_operations_workspace_id_state_created_at_index ON public.user_memories_operations USING btree (workspace_id, state, created_at);


--
-- Name: user_memories_preferences_applies_to_entity_id_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_preferences_applies_to_entity_id_index ON public.user_memories_preferences USING btree (applies_to_entity_id);


-- +goose StatementBegin
--
-- Name: user_memories_preferences_bm25_idx; Type: INDEX; Schema: public; Owner: -
--

DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_search') THEN
    EXECUTE $bm25$
CREATE INDEX user_memories_preferences_bm25_idx ON public.user_memories_preferences USING bm25 (id, conclusion_directives, suggestions, type, user_id) WITH (key_field=id, text_fields='{
          "conclusion_directives": {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "suggestions":           {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "type":                  {"fast": true, "tokenizer": {"type": "keyword"}},
          "user_id":               {"fast": true, "tokenizer": {"type": "keyword"}}
        }')
    $bm25$;
  END IF;
END $$;
-- +goose StatementEnd



--
-- Name: user_memories_preferences_conclusion_directives_vector_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_preferences_conclusion_directives_vector_index ON public.user_memories_preferences USING hnsw (conclusion_directives_vector public.vector_cosine_ops);


--
-- Name: user_memories_preferences_holder_entity_id_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_preferences_holder_entity_id_index ON public.user_memories_preferences USING btree (holder_entity_id);


--
-- Name: user_memories_preferences_user_id_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_preferences_user_id_index ON public.user_memories_preferences USING btree (user_id);


--
-- Name: user_memories_preferences_user_memory_id_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_preferences_user_memory_id_index ON public.user_memories_preferences USING btree (user_memory_id);


--
-- Name: user_memories_summary_vector_1024_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_summary_vector_1024_index ON public.user_memories USING hnsw (summary_vector_1024 public.vector_cosine_ops);


--
-- Name: user_memories_user_id_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_memories_user_id_index ON public.user_memories USING btree (user_id);


-- +goose StatementBegin
--
-- Name: user_memory_persona_documents_bm25_idx; Type: INDEX; Schema: public; Owner: -
--

DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_search') THEN
    EXECUTE $bm25$
CREATE INDEX user_memory_persona_documents_bm25_idx ON public.user_memory_persona_documents USING bm25 (id, tagline, persona, user_id) WITH (key_field=id, text_fields='{
          "tagline": {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "persona": {"tokenizer": {"type": "icu", "stemmer": "English", "stopwords_language": "English"}},
          "user_id": {"fast": true, "tokenizer": {"type": "keyword"}}
        }')
    $bm25$;
  END IF;
END $$;
-- +goose StatementEnd



--
-- Name: user_persona_document_histories_persona_id_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_persona_document_histories_persona_id_index ON public.user_memory_persona_document_histories USING btree (persona_id);


--
-- Name: user_persona_document_histories_profile_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_persona_document_histories_profile_index ON public.user_memory_persona_document_histories USING btree (profile);


--
-- Name: user_persona_document_histories_user_id_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_persona_document_histories_user_id_index ON public.user_memory_persona_document_histories USING btree (user_id);


--
-- Name: user_persona_documents_user_id_index; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_persona_documents_user_id_index ON public.user_memory_persona_documents USING btree (user_id);


--
-- Name: user_persona_documents_user_id_profile_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX user_persona_documents_user_id_profile_unique ON public.user_memory_persona_documents USING btree (user_id, profile);


--
-- Name: users_banned_true_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX users_banned_true_created_at_idx ON public.users USING btree (created_at) WHERE (banned = true);


--
-- Name: users_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX users_created_at_idx ON public.users USING btree (created_at);


--
-- Name: users_email_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX users_email_idx ON public.users USING btree (email);


--
-- Name: users_normalized_email_unique_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX users_normalized_email_unique_idx ON public.users USING btree (normalized_email);


--
-- Name: users_username_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX users_username_idx ON public.users USING btree (username);


--
-- Name: verification_identifier_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verification_identifier_idx ON public.verifications USING btree (identifier);


--
-- Name: verify_check_results_criterion_created_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_check_results_criterion_created_idx ON public.verify_check_results USING btree (source_criterion_id, created_at);


--
-- Name: verify_check_results_operation_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_check_results_operation_id_idx ON public.verify_check_results USING btree (operation_id);


--
-- Name: verify_check_results_repair_operation_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_check_results_repair_operation_id_idx ON public.verify_check_results USING btree (repair_operation_id);


--
-- Name: verify_check_results_status_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_check_results_status_idx ON public.verify_check_results USING btree (status);


--
-- Name: verify_check_results_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_check_results_user_id_idx ON public.verify_check_results USING btree (user_id);


--
-- Name: verify_check_results_verdict_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_check_results_verdict_idx ON public.verify_check_results USING btree (verdict);


--
-- Name: verify_check_results_verifier_operation_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_check_results_verifier_operation_id_idx ON public.verify_check_results USING btree (verifier_operation_id);


--
-- Name: verify_check_results_verifier_tracing_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_check_results_verifier_tracing_id_idx ON public.verify_check_results USING btree (verifier_tracing_id);


--
-- Name: verify_check_results_verifier_type_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_check_results_verifier_type_idx ON public.verify_check_results USING btree (verifier_type);


--
-- Name: verify_check_results_verify_run_id_check_item_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX verify_check_results_verify_run_id_check_item_id_unique ON public.verify_check_results USING btree (verify_run_id, check_item_id);


--
-- Name: verify_check_results_verify_run_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_check_results_verify_run_id_idx ON public.verify_check_results USING btree (verify_run_id);


--
-- Name: verify_check_results_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_check_results_workspace_id_idx ON public.verify_check_results USING btree (workspace_id);


--
-- Name: verify_criteria_document_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_criteria_document_id_idx ON public.verify_criteria USING btree (document_id);


--
-- Name: verify_criteria_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_criteria_user_id_idx ON public.verify_criteria USING btree (user_id);


--
-- Name: verify_criteria_verifier_type_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_criteria_verifier_type_idx ON public.verify_criteria USING btree (verifier_type);


--
-- Name: verify_criteria_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_criteria_workspace_id_idx ON public.verify_criteria USING btree (workspace_id);


--
-- Name: verify_evidence_check_result_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_evidence_check_result_id_idx ON public.verify_evidence USING btree (check_result_id);


--
-- Name: verify_evidence_document_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_evidence_document_id_idx ON public.verify_evidence USING btree (document_id);


--
-- Name: verify_evidence_file_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_evidence_file_id_idx ON public.verify_evidence USING btree (file_id);


--
-- Name: verify_evidence_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_evidence_user_id_idx ON public.verify_evidence USING btree (user_id);


--
-- Name: verify_evidence_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_evidence_workspace_id_idx ON public.verify_evidence USING btree (workspace_id);


--
-- Name: verify_reports_operation_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_reports_operation_id_idx ON public.verify_reports USING btree (operation_id);


--
-- Name: verify_reports_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_reports_user_id_idx ON public.verify_reports USING btree (user_id);


--
-- Name: verify_reports_verify_run_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX verify_reports_verify_run_id_unique ON public.verify_reports USING btree (verify_run_id);


--
-- Name: verify_reports_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_reports_workspace_id_idx ON public.verify_reports USING btree (workspace_id);


--
-- Name: verify_review_predictions_check_result_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_review_predictions_check_result_id_idx ON public.verify_review_predictions USING btree (check_result_id);


--
-- Name: verify_review_predictions_model_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_review_predictions_model_idx ON public.verify_review_predictions USING btree (provider, model);


--
-- Name: verify_review_predictions_result_model_prompt_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX verify_review_predictions_result_model_prompt_unique ON public.verify_review_predictions USING btree (check_result_id, provider, model, prompt_version);


--
-- Name: verify_review_predictions_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_review_predictions_user_id_idx ON public.verify_review_predictions USING btree (user_id);


--
-- Name: verify_review_predictions_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_review_predictions_workspace_id_idx ON public.verify_review_predictions USING btree (workspace_id);


--
-- Name: verify_rubric_criteria_criterion_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_rubric_criteria_criterion_id_idx ON public.verify_rubric_criteria USING btree (criterion_id);


--
-- Name: verify_rubric_criteria_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_rubric_criteria_user_id_idx ON public.verify_rubric_criteria USING btree (user_id);


--
-- Name: verify_rubric_criteria_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_rubric_criteria_workspace_id_idx ON public.verify_rubric_criteria USING btree (workspace_id);


--
-- Name: verify_rubrics_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_rubrics_user_id_idx ON public.verify_rubrics USING btree (user_id);


--
-- Name: verify_rubrics_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_rubrics_workspace_id_idx ON public.verify_rubrics USING btree (workspace_id);


--
-- Name: verify_runs_acceptance_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_runs_acceptance_id_idx ON public.verify_runs USING btree (acceptance_id);


--
-- Name: verify_runs_acceptance_round_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX verify_runs_acceptance_round_unique ON public.verify_runs USING btree (acceptance_id, round_index);


--
-- Name: verify_runs_operation_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX verify_runs_operation_id_unique ON public.verify_runs USING btree (operation_id);


--
-- Name: verify_runs_source_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_runs_source_idx ON public.verify_runs USING btree (source);


--
-- Name: verify_runs_user_decision_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_runs_user_decision_idx ON public.verify_runs USING btree (user_decision);


--
-- Name: verify_runs_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_runs_user_id_idx ON public.verify_runs USING btree (user_id);


--
-- Name: verify_runs_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX verify_runs_workspace_id_idx ON public.verify_runs USING btree (workspace_id);


--
-- Name: widget_runs_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX widget_runs_user_id_idx ON public.widget_runs USING btree (user_id);


--
-- Name: widget_runs_version_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX widget_runs_version_id_idx ON public.widget_runs USING btree (version_id);


--
-- Name: widget_runs_widget_id_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX widget_runs_widget_id_created_at_idx ON public.widget_runs USING btree (widget_id, created_at);


--
-- Name: widget_runs_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX widget_runs_workspace_id_idx ON public.widget_runs USING btree (workspace_id);


--
-- Name: widget_versions_parent_version_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX widget_versions_parent_version_id_idx ON public.widget_versions USING btree (parent_version_id);


--
-- Name: widget_versions_source_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX widget_versions_source_agent_id_idx ON public.widget_versions USING btree (source_agent_id);


--
-- Name: widget_versions_source_topic_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX widget_versions_source_topic_id_idx ON public.widget_versions USING btree (source_topic_id);


--
-- Name: widget_versions_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX widget_versions_user_id_idx ON public.widget_versions USING btree (user_id);


--
-- Name: widget_versions_widget_id_version_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX widget_versions_widget_id_version_unique ON public.widget_versions USING btree (widget_id, version);


--
-- Name: widget_versions_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX widget_versions_workspace_id_idx ON public.widget_versions USING btree (workspace_id);


--
-- Name: widgets_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX widgets_agent_id_idx ON public.widgets USING btree (agent_id) WHERE (agent_id IS NOT NULL);


--
-- Name: widgets_agent_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX widgets_agent_idx ON public.widgets USING btree (agent_id, updated_at) WHERE ((agent_id IS NOT NULL) AND (is_deleted IS NOT TRUE));


--
-- Name: widgets_draft_version_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX widgets_draft_version_id_idx ON public.widgets USING btree (draft_version_id);


--
-- Name: widgets_due_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX widgets_due_idx ON public.widgets USING btree (next_run_at) WHERE ((next_run_at IS NOT NULL) AND (schedule_pattern IS NOT NULL) AND (published_version_id IS NOT NULL) AND (is_deleted IS NOT TRUE));


--
-- Name: widgets_metric_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX widgets_metric_id_idx ON public.widgets USING btree (metric_id);


--
-- Name: widgets_personal_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX widgets_personal_idx ON public.widgets USING btree (user_id, updated_at) WHERE ((workspace_id IS NULL) AND (project_id IS NULL) AND (agent_id IS NULL) AND (is_deleted IS NOT TRUE));


--
-- Name: widgets_project_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX widgets_project_idx ON public.widgets USING btree (project_id, updated_at) WHERE ((project_id IS NOT NULL) AND (agent_id IS NULL) AND (is_deleted IS NOT TRUE));


--
-- Name: widgets_published_version_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX widgets_published_version_id_idx ON public.widgets USING btree (published_version_id);


--
-- Name: widgets_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX widgets_user_id_idx ON public.widgets USING btree (user_id);


--
-- Name: widgets_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX widgets_workspace_id_idx ON public.widgets USING btree (workspace_id);


--
-- Name: widgets_workspace_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX widgets_workspace_idx ON public.widgets USING btree (workspace_id, updated_at) WHERE ((workspace_id IS NOT NULL) AND (project_id IS NULL) AND (agent_id IS NULL) AND (is_deleted IS NOT TRUE));


--
-- Name: work_versions_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX work_versions_agent_id_idx ON public.work_versions USING btree (agent_id);


--
-- Name: work_versions_message_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX work_versions_message_id_idx ON public.work_versions USING btree (message_id);


--
-- Name: work_versions_root_operation_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX work_versions_root_operation_created_at_idx ON public.work_versions USING btree (root_operation_id, created_at);


--
-- Name: work_versions_thread_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX work_versions_thread_id_idx ON public.work_versions USING btree (thread_id);


--
-- Name: work_versions_topic_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX work_versions_topic_created_at_idx ON public.work_versions USING btree (topic_id, created_at);


--
-- Name: work_versions_topic_thread_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX work_versions_topic_thread_created_at_idx ON public.work_versions USING btree (topic_id, thread_id, created_at);


--
-- Name: work_versions_work_id_tool_call_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX work_versions_work_id_tool_call_id_unique ON public.work_versions USING btree (work_id, tool_call_id) WHERE (tool_call_id IS NOT NULL);


--
-- Name: work_versions_work_id_version_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX work_versions_work_id_version_unique ON public.work_versions USING btree (work_id, version);


--
-- Name: works_origin_agent_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX works_origin_agent_id_idx ON public.works USING btree (origin_agent_id);


--
-- Name: works_origin_thread_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX works_origin_thread_id_idx ON public.works USING btree (origin_thread_id);


--
-- Name: works_origin_topic_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX works_origin_topic_id_idx ON public.works USING btree (origin_topic_id);


--
-- Name: works_resource_user_scope_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX works_resource_user_scope_unique ON public.works USING btree (resource_type, resource_id, user_id, COALESCE(((metadata -> 'agentShare'::text) ->> 'topicId'::text), ''::text)) WHERE (workspace_id IS NULL);


--
-- Name: works_resource_workspace_scope_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX works_resource_workspace_scope_unique ON public.works USING btree (workspace_id, resource_type, resource_id, COALESCE(((metadata -> 'agentShare'::text) ->> 'topicId'::text), ''::text)) WHERE (workspace_id IS NOT NULL);


--
-- Name: works_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX works_user_id_idx ON public.works USING btree (user_id);


--
-- Name: works_user_updated_at_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX works_user_updated_at_id_idx ON public.works USING btree (user_id, updated_at, id) WHERE (workspace_id IS NULL);


--
-- Name: works_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX works_workspace_id_idx ON public.works USING btree (workspace_id);


--
-- Name: works_workspace_updated_at_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX works_workspace_updated_at_id_idx ON public.works USING btree (workspace_id, updated_at, id) WHERE (workspace_id IS NOT NULL);


--
-- Name: works_workspace_visibility_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX works_workspace_visibility_idx ON public.works USING btree (workspace_id, visibility, user_id);


--
-- Name: workspace_audit_logs_action_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX workspace_audit_logs_action_idx ON public.workspace_audit_logs USING btree (action);


--
-- Name: workspace_audit_logs_created_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX workspace_audit_logs_created_at_idx ON public.workspace_audit_logs USING btree (created_at);


--
-- Name: workspace_audit_logs_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX workspace_audit_logs_workspace_id_idx ON public.workspace_audit_logs USING btree (workspace_id);


--
-- Name: workspace_invitations_email_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX workspace_invitations_email_idx ON public.workspace_invitations USING btree (email);


--
-- Name: workspace_invitations_inviter_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX workspace_invitations_inviter_id_idx ON public.workspace_invitations USING btree (inviter_id);


--
-- Name: workspace_invitations_token_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX workspace_invitations_token_idx ON public.workspace_invitations USING btree (token);


--
-- Name: workspace_invitations_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX workspace_invitations_workspace_id_idx ON public.workspace_invitations USING btree (workspace_id);


--
-- Name: workspace_members_unique_active_owner_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX workspace_members_unique_active_owner_idx ON public.workspace_members USING btree (workspace_id) WHERE ((role = 'owner'::text) AND (deleted_at IS NULL));


--
-- Name: workspace_members_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX workspace_members_user_id_idx ON public.workspace_members USING btree (user_id);


--
-- Name: workspace_team_members_team_user_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX workspace_team_members_team_user_unique ON public.workspace_team_members USING btree (team_id, user_id);


--
-- Name: workspace_team_members_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX workspace_team_members_user_id_idx ON public.workspace_team_members USING btree (user_id);


--
-- Name: workspace_team_members_workspace_user_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX workspace_team_members_workspace_user_idx ON public.workspace_team_members USING btree (workspace_id, user_id);


--
-- Name: workspace_teams_created_by_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX workspace_teams_created_by_idx ON public.workspace_teams USING btree (created_by);


--
-- Name: workspace_teams_workspace_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX workspace_teams_workspace_id_idx ON public.workspace_teams USING btree (workspace_id);


--
-- Name: workspace_teams_workspace_identifier_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX workspace_teams_workspace_identifier_unique ON public.workspace_teams USING btree (workspace_id, identifier);


--
-- Name: workspace_user_settings_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX workspace_user_settings_user_id_idx ON public.workspace_user_settings USING btree (user_id);


--
-- Name: workspace_user_settings_workspace_id_user_id_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX workspace_user_settings_workspace_id_user_id_unique ON public.workspace_user_settings USING btree (workspace_id, user_id);


--
-- Name: workspaces_primary_owner_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX workspaces_primary_owner_id_idx ON public.workspaces USING btree (primary_owner_id);


--
-- Name: workspaces_slug_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX workspaces_slug_idx ON public.workspaces USING btree (slug);


--
-- Name: channel_jobs channel_preserve_active_writer; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER channel_preserve_active_writer BEFORE DELETE ON public.channel_jobs FOR EACH ROW EXECUTE FUNCTION public.channel_preserve_active_writer();


--
-- Name: user_personality_profile_histories user_personality_profile_histories_profile_id_user_personality_; Type: FK CONSTRAINT; Schema: hardy; Owner: -
--

ALTER TABLE ONLY hardy.user_personality_profile_histories
    ADD CONSTRAINT user_personality_profile_histories_profile_id_user_personality_ FOREIGN KEY (profile_id) REFERENCES hardy.user_personality_profiles(id) ON DELETE CASCADE;


--
-- Name: user_personality_profile_histories user_personality_profile_histories_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: hardy; Owner: -
--

ALTER TABLE ONLY hardy.user_personality_profile_histories
    ADD CONSTRAINT user_personality_profile_histories_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_personality_profiles user_personality_profiles_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: hardy; Owner: -
--

ALTER TABLE ONLY hardy.user_personality_profiles
    ADD CONSTRAINT user_personality_profiles_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: acceptance_comments acceptance_comments_acceptance_id_acceptances_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptance_comments
    ADD CONSTRAINT acceptance_comments_acceptance_id_acceptances_id_fk FOREIGN KEY (acceptance_id) REFERENCES public.acceptances(id) ON DELETE CASCADE;


--
-- Name: acceptance_comments acceptance_comments_author_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptance_comments
    ADD CONSTRAINT acceptance_comments_author_agent_id_agents_id_fk FOREIGN KEY (author_agent_id) REFERENCES public.agents(id) ON DELETE SET NULL;


--
-- Name: acceptance_comments acceptance_comments_author_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptance_comments
    ADD CONSTRAINT acceptance_comments_author_user_id_users_id_fk FOREIGN KEY (author_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: acceptance_comments acceptance_comments_context_run_id_verify_runs_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptance_comments
    ADD CONSTRAINT acceptance_comments_context_run_id_verify_runs_id_fk FOREIGN KEY (context_run_id) REFERENCES public.verify_runs(id) ON DELETE SET NULL;


--
-- Name: acceptance_comments acceptance_comments_evidence_id_verify_evidence_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptance_comments
    ADD CONSTRAINT acceptance_comments_evidence_id_verify_evidence_id_fk FOREIGN KEY (evidence_id) REFERENCES public.verify_evidence(id) ON DELETE SET NULL;


--
-- Name: acceptance_comments acceptance_comments_parent_comment_id_acceptance_comments_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptance_comments
    ADD CONSTRAINT acceptance_comments_parent_comment_id_acceptance_comments_id_fk FOREIGN KEY (parent_comment_id) REFERENCES public.acceptance_comments(id);


--
-- Name: acceptance_comments acceptance_comments_resolved_by_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptance_comments
    ADD CONSTRAINT acceptance_comments_resolved_by_user_id_users_id_fk FOREIGN KEY (resolved_by_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: acceptance_comments acceptance_comments_review_mark_id_acceptance_review_marks_id_f; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptance_comments
    ADD CONSTRAINT acceptance_comments_review_mark_id_acceptance_review_marks_id_f FOREIGN KEY (review_mark_id) REFERENCES public.acceptance_review_marks(id) ON DELETE CASCADE;


--
-- Name: acceptance_comments acceptance_comments_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptance_comments
    ADD CONSTRAINT acceptance_comments_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: acceptance_flow_edges acceptance_flow_edges_flow_id_acceptance_flows_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptance_flow_edges
    ADD CONSTRAINT acceptance_flow_edges_flow_id_acceptance_flows_id_fk FOREIGN KEY (flow_id) REFERENCES public.acceptance_flows(id) ON DELETE CASCADE;


--
-- Name: acceptance_flow_edges acceptance_flow_edges_flow_id_source_node_id_acceptance_flow_no; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptance_flow_edges
    ADD CONSTRAINT acceptance_flow_edges_flow_id_source_node_id_acceptance_flow_no FOREIGN KEY (flow_id, source_node_id) REFERENCES public.acceptance_flow_nodes(flow_id, id) ON DELETE CASCADE;


--
-- Name: acceptance_flow_edges acceptance_flow_edges_flow_id_target_node_id_acceptance_flow_no; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptance_flow_edges
    ADD CONSTRAINT acceptance_flow_edges_flow_id_target_node_id_acceptance_flow_no FOREIGN KEY (flow_id, target_node_id) REFERENCES public.acceptance_flow_nodes(flow_id, id) ON DELETE CASCADE;


--
-- Name: acceptance_flow_nodes acceptance_flow_nodes_criterion_id_verify_criteria_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptance_flow_nodes
    ADD CONSTRAINT acceptance_flow_nodes_criterion_id_verify_criteria_id_fk FOREIGN KEY (criterion_id) REFERENCES public.verify_criteria(id) DEFERRABLE INITIALLY DEFERRED;


--
-- Name: acceptance_flow_nodes acceptance_flow_nodes_flow_id_acceptance_flows_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptance_flow_nodes
    ADD CONSTRAINT acceptance_flow_nodes_flow_id_acceptance_flows_id_fk FOREIGN KEY (flow_id) REFERENCES public.acceptance_flows(id) ON DELETE CASCADE;


--
-- Name: acceptance_flow_nodes acceptance_flow_nodes_sub_flow_id_acceptance_flows_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptance_flow_nodes
    ADD CONSTRAINT acceptance_flow_nodes_sub_flow_id_acceptance_flows_id_fk FOREIGN KEY (sub_flow_id) REFERENCES public.acceptance_flows(id) DEFERRABLE INITIALLY DEFERRED;


--
-- Name: acceptance_flows acceptance_flows_acceptance_id_acceptances_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptance_flows
    ADD CONSTRAINT acceptance_flows_acceptance_id_acceptances_id_fk FOREIGN KEY (acceptance_id) REFERENCES public.acceptances(id) ON DELETE CASCADE;


--
-- Name: acceptance_review_marks acceptance_review_marks_review_id_acceptance_reviews_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptance_review_marks
    ADD CONSTRAINT acceptance_review_marks_review_id_acceptance_reviews_id_fk FOREIGN KEY (review_id) REFERENCES public.acceptance_reviews(id) ON DELETE CASCADE;


--
-- Name: acceptance_review_marks acceptance_review_marks_screenshot_file_id_files_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptance_review_marks
    ADD CONSTRAINT acceptance_review_marks_screenshot_file_id_files_id_fk FOREIGN KEY (screenshot_file_id) REFERENCES public.files(id) ON DELETE SET NULL;


--
-- Name: acceptance_reviews acceptance_reviews_project_id_projects_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptance_reviews
    ADD CONSTRAINT acceptance_reviews_project_id_projects_id_fk FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE SET NULL;


--
-- Name: acceptance_reviews acceptance_reviews_site_id_project_sites_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptance_reviews
    ADD CONSTRAINT acceptance_reviews_site_id_project_sites_id_fk FOREIGN KEY (site_id) REFERENCES public.project_sites(id) ON DELETE CASCADE;


--
-- Name: acceptance_reviews acceptance_reviews_task_id_tasks_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptance_reviews
    ADD CONSTRAINT acceptance_reviews_task_id_tasks_id_fk FOREIGN KEY (task_id) REFERENCES public.tasks(id) ON DELETE SET NULL;


--
-- Name: acceptance_reviews acceptance_reviews_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptance_reviews
    ADD CONSTRAINT acceptance_reviews_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: acceptance_reviews acceptance_reviews_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptance_reviews
    ADD CONSTRAINT acceptance_reviews_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: acceptances acceptances_project_id_projects_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptances
    ADD CONSTRAINT acceptances_project_id_projects_id_fk FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE SET NULL;


--
-- Name: acceptances acceptances_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptances
    ADD CONSTRAINT acceptances_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: acceptances acceptances_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.acceptances
    ADD CONSTRAINT acceptances_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: accounts accounts_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.accounts
    ADD CONSTRAINT accounts_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_account_bindings agent_account_bindings_account_id_agent_provider_accounts_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_account_bindings
    ADD CONSTRAINT agent_account_bindings_account_id_agent_provider_accounts_id_fk FOREIGN KEY (account_id) REFERENCES public.agent_provider_accounts(id) ON DELETE CASCADE;


--
-- Name: agent_account_bindings agent_account_bindings_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_account_bindings
    ADD CONSTRAINT agent_account_bindings_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: agent_account_bindings agent_account_bindings_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_account_bindings
    ADD CONSTRAINT agent_account_bindings_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_account_bindings agent_account_bindings_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_account_bindings
    ADD CONSTRAINT agent_account_bindings_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_account_pool_members agent_account_pool_members_account_id_agent_provider_accounts_i; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_account_pool_members
    ADD CONSTRAINT agent_account_pool_members_account_id_agent_provider_accounts_i FOREIGN KEY (account_id) REFERENCES public.agent_provider_accounts(id) ON DELETE CASCADE;


--
-- Name: agent_account_pool_members agent_account_pool_members_pool_id_agent_account_pools_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_account_pool_members
    ADD CONSTRAINT agent_account_pool_members_pool_id_agent_account_pools_id_fk FOREIGN KEY (pool_id) REFERENCES public.agent_account_pools(id) ON DELETE CASCADE;


--
-- Name: agent_account_pool_members agent_account_pool_members_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_account_pool_members
    ADD CONSTRAINT agent_account_pool_members_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: agent_account_pool_members agent_account_pool_members_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_account_pool_members
    ADD CONSTRAINT agent_account_pool_members_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_account_pools agent_account_pools_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_account_pools
    ADD CONSTRAINT agent_account_pools_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: agent_account_pools agent_account_pools_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_account_pools
    ADD CONSTRAINT agent_account_pools_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_accounts agent_accounts_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_accounts
    ADD CONSTRAINT agent_accounts_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: agent_accounts agent_accounts_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_accounts
    ADD CONSTRAINT agent_accounts_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_accounts agent_accounts_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_accounts
    ADD CONSTRAINT agent_accounts_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_bot_providers agent_bot_providers_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_bot_providers
    ADD CONSTRAINT agent_bot_providers_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: agent_bot_providers agent_bot_providers_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_bot_providers
    ADD CONSTRAINT agent_bot_providers_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_bot_providers agent_bot_providers_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_bot_providers
    ADD CONSTRAINT agent_bot_providers_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_cron_jobs agent_cron_jobs_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_cron_jobs
    ADD CONSTRAINT agent_cron_jobs_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: agent_cron_jobs agent_cron_jobs_group_id_chat_groups_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_cron_jobs
    ADD CONSTRAINT agent_cron_jobs_group_id_chat_groups_id_fk FOREIGN KEY (group_id) REFERENCES public.chat_groups(id) ON DELETE CASCADE;


--
-- Name: agent_cron_jobs agent_cron_jobs_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_cron_jobs
    ADD CONSTRAINT agent_cron_jobs_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_cron_jobs agent_cron_jobs_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_cron_jobs
    ADD CONSTRAINT agent_cron_jobs_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_deliveries agent_deliveries_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_deliveries
    ADD CONSTRAINT agent_deliveries_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: agent_deliveries agent_deliveries_channel_id_channels_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_deliveries
    ADD CONSTRAINT agent_deliveries_channel_id_channels_id_fk FOREIGN KEY (channel_id) REFERENCES public.channels(id) ON DELETE SET NULL;


--
-- Name: agent_deliveries agent_deliveries_parent_delivery_id_agent_deliveries_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_deliveries
    ADD CONSTRAINT agent_deliveries_parent_delivery_id_agent_deliveries_id_fk FOREIGN KEY (parent_delivery_id) REFERENCES public.agent_deliveries(id) ON DELETE SET NULL;


--
-- Name: agent_deliveries agent_deliveries_project_id_projects_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_deliveries
    ADD CONSTRAINT agent_deliveries_project_id_projects_id_fk FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE SET NULL;


--
-- Name: agent_deliveries agent_deliveries_requester_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_deliveries
    ADD CONSTRAINT agent_deliveries_requester_user_id_users_id_fk FOREIGN KEY (requester_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: agent_deliveries agent_deliveries_task_id_tasks_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_deliveries
    ADD CONSTRAINT agent_deliveries_task_id_tasks_id_fk FOREIGN KEY (task_id) REFERENCES public.tasks(id) ON DELETE SET NULL;


--
-- Name: agent_deliveries agent_deliveries_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_deliveries
    ADD CONSTRAINT agent_deliveries_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_deliveries agent_deliveries_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_deliveries
    ADD CONSTRAINT agent_deliveries_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_delivery_works agent_delivery_works_delivery_id_agent_deliveries_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_delivery_works
    ADD CONSTRAINT agent_delivery_works_delivery_id_agent_deliveries_id_fk FOREIGN KEY (delivery_id) REFERENCES public.agent_deliveries(id) ON DELETE CASCADE;


--
-- Name: agent_delivery_works agent_delivery_works_work_id_works_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_delivery_works
    ADD CONSTRAINT agent_delivery_works_work_id_works_id_fk FOREIGN KEY (work_id) REFERENCES public.works(id) ON DELETE CASCADE;


--
-- Name: agent_delivery_works agent_delivery_works_work_version_id_work_versions_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_delivery_works
    ADD CONSTRAINT agent_delivery_works_work_version_id_work_versions_id_fk FOREIGN KEY (work_version_id) REFERENCES public.work_versions(id) ON DELETE SET NULL;


--
-- Name: agent_delivery_works agent_delivery_works_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_delivery_works
    ADD CONSTRAINT agent_delivery_works_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_device_account_bindings agent_device_account_bindings_account_id_agent_provider_account; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_device_account_bindings
    ADD CONSTRAINT agent_device_account_bindings_account_id_agent_provider_account FOREIGN KEY (account_id) REFERENCES public.agent_provider_accounts(id) ON DELETE CASCADE;


--
-- Name: agent_device_account_bindings agent_device_account_bindings_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_device_account_bindings
    ADD CONSTRAINT agent_device_account_bindings_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: agent_device_account_bindings agent_device_account_bindings_device_id_devices_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_device_account_bindings
    ADD CONSTRAINT agent_device_account_bindings_device_id_devices_id_fk FOREIGN KEY (device_id) REFERENCES public.devices(id) ON DELETE CASCADE;


--
-- Name: agent_device_account_bindings agent_device_account_bindings_login_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_device_account_bindings
    ADD CONSTRAINT agent_device_account_bindings_login_fk FOREIGN KEY (account_id, device_id) REFERENCES public.agent_provider_account_logins(account_id, device_id) ON DELETE CASCADE;


--
-- Name: agent_device_account_bindings agent_device_account_bindings_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_device_account_bindings
    ADD CONSTRAINT agent_device_account_bindings_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_device_account_bindings agent_device_account_bindings_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_device_account_bindings
    ADD CONSTRAINT agent_device_account_bindings_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_documents agent_documents_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_documents
    ADD CONSTRAINT agent_documents_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: agent_documents agent_documents_deleted_by_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_documents
    ADD CONSTRAINT agent_documents_deleted_by_agent_id_agents_id_fk FOREIGN KEY (deleted_by_agent_id) REFERENCES public.agents(id) ON DELETE SET NULL;


--
-- Name: agent_documents agent_documents_deleted_by_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_documents
    ADD CONSTRAINT agent_documents_deleted_by_user_id_users_id_fk FOREIGN KEY (deleted_by_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: agent_documents agent_documents_document_id_documents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_documents
    ADD CONSTRAINT agent_documents_document_id_documents_id_fk FOREIGN KEY (document_id) REFERENCES public.documents(id) ON DELETE CASCADE;


--
-- Name: agent_documents agent_documents_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_documents
    ADD CONSTRAINT agent_documents_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_documents agent_documents_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_documents
    ADD CONSTRAINT agent_documents_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_eval_benchmarks agent_eval_benchmarks_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_benchmarks
    ADD CONSTRAINT agent_eval_benchmarks_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_eval_benchmarks agent_eval_benchmarks_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_benchmarks
    ADD CONSTRAINT agent_eval_benchmarks_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_eval_datasets agent_eval_datasets_benchmark_id_agent_eval_benchmarks_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_datasets
    ADD CONSTRAINT agent_eval_datasets_benchmark_id_agent_eval_benchmarks_id_fk FOREIGN KEY (benchmark_id) REFERENCES public.agent_eval_benchmarks(id) ON DELETE CASCADE;


--
-- Name: agent_eval_datasets agent_eval_datasets_source_experiment_id_agent_eval_experiments; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_datasets
    ADD CONSTRAINT agent_eval_datasets_source_experiment_id_agent_eval_experiments FOREIGN KEY (source_experiment_id) REFERENCES public.agent_eval_experiments(id) ON DELETE SET NULL;


--
-- Name: agent_eval_datasets agent_eval_datasets_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_datasets
    ADD CONSTRAINT agent_eval_datasets_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_eval_datasets agent_eval_datasets_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_datasets
    ADD CONSTRAINT agent_eval_datasets_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_eval_environments agent_eval_environments_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_environments
    ADD CONSTRAINT agent_eval_environments_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_eval_environments agent_eval_environments_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_environments
    ADD CONSTRAINT agent_eval_environments_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_eval_experiment_benchmarks agent_eval_experiment_benchmarks_benchmark_id_agent_eval_benchm; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_experiment_benchmarks
    ADD CONSTRAINT agent_eval_experiment_benchmarks_benchmark_id_agent_eval_benchm FOREIGN KEY (benchmark_id) REFERENCES public.agent_eval_benchmarks(id) ON DELETE CASCADE;


--
-- Name: agent_eval_experiment_benchmarks agent_eval_experiment_benchmarks_experiment_id_agent_eval_exper; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_experiment_benchmarks
    ADD CONSTRAINT agent_eval_experiment_benchmarks_experiment_id_agent_eval_exper FOREIGN KEY (experiment_id) REFERENCES public.agent_eval_experiments(id) ON DELETE CASCADE;


--
-- Name: agent_eval_experiment_benchmarks agent_eval_experiment_benchmarks_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_experiment_benchmarks
    ADD CONSTRAINT agent_eval_experiment_benchmarks_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_eval_experiment_benchmarks agent_eval_experiment_benchmarks_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_experiment_benchmarks
    ADD CONSTRAINT agent_eval_experiment_benchmarks_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_eval_experiments agent_eval_experiments_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_experiments
    ADD CONSTRAINT agent_eval_experiments_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_eval_experiments agent_eval_experiments_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_experiments
    ADD CONSTRAINT agent_eval_experiments_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_eval_memories agent_eval_memories_run_id_agent_eval_runs_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_memories
    ADD CONSTRAINT agent_eval_memories_run_id_agent_eval_runs_id_fk FOREIGN KEY (run_id) REFERENCES public.agent_eval_runs(id) ON DELETE CASCADE;


--
-- Name: agent_eval_memories agent_eval_memories_thread_id_threads_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_memories
    ADD CONSTRAINT agent_eval_memories_thread_id_threads_id_fk FOREIGN KEY (thread_id) REFERENCES public.threads(id) ON DELETE SET NULL;


--
-- Name: agent_eval_memories agent_eval_memories_topic_id_topics_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_memories
    ADD CONSTRAINT agent_eval_memories_topic_id_topics_id_fk FOREIGN KEY (topic_id) REFERENCES public.topics(id) ON DELETE SET NULL;


--
-- Name: agent_eval_memories agent_eval_memories_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_memories
    ADD CONSTRAINT agent_eval_memories_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_eval_memories agent_eval_memories_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_memories
    ADD CONSTRAINT agent_eval_memories_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_eval_run_topics agent_eval_run_topics_run_id_agent_eval_runs_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_run_topics
    ADD CONSTRAINT agent_eval_run_topics_run_id_agent_eval_runs_id_fk FOREIGN KEY (run_id) REFERENCES public.agent_eval_runs(id) ON DELETE CASCADE;


--
-- Name: agent_eval_run_topics agent_eval_run_topics_test_case_id_agent_eval_test_cases_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_run_topics
    ADD CONSTRAINT agent_eval_run_topics_test_case_id_agent_eval_test_cases_id_fk FOREIGN KEY (test_case_id) REFERENCES public.agent_eval_test_cases(id) ON DELETE CASCADE;


--
-- Name: agent_eval_run_topics agent_eval_run_topics_topic_id_topics_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_run_topics
    ADD CONSTRAINT agent_eval_run_topics_topic_id_topics_id_fk FOREIGN KEY (topic_id) REFERENCES public.topics(id) ON DELETE CASCADE;


--
-- Name: agent_eval_run_topics agent_eval_run_topics_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_run_topics
    ADD CONSTRAINT agent_eval_run_topics_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_eval_run_topics agent_eval_run_topics_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_run_topics
    ADD CONSTRAINT agent_eval_run_topics_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_eval_runs agent_eval_runs_dataset_id_agent_eval_datasets_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_runs
    ADD CONSTRAINT agent_eval_runs_dataset_id_agent_eval_datasets_id_fk FOREIGN KEY (dataset_id) REFERENCES public.agent_eval_datasets(id) ON DELETE CASCADE;


--
-- Name: agent_eval_runs agent_eval_runs_experiment_id_agent_eval_experiments_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_runs
    ADD CONSTRAINT agent_eval_runs_experiment_id_agent_eval_experiments_id_fk FOREIGN KEY (experiment_id) REFERENCES public.agent_eval_experiments(id);


--
-- Name: agent_eval_runs agent_eval_runs_parent_run_id_agent_eval_runs_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_runs
    ADD CONSTRAINT agent_eval_runs_parent_run_id_agent_eval_runs_id_fk FOREIGN KEY (parent_run_id) REFERENCES public.agent_eval_runs(id);


--
-- Name: agent_eval_runs agent_eval_runs_target_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_runs
    ADD CONSTRAINT agent_eval_runs_target_agent_id_agents_id_fk FOREIGN KEY (target_agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: agent_eval_runs agent_eval_runs_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_runs
    ADD CONSTRAINT agent_eval_runs_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_eval_runs agent_eval_runs_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_runs
    ADD CONSTRAINT agent_eval_runs_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_eval_test_cases agent_eval_test_cases_dataset_id_agent_eval_datasets_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_test_cases
    ADD CONSTRAINT agent_eval_test_cases_dataset_id_agent_eval_datasets_id_fk FOREIGN KEY (dataset_id) REFERENCES public.agent_eval_datasets(id) ON DELETE CASCADE;


--
-- Name: agent_eval_test_cases agent_eval_test_cases_environment_id_agent_eval_environments_id; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_test_cases
    ADD CONSTRAINT agent_eval_test_cases_environment_id_agent_eval_environments_id FOREIGN KEY (environment_id) REFERENCES public.agent_eval_environments(id) ON DELETE SET NULL;


--
-- Name: agent_eval_test_cases agent_eval_test_cases_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_test_cases
    ADD CONSTRAINT agent_eval_test_cases_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_eval_test_cases agent_eval_test_cases_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_eval_test_cases
    ADD CONSTRAINT agent_eval_test_cases_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_history_job_agents agent_history_job_agents_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_history_job_agents
    ADD CONSTRAINT agent_history_job_agents_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: agent_history_job_agents agent_history_job_agents_job_id_agent_history_jobs_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_history_job_agents
    ADD CONSTRAINT agent_history_job_agents_job_id_agent_history_jobs_id_fk FOREIGN KEY (job_id) REFERENCES public.agent_history_jobs(id) ON DELETE CASCADE;


--
-- Name: agent_history_job_groups agent_history_job_groups_group_id_chat_groups_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_history_job_groups
    ADD CONSTRAINT agent_history_job_groups_group_id_chat_groups_id_fk FOREIGN KEY (group_id) REFERENCES public.chat_groups(id) ON DELETE CASCADE;


--
-- Name: agent_history_job_groups agent_history_job_groups_job_id_agent_history_jobs_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_history_job_groups
    ADD CONSTRAINT agent_history_job_groups_job_id_agent_history_jobs_id_fk FOREIGN KEY (job_id) REFERENCES public.agent_history_jobs(id) ON DELETE CASCADE;


--
-- Name: agent_history_job_topics agent_history_job_topics_job_id_agent_history_jobs_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_history_job_topics
    ADD CONSTRAINT agent_history_job_topics_job_id_agent_history_jobs_id_fk FOREIGN KEY (job_id) REFERENCES public.agent_history_jobs(id) ON DELETE CASCADE;


--
-- Name: agent_history_job_topics agent_history_job_topics_topic_id_topics_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_history_job_topics
    ADD CONSTRAINT agent_history_job_topics_topic_id_topics_id_fk FOREIGN KEY (topic_id) REFERENCES public.topics(id) ON DELETE CASCADE;


--
-- Name: agent_inbox_messages agent_inbox_messages_account_id_agent_accounts_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_inbox_messages
    ADD CONSTRAINT agent_inbox_messages_account_id_agent_accounts_id_fk FOREIGN KEY (account_id) REFERENCES public.agent_accounts(id) ON DELETE CASCADE;


--
-- Name: agent_inbox_messages agent_inbox_messages_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_inbox_messages
    ADD CONSTRAINT agent_inbox_messages_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: agent_inbox_messages agent_inbox_messages_topic_id_topics_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_inbox_messages
    ADD CONSTRAINT agent_inbox_messages_topic_id_topics_id_fk FOREIGN KEY (topic_id) REFERENCES public.topics(id) ON DELETE SET NULL;


--
-- Name: agent_inbox_messages agent_inbox_messages_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_inbox_messages
    ADD CONSTRAINT agent_inbox_messages_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_inbox_messages agent_inbox_messages_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_inbox_messages
    ADD CONSTRAINT agent_inbox_messages_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_intervention_resolutions agent_intervention_resolutions_operation_id_agent_operations_id; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_intervention_resolutions
    ADD CONSTRAINT agent_intervention_resolutions_operation_id_agent_operations_id FOREIGN KEY (operation_id) REFERENCES public.agent_operations(id) ON DELETE CASCADE;


--
-- Name: agent_intervention_resolutions agent_intervention_resolutions_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_intervention_resolutions
    ADD CONSTRAINT agent_intervention_resolutions_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_intervention_resolutions agent_intervention_resolutions_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_intervention_resolutions
    ADD CONSTRAINT agent_intervention_resolutions_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_interventions agent_interventions_operation_id_agent_operations_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_interventions
    ADD CONSTRAINT agent_interventions_operation_id_agent_operations_id_fk FOREIGN KEY (operation_id) REFERENCES public.agent_operations(id) ON DELETE CASCADE;


--
-- Name: agent_interventions agent_interventions_resolution_id_agent_intervention_resolution; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_interventions
    ADD CONSTRAINT agent_interventions_resolution_id_agent_intervention_resolution FOREIGN KEY (resolution_id) REFERENCES public.agent_intervention_resolutions(id) ON DELETE SET NULL;


--
-- Name: agent_interventions agent_interventions_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_interventions
    ADD CONSTRAINT agent_interventions_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_interventions agent_interventions_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_interventions
    ADD CONSTRAINT agent_interventions_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_label_assignments agent_label_assignments_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_label_assignments
    ADD CONSTRAINT agent_label_assignments_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: agent_label_assignments agent_label_assignments_label_id_agent_labels_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_label_assignments
    ADD CONSTRAINT agent_label_assignments_label_id_agent_labels_id_fk FOREIGN KEY (label_id) REFERENCES public.agent_labels(id) ON DELETE CASCADE;


--
-- Name: agent_label_assignments agent_label_assignments_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_label_assignments
    ADD CONSTRAINT agent_label_assignments_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_label_assignments agent_label_assignments_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_label_assignments
    ADD CONSTRAINT agent_label_assignments_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_labels agent_labels_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_labels
    ADD CONSTRAINT agent_labels_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_labels agent_labels_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_labels
    ADD CONSTRAINT agent_labels_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_mails agent_mails_account_id_agent_accounts_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_mails
    ADD CONSTRAINT agent_mails_account_id_agent_accounts_id_fk FOREIGN KEY (account_id) REFERENCES public.agent_accounts(id) ON DELETE CASCADE;


--
-- Name: agent_mails agent_mails_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_mails
    ADD CONSTRAINT agent_mails_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: agent_mails agent_mails_signal_id_signals_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_mails
    ADD CONSTRAINT agent_mails_signal_id_signals_id_fk FOREIGN KEY (signal_id) REFERENCES public.signals(id) ON DELETE SET NULL;


--
-- Name: agent_mails agent_mails_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_mails
    ADD CONSTRAINT agent_mails_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_mails agent_mails_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_mails
    ADD CONSTRAINT agent_mails_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_operations agent_operations_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_operations
    ADD CONSTRAINT agent_operations_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE SET NULL;


--
-- Name: agent_operations agent_operations_chat_group_id_chat_groups_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_operations
    ADD CONSTRAINT agent_operations_chat_group_id_chat_groups_id_fk FOREIGN KEY (chat_group_id) REFERENCES public.chat_groups(id) ON DELETE SET NULL;


--
-- Name: agent_operations agent_operations_task_id_tasks_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_operations
    ADD CONSTRAINT agent_operations_task_id_tasks_id_fk FOREIGN KEY (task_id) REFERENCES public.tasks(id) ON DELETE SET NULL;


--
-- Name: agent_operations agent_operations_thread_id_threads_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_operations
    ADD CONSTRAINT agent_operations_thread_id_threads_id_fk FOREIGN KEY (thread_id) REFERENCES public.threads(id) ON DELETE SET NULL;


--
-- Name: agent_operations agent_operations_topic_id_topics_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_operations
    ADD CONSTRAINT agent_operations_topic_id_topics_id_fk FOREIGN KEY (topic_id) REFERENCES public.topics(id) ON DELETE SET NULL;


--
-- Name: agent_operations agent_operations_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_operations
    ADD CONSTRAINT agent_operations_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_provider_account_logins agent_provider_account_logins_account_id_agent_provider_account; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_provider_account_logins
    ADD CONSTRAINT agent_provider_account_logins_account_id_agent_provider_account FOREIGN KEY (account_id) REFERENCES public.agent_provider_accounts(id) ON DELETE CASCADE;


--
-- Name: agent_provider_account_logins agent_provider_account_logins_device_id_devices_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_provider_account_logins
    ADD CONSTRAINT agent_provider_account_logins_device_id_devices_id_fk FOREIGN KEY (device_id) REFERENCES public.devices(id) ON DELETE CASCADE;


--
-- Name: agent_provider_account_logins agent_provider_account_logins_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_provider_account_logins
    ADD CONSTRAINT agent_provider_account_logins_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_provider_account_logins agent_provider_account_logins_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_provider_account_logins
    ADD CONSTRAINT agent_provider_account_logins_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_provider_accounts agent_provider_accounts_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_provider_accounts
    ADD CONSTRAINT agent_provider_accounts_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_provider_accounts agent_provider_accounts_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_provider_accounts
    ADD CONSTRAINT agent_provider_accounts_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_quota_calibrations agent_quota_calibrations_account_id_agent_provider_accounts_id_; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_quota_calibrations
    ADD CONSTRAINT agent_quota_calibrations_account_id_agent_provider_accounts_id_ FOREIGN KEY (account_id) REFERENCES public.agent_provider_accounts(id) ON DELETE CASCADE;


--
-- Name: agent_quota_calibrations agent_quota_calibrations_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_quota_calibrations
    ADD CONSTRAINT agent_quota_calibrations_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_quota_calibrations agent_quota_calibrations_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_quota_calibrations
    ADD CONSTRAINT agent_quota_calibrations_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_quota_snapshots agent_quota_snapshots_account_id_agent_provider_accounts_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_quota_snapshots
    ADD CONSTRAINT agent_quota_snapshots_account_id_agent_provider_accounts_id_fk FOREIGN KEY (account_id) REFERENCES public.agent_provider_accounts(id) ON DELETE CASCADE;


--
-- Name: agent_quota_snapshots agent_quota_snapshots_device_id_devices_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_quota_snapshots
    ADD CONSTRAINT agent_quota_snapshots_device_id_devices_id_fk FOREIGN KEY (device_id) REFERENCES public.devices(id) ON DELETE SET NULL;


--
-- Name: agent_quota_snapshots agent_quota_snapshots_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_quota_snapshots
    ADD CONSTRAINT agent_quota_snapshots_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_quota_snapshots agent_quota_snapshots_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_quota_snapshots
    ADD CONSTRAINT agent_quota_snapshots_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_quota_usage_ledger agent_quota_usage_ledger_account_id_agent_provider_accounts_id_; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_quota_usage_ledger
    ADD CONSTRAINT agent_quota_usage_ledger_account_id_agent_provider_accounts_id_ FOREIGN KEY (account_id) REFERENCES public.agent_provider_accounts(id) ON DELETE SET NULL;


--
-- Name: agent_quota_usage_ledger agent_quota_usage_ledger_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_quota_usage_ledger
    ADD CONSTRAINT agent_quota_usage_ledger_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE SET NULL;


--
-- Name: agent_quota_usage_ledger agent_quota_usage_ledger_message_id_messages_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_quota_usage_ledger
    ADD CONSTRAINT agent_quota_usage_ledger_message_id_messages_id_fk FOREIGN KEY (message_id) REFERENCES public.messages(id) ON DELETE SET NULL;


--
-- Name: agent_quota_usage_ledger agent_quota_usage_ledger_operation_id_agent_operations_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_quota_usage_ledger
    ADD CONSTRAINT agent_quota_usage_ledger_operation_id_agent_operations_id_fk FOREIGN KEY (operation_id) REFERENCES public.agent_operations(id) ON DELETE SET NULL;


--
-- Name: agent_quota_usage_ledger agent_quota_usage_ledger_topic_id_topics_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_quota_usage_ledger
    ADD CONSTRAINT agent_quota_usage_ledger_topic_id_topics_id_fk FOREIGN KEY (topic_id) REFERENCES public.topics(id) ON DELETE SET NULL;


--
-- Name: agent_quota_usage_ledger agent_quota_usage_ledger_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_quota_usage_ledger
    ADD CONSTRAINT agent_quota_usage_ledger_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_quota_usage_ledger agent_quota_usage_ledger_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_quota_usage_ledger
    ADD CONSTRAINT agent_quota_usage_ledger_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_quota_windows agent_quota_windows_account_id_agent_provider_accounts_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_quota_windows
    ADD CONSTRAINT agent_quota_windows_account_id_agent_provider_accounts_id_fk FOREIGN KEY (account_id) REFERENCES public.agent_provider_accounts(id) ON DELETE CASCADE;


--
-- Name: agent_quota_windows agent_quota_windows_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_quota_windows
    ADD CONSTRAINT agent_quota_windows_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_quota_windows agent_quota_windows_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_quota_windows
    ADD CONSTRAINT agent_quota_windows_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_share_grants agent_share_grants_share_id_agent_shares_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_share_grants
    ADD CONSTRAINT agent_share_grants_share_id_agent_shares_id_fk FOREIGN KEY (share_id) REFERENCES public.agent_shares(id) ON DELETE CASCADE;


--
-- Name: agent_share_grants agent_share_grants_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_share_grants
    ADD CONSTRAINT agent_share_grants_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_shares agent_shares_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_shares
    ADD CONSTRAINT agent_shares_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: agent_skill_bindings agent_skill_bindings_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_skill_bindings
    ADD CONSTRAINT agent_skill_bindings_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: agent_skill_bindings agent_skill_bindings_skill_id_agent_skills_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_skill_bindings
    ADD CONSTRAINT agent_skill_bindings_skill_id_agent_skills_id_fk FOREIGN KEY (skill_id) REFERENCES public.agent_skills(id) ON DELETE CASCADE;


--
-- Name: agent_skill_bindings agent_skill_bindings_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_skill_bindings
    ADD CONSTRAINT agent_skill_bindings_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_skill_bindings agent_skill_bindings_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_skill_bindings
    ADD CONSTRAINT agent_skill_bindings_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_skill_versions agent_skill_versions_skill_id_agent_skills_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_skill_versions
    ADD CONSTRAINT agent_skill_versions_skill_id_agent_skills_id_fk FOREIGN KEY (skill_id) REFERENCES public.agent_skills(id) ON DELETE CASCADE;


--
-- Name: agent_skill_versions agent_skill_versions_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_skill_versions
    ADD CONSTRAINT agent_skill_versions_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_skill_versions agent_skill_versions_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_skill_versions
    ADD CONSTRAINT agent_skill_versions_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_skill_versions agent_skill_versions_zip_file_hash_global_files_hash_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_skill_versions
    ADD CONSTRAINT agent_skill_versions_zip_file_hash_global_files_hash_id_fk FOREIGN KEY (zip_file_hash) REFERENCES public.global_files(hash_id) ON DELETE SET NULL;


--
-- Name: agent_skills agent_skills_draft_document_id_documents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_skills
    ADD CONSTRAINT agent_skills_draft_document_id_documents_id_fk FOREIGN KEY (draft_document_id) REFERENCES public.documents(id) ON DELETE SET NULL NOT VALID;


--
-- Name: agent_skills agent_skills_owner_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_skills
    ADD CONSTRAINT agent_skills_owner_agent_id_agents_id_fk FOREIGN KEY (owner_agent_id) REFERENCES public.agents(id) ON DELETE CASCADE NOT VALID;


--
-- Name: agent_skills agent_skills_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_skills
    ADD CONSTRAINT agent_skills_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agent_skills agent_skills_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_skills
    ADD CONSTRAINT agent_skills_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_skills agent_skills_zip_file_hash_global_files_hash_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_skills
    ADD CONSTRAINT agent_skills_zip_file_hash_global_files_hash_id_fk FOREIGN KEY (zip_file_hash) REFERENCES public.global_files(hash_id) ON DELETE SET NULL;


--
-- Name: agents_files agents_files_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agents_files
    ADD CONSTRAINT agents_files_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: agents_files agents_files_file_id_files_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agents_files
    ADD CONSTRAINT agents_files_file_id_files_id_fk FOREIGN KEY (file_id) REFERENCES public.files(id) ON DELETE CASCADE;


--
-- Name: agents_files agents_files_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agents_files
    ADD CONSTRAINT agents_files_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agents_files agents_files_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agents_files
    ADD CONSTRAINT agents_files_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agents_knowledge_bases agents_knowledge_bases_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agents_knowledge_bases
    ADD CONSTRAINT agents_knowledge_bases_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: agents_knowledge_bases agents_knowledge_bases_knowledge_base_id_knowledge_bases_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agents_knowledge_bases
    ADD CONSTRAINT agents_knowledge_bases_knowledge_base_id_knowledge_bases_id_fk FOREIGN KEY (knowledge_base_id) REFERENCES public.knowledge_bases(id) ON DELETE CASCADE;


--
-- Name: agents_knowledge_bases agents_knowledge_bases_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agents_knowledge_bases
    ADD CONSTRAINT agents_knowledge_bases_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agents_knowledge_bases agents_knowledge_bases_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agents_knowledge_bases
    ADD CONSTRAINT agents_knowledge_bases_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agents agents_session_group_id_session_groups_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agents
    ADD CONSTRAINT agents_session_group_id_session_groups_id_fk FOREIGN KEY (session_group_id) REFERENCES public.session_groups(id) ON DELETE SET NULL;


--
-- Name: agents_to_sessions agents_to_sessions_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agents_to_sessions
    ADD CONSTRAINT agents_to_sessions_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: agents_to_sessions agents_to_sessions_session_id_sessions_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agents_to_sessions
    ADD CONSTRAINT agents_to_sessions_session_id_sessions_id_fk FOREIGN KEY (session_id) REFERENCES public.sessions(id) ON DELETE CASCADE;


--
-- Name: agents_to_sessions agents_to_sessions_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agents_to_sessions
    ADD CONSTRAINT agents_to_sessions_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agents_to_sessions agents_to_sessions_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agents_to_sessions
    ADD CONSTRAINT agents_to_sessions_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: agents agents_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agents
    ADD CONSTRAINT agents_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: agents agents_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agents
    ADD CONSTRAINT agents_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: ai_models ai_models_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_models
    ADD CONSTRAINT ai_models_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: ai_models ai_models_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_models
    ADD CONSTRAINT ai_models_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: ai_providers ai_providers_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_providers
    ADD CONSTRAINT ai_providers_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: ai_providers ai_providers_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_providers
    ADD CONSTRAINT ai_providers_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: api_keys api_keys_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.api_keys
    ADD CONSTRAINT api_keys_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: api_keys api_keys_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.api_keys
    ADD CONSTRAINT api_keys_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: artboard_boards artboard_boards_artboard_id_artboards_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_boards
    ADD CONSTRAINT artboard_boards_artboard_id_artboards_id_fk FOREIGN KEY (artboard_id) REFERENCES public.artboards(id) ON DELETE CASCADE;


--
-- Name: artboard_boards artboard_boards_group_id_artboard_groups_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_boards
    ADD CONSTRAINT artboard_boards_group_id_artboard_groups_id_fk FOREIGN KEY (group_id) REFERENCES public.artboard_groups(id);


--
-- Name: artboard_boards artboard_boards_page_id_artboard_pages_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_boards
    ADD CONSTRAINT artboard_boards_page_id_artboard_pages_id_fk FOREIGN KEY (page_id) REFERENCES public.artboard_pages(id);


--
-- Name: artboard_boards artboard_boards_project_id_projects_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_boards
    ADD CONSTRAINT artboard_boards_project_id_projects_id_fk FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE SET NULL;


--
-- Name: artboard_boards artboard_boards_round_id_artboard_rounds_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_boards
    ADD CONSTRAINT artboard_boards_round_id_artboard_rounds_id_fk FOREIGN KEY (round_id) REFERENCES public.artboard_rounds(id) ON DELETE SET NULL;


--
-- Name: artboard_boards artboard_boards_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_boards
    ADD CONSTRAINT artboard_boards_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: artboard_boards artboard_boards_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_boards
    ADD CONSTRAINT artboard_boards_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: artboard_comments artboard_comments_artboard_id_artboards_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_comments
    ADD CONSTRAINT artboard_comments_artboard_id_artboards_id_fk FOREIGN KEY (artboard_id) REFERENCES public.artboards(id) ON DELETE CASCADE;


--
-- Name: artboard_comments artboard_comments_author_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_comments
    ADD CONSTRAINT artboard_comments_author_agent_id_agents_id_fk FOREIGN KEY (author_agent_id) REFERENCES public.agents(id) ON DELETE SET NULL;


--
-- Name: artboard_comments artboard_comments_author_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_comments
    ADD CONSTRAINT artboard_comments_author_user_id_users_id_fk FOREIGN KEY (author_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: artboard_comments artboard_comments_board_id_artboard_boards_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_comments
    ADD CONSTRAINT artboard_comments_board_id_artboard_boards_id_fk FOREIGN KEY (board_id) REFERENCES public.artboard_boards(id) ON DELETE SET NULL;


--
-- Name: artboard_comments artboard_comments_group_id_artboard_groups_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_comments
    ADD CONSTRAINT artboard_comments_group_id_artboard_groups_id_fk FOREIGN KEY (group_id) REFERENCES public.artboard_groups(id) ON DELETE SET NULL;


--
-- Name: artboard_comments artboard_comments_page_id_artboard_pages_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_comments
    ADD CONSTRAINT artboard_comments_page_id_artboard_pages_id_fk FOREIGN KEY (page_id) REFERENCES public.artboard_pages(id);


--
-- Name: artboard_comments artboard_comments_parent_comment_id_artboard_comments_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_comments
    ADD CONSTRAINT artboard_comments_parent_comment_id_artboard_comments_id_fk FOREIGN KEY (parent_comment_id) REFERENCES public.artboard_comments(id) ON DELETE CASCADE;


--
-- Name: artboard_comments artboard_comments_resolved_by_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_comments
    ADD CONSTRAINT artboard_comments_resolved_by_user_id_users_id_fk FOREIGN KEY (resolved_by_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: artboard_comments artboard_comments_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_comments
    ADD CONSTRAINT artboard_comments_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: artboard_comments artboard_comments_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_comments
    ADD CONSTRAINT artboard_comments_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: artboard_edges artboard_edges_artboard_id_artboards_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_edges
    ADD CONSTRAINT artboard_edges_artboard_id_artboards_id_fk FOREIGN KEY (artboard_id) REFERENCES public.artboards(id) ON DELETE CASCADE;


--
-- Name: artboard_edges artboard_edges_source_board_id_artboard_boards_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_edges
    ADD CONSTRAINT artboard_edges_source_board_id_artboard_boards_id_fk FOREIGN KEY (source_board_id) REFERENCES public.artboard_boards(id) ON DELETE CASCADE;


--
-- Name: artboard_edges artboard_edges_target_board_id_artboard_boards_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_edges
    ADD CONSTRAINT artboard_edges_target_board_id_artboard_boards_id_fk FOREIGN KEY (target_board_id) REFERENCES public.artboard_boards(id) ON DELETE CASCADE;


--
-- Name: artboard_edges artboard_edges_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_edges
    ADD CONSTRAINT artboard_edges_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: artboard_edges artboard_edges_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_edges
    ADD CONSTRAINT artboard_edges_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: artboard_groups artboard_groups_artboard_id_artboards_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_groups
    ADD CONSTRAINT artboard_groups_artboard_id_artboards_id_fk FOREIGN KEY (artboard_id) REFERENCES public.artboards(id) ON DELETE CASCADE;


--
-- Name: artboard_groups artboard_groups_page_id_artboard_pages_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_groups
    ADD CONSTRAINT artboard_groups_page_id_artboard_pages_id_fk FOREIGN KEY (page_id) REFERENCES public.artboard_pages(id);


--
-- Name: artboard_groups artboard_groups_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_groups
    ADD CONSTRAINT artboard_groups_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: artboard_groups artboard_groups_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_groups
    ADD CONSTRAINT artboard_groups_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: artboard_pages artboard_pages_artboard_id_artboards_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_pages
    ADD CONSTRAINT artboard_pages_artboard_id_artboards_id_fk FOREIGN KEY (artboard_id) REFERENCES public.artboards(id) ON DELETE CASCADE;


--
-- Name: artboard_pages artboard_pages_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_pages
    ADD CONSTRAINT artboard_pages_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: artboard_pages artboard_pages_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_pages
    ADD CONSTRAINT artboard_pages_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: artboard_rounds artboard_rounds_artboard_id_artboards_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_rounds
    ADD CONSTRAINT artboard_rounds_artboard_id_artboards_id_fk FOREIGN KEY (artboard_id) REFERENCES public.artboards(id) ON DELETE CASCADE;


--
-- Name: artboard_rounds artboard_rounds_chosen_board_id_artboard_boards_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_rounds
    ADD CONSTRAINT artboard_rounds_chosen_board_id_artboard_boards_id_fk FOREIGN KEY (chosen_board_id) REFERENCES public.artboard_boards(id) ON DELETE SET NULL;


--
-- Name: artboard_rounds artboard_rounds_page_id_artboard_pages_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_rounds
    ADD CONSTRAINT artboard_rounds_page_id_artboard_pages_id_fk FOREIGN KEY (page_id) REFERENCES public.artboard_pages(id);


--
-- Name: artboard_rounds artboard_rounds_recommended_board_id_artboard_boards_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_rounds
    ADD CONSTRAINT artboard_rounds_recommended_board_id_artboard_boards_id_fk FOREIGN KEY (recommended_board_id) REFERENCES public.artboard_boards(id) ON DELETE SET NULL;


--
-- Name: artboard_rounds artboard_rounds_selected_by_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_rounds
    ADD CONSTRAINT artboard_rounds_selected_by_users_id_fk FOREIGN KEY (selected_by) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: artboard_rounds artboard_rounds_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_rounds
    ADD CONSTRAINT artboard_rounds_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: artboard_rounds artboard_rounds_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboard_rounds
    ADD CONSTRAINT artboard_rounds_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: artboards artboards_acceptance_id_acceptances_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboards
    ADD CONSTRAINT artboards_acceptance_id_acceptances_id_fk FOREIGN KEY (acceptance_id) REFERENCES public.acceptances(id) ON DELETE SET NULL;


--
-- Name: artboards artboards_project_id_projects_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboards
    ADD CONSTRAINT artboards_project_id_projects_id_fk FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE SET NULL;


--
-- Name: artboards artboards_task_id_tasks_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboards
    ADD CONSTRAINT artboards_task_id_tasks_id_fk FOREIGN KEY (task_id) REFERENCES public.tasks(id) ON DELETE SET NULL;


--
-- Name: artboards artboards_topic_id_topics_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboards
    ADD CONSTRAINT artboards_topic_id_topics_id_fk FOREIGN KEY (topic_id) REFERENCES public.topics(id) ON DELETE SET NULL;


--
-- Name: artboards artboards_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboards
    ADD CONSTRAINT artboards_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: artboards artboards_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artboards
    ADD CONSTRAINT artboards_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: async_tasks async_tasks_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.async_tasks
    ADD CONSTRAINT async_tasks_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: async_tasks async_tasks_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.async_tasks
    ADD CONSTRAINT async_tasks_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: auth_sessions auth_sessions_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.auth_sessions
    ADD CONSTRAINT auth_sessions_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: briefs briefs_cron_job_id_agent_cron_jobs_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.briefs
    ADD CONSTRAINT briefs_cron_job_id_agent_cron_jobs_id_fk FOREIGN KEY (cron_job_id) REFERENCES public.agent_cron_jobs(id) ON DELETE CASCADE;


--
-- Name: briefs briefs_task_id_tasks_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.briefs
    ADD CONSTRAINT briefs_task_id_tasks_id_fk FOREIGN KEY (task_id) REFERENCES public.tasks(id) ON DELETE CASCADE;


--
-- Name: briefs briefs_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.briefs
    ADD CONSTRAINT briefs_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: briefs briefs_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.briefs
    ADD CONSTRAINT briefs_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: channel_agent_grants channel_agent_grants_channel_id_channels_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_agent_grants
    ADD CONSTRAINT channel_agent_grants_channel_id_channels_id_fk FOREIGN KEY (channel_id) REFERENCES public.channels(id) ON DELETE CASCADE;


--
-- Name: channel_agent_grants channel_agent_grants_grantee_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_agent_grants
    ADD CONSTRAINT channel_agent_grants_grantee_fk FOREIGN KEY (channel_id, grantee_member_id) REFERENCES public.channel_members(channel_id, id) ON DELETE CASCADE;


--
-- Name: channel_agent_grants channel_agent_grants_member_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_agent_grants
    ADD CONSTRAINT channel_agent_grants_member_fk FOREIGN KEY (channel_id, member_id) REFERENCES public.channel_members(channel_id, id) ON DELETE CASCADE;


--
-- Name: channel_agent_grants channel_agent_grants_owner_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_agent_grants
    ADD CONSTRAINT channel_agent_grants_owner_id_users_id_fk FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: channel_agent_grants channel_agent_grants_requester_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_agent_grants
    ADD CONSTRAINT channel_agent_grants_requester_fk FOREIGN KEY (channel_id, requested_by_member_id) REFERENCES public.channel_members(channel_id, id);


--
-- Name: channel_agent_grants channel_agent_grants_thread_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_agent_grants
    ADD CONSTRAINT channel_agent_grants_thread_fk FOREIGN KEY (channel_id, thread_id) REFERENCES public.channel_threads(channel_id, id) ON DELETE CASCADE;


--
-- Name: channel_audit channel_audit_channel_id_channels_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_audit
    ADD CONSTRAINT channel_audit_channel_id_channels_id_fk FOREIGN KEY (channel_id) REFERENCES public.channels(id) ON DELETE CASCADE;


--
-- Name: channel_credential_grants channel_credential_grants_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_credential_grants
    ADD CONSTRAINT channel_credential_grants_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: channel_credential_grants channel_credential_grants_channel_id_channels_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_credential_grants
    ADD CONSTRAINT channel_credential_grants_channel_id_channels_id_fk FOREIGN KEY (channel_id) REFERENCES public.channels(id) ON DELETE CASCADE;


--
-- Name: channel_credential_grants channel_credential_grants_grantor_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_credential_grants
    ADD CONSTRAINT channel_credential_grants_grantor_id_users_id_fk FOREIGN KEY (grantor_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: channel_credential_grants channel_credential_grants_last_used_by_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_credential_grants
    ADD CONSTRAINT channel_credential_grants_last_used_by_users_id_fk FOREIGN KEY (last_used_by) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: channel_credential_grants channel_credential_grants_requester_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_credential_grants
    ADD CONSTRAINT channel_credential_grants_requester_id_users_id_fk FOREIGN KEY (requester_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: channel_credential_grants channel_credential_grants_thread_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_credential_grants
    ADD CONSTRAINT channel_credential_grants_thread_fk FOREIGN KEY (channel_id, thread_id) REFERENCES public.channel_threads(channel_id, id) ON DELETE CASCADE;


--
-- Name: channel_credential_grants channel_credential_grants_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_credential_grants
    ADD CONSTRAINT channel_credential_grants_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: channel_jobs channel_jobs_channel_id_channels_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_jobs
    ADD CONSTRAINT channel_jobs_channel_id_channels_id_fk FOREIGN KEY (channel_id) REFERENCES public.channels(id) ON DELETE CASCADE;


--
-- Name: channel_jobs channel_jobs_member_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_jobs
    ADD CONSTRAINT channel_jobs_member_fk FOREIGN KEY (channel_id, member_id) REFERENCES public.channel_members(channel_id, id);


--
-- Name: channel_jobs channel_jobs_message_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_jobs
    ADD CONSTRAINT channel_jobs_message_fk FOREIGN KEY (channel_id, message_id) REFERENCES public.channel_messages(channel_id, id);


--
-- Name: channel_jobs channel_jobs_operation_id_agent_operations_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_jobs
    ADD CONSTRAINT channel_jobs_operation_id_agent_operations_id_fk FOREIGN KEY (operation_id) REFERENCES public.agent_operations(id) ON DELETE SET NULL;


--
-- Name: channel_jobs channel_jobs_requester_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_jobs
    ADD CONSTRAINT channel_jobs_requester_fk FOREIGN KEY (channel_id, requester_member_id) REFERENCES public.channel_members(channel_id, id);


--
-- Name: channel_jobs channel_jobs_thread_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_jobs
    ADD CONSTRAINT channel_jobs_thread_fk FOREIGN KEY (channel_id, thread_id) REFERENCES public.channel_threads(channel_id, id);


--
-- Name: channel_jobs channel_jobs_topic_id_topics_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_jobs
    ADD CONSTRAINT channel_jobs_topic_id_topics_id_fk FOREIGN KEY (topic_id) REFERENCES public.topics(id) ON DELETE SET NULL;


--
-- Name: channel_member_grants channel_member_grants_channel_id_channels_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_member_grants
    ADD CONSTRAINT channel_member_grants_channel_id_channels_id_fk FOREIGN KEY (channel_id) REFERENCES public.channels(id) ON DELETE CASCADE;


--
-- Name: channel_member_grants channel_member_grants_device_owner_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_member_grants
    ADD CONSTRAINT channel_member_grants_device_owner_id_users_id_fk FOREIGN KEY (device_owner_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: channel_member_grants channel_member_grants_member_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_member_grants
    ADD CONSTRAINT channel_member_grants_member_fk FOREIGN KEY (channel_id, member_id) REFERENCES public.channel_members(channel_id, id);


--
-- Name: channel_member_grants channel_member_grants_requester_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_member_grants
    ADD CONSTRAINT channel_member_grants_requester_fk FOREIGN KEY (channel_id, requested_by_member_id) REFERENCES public.channel_members(channel_id, id);


--
-- Name: channel_members channel_members_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_members
    ADD CONSTRAINT channel_members_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE SET NULL;


--
-- Name: channel_members channel_members_channel_id_channels_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_members
    ADD CONSTRAINT channel_members_channel_id_channels_id_fk FOREIGN KEY (channel_id) REFERENCES public.channels(id) ON DELETE CASCADE;


--
-- Name: channel_members channel_members_section_id_channel_sections_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_members
    ADD CONSTRAINT channel_members_section_id_channel_sections_id_fk FOREIGN KEY (section_id) REFERENCES public.channel_sections(id) ON DELETE SET NULL;


--
-- Name: channel_members channel_members_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_members
    ADD CONSTRAINT channel_members_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: channel_message_favorites channel_message_favorites_channel_id_channels_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_message_favorites
    ADD CONSTRAINT channel_message_favorites_channel_id_channels_id_fk FOREIGN KEY (channel_id) REFERENCES public.channels(id) ON DELETE SET NULL;


--
-- Name: channel_message_favorites channel_message_favorites_message_id_channel_messages_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_message_favorites
    ADD CONSTRAINT channel_message_favorites_message_id_channel_messages_id_fk FOREIGN KEY (message_id) REFERENCES public.channel_messages(id) ON DELETE SET NULL;


--
-- Name: channel_message_favorites channel_message_favorites_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_message_favorites
    ADD CONSTRAINT channel_message_favorites_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: channel_message_files channel_message_files_file_id_files_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_message_files
    ADD CONSTRAINT channel_message_files_file_id_files_id_fk FOREIGN KEY (file_id) REFERENCES public.files(id) ON DELETE CASCADE;


--
-- Name: channel_message_files channel_message_files_message_id_channel_messages_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_message_files
    ADD CONSTRAINT channel_message_files_message_id_channel_messages_id_fk FOREIGN KEY (message_id) REFERENCES public.channel_messages(id) ON DELETE CASCADE;


--
-- Name: channel_message_pins channel_message_pins_channel_id_channels_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_message_pins
    ADD CONSTRAINT channel_message_pins_channel_id_channels_id_fk FOREIGN KEY (channel_id) REFERENCES public.channels(id) ON DELETE CASCADE;


--
-- Name: channel_message_pins channel_message_pins_message_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_message_pins
    ADD CONSTRAINT channel_message_pins_message_fk FOREIGN KEY (channel_id, message_id) REFERENCES public.channel_messages(channel_id, id) ON DELETE CASCADE;


--
-- Name: channel_message_pins channel_message_pins_pinned_by_member_id_channel_members_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_message_pins
    ADD CONSTRAINT channel_message_pins_pinned_by_member_id_channel_members_id_fk FOREIGN KEY (pinned_by_member_id) REFERENCES public.channel_members(id) ON DELETE SET NULL;


--
-- Name: channel_message_reactions channel_message_reactions_channel_id_channels_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_message_reactions
    ADD CONSTRAINT channel_message_reactions_channel_id_channels_id_fk FOREIGN KEY (channel_id) REFERENCES public.channels(id) ON DELETE CASCADE;


--
-- Name: channel_message_reactions channel_message_reactions_member_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_message_reactions
    ADD CONSTRAINT channel_message_reactions_member_fk FOREIGN KEY (channel_id, member_id) REFERENCES public.channel_members(channel_id, id) ON DELETE CASCADE;


--
-- Name: channel_message_reactions channel_message_reactions_message_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_message_reactions
    ADD CONSTRAINT channel_message_reactions_message_fk FOREIGN KEY (channel_id, message_id) REFERENCES public.channel_messages(channel_id, id) ON DELETE CASCADE;


--
-- Name: channel_messages channel_messages_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_messages
    ADD CONSTRAINT channel_messages_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE SET NULL;


--
-- Name: channel_messages channel_messages_channel_id_channels_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_messages
    ADD CONSTRAINT channel_messages_channel_id_channels_id_fk FOREIGN KEY (channel_id) REFERENCES public.channels(id) ON DELETE CASCADE;


--
-- Name: channel_messages channel_messages_thread_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_messages
    ADD CONSTRAINT channel_messages_thread_fk FOREIGN KEY (channel_id, thread_id) REFERENCES public.channel_threads(channel_id, id);


--
-- Name: channel_messages channel_messages_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_messages
    ADD CONSTRAINT channel_messages_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: channel_sections channel_sections_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_sections
    ADD CONSTRAINT channel_sections_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: channel_sections channel_sections_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_sections
    ADD CONSTRAINT channel_sections_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: channel_threads channel_threads_channel_id_channels_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_threads
    ADD CONSTRAINT channel_threads_channel_id_channels_id_fk FOREIGN KEY (channel_id) REFERENCES public.channels(id) ON DELETE CASCADE;


--
-- Name: channel_threads channel_threads_created_by_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_threads
    ADD CONSTRAINT channel_threads_created_by_user_id_users_id_fk FOREIGN KEY (created_by_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: channel_threads channel_threads_root_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_threads
    ADD CONSTRAINT channel_threads_root_fk FOREIGN KEY (channel_id, root_message_id) REFERENCES public.channel_messages(channel_id, id);


--
-- Name: channels channels_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channels
    ADD CONSTRAINT channels_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: channels channels_agent_pair_origin_id_channels_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channels
    ADD CONSTRAINT channels_agent_pair_origin_id_channels_id_fk FOREIGN KEY (agent_pair_origin_id) REFERENCES public.channels(id) ON DELETE SET NULL;


--
-- Name: channels channels_peer_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channels
    ADD CONSTRAINT channels_peer_user_id_users_id_fk FOREIGN KEY (peer_user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: channels channels_project_id_projects_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channels
    ADD CONSTRAINT channels_project_id_projects_id_fk FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE SET NULL;


--
-- Name: channels channels_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channels
    ADD CONSTRAINT channels_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: channels channels_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channels
    ADD CONSTRAINT channels_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: chat_groups_agents chat_groups_agents_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.chat_groups_agents
    ADD CONSTRAINT chat_groups_agents_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: chat_groups_agents chat_groups_agents_chat_group_id_chat_groups_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.chat_groups_agents
    ADD CONSTRAINT chat_groups_agents_chat_group_id_chat_groups_id_fk FOREIGN KEY (chat_group_id) REFERENCES public.chat_groups(id) ON DELETE CASCADE;


--
-- Name: chat_groups_agents chat_groups_agents_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.chat_groups_agents
    ADD CONSTRAINT chat_groups_agents_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: chat_groups_agents chat_groups_agents_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.chat_groups_agents
    ADD CONSTRAINT chat_groups_agents_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: chat_groups chat_groups_group_id_session_groups_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.chat_groups
    ADD CONSTRAINT chat_groups_group_id_session_groups_id_fk FOREIGN KEY (group_id) REFERENCES public.session_groups(id) ON DELETE SET NULL;


--
-- Name: chat_groups chat_groups_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.chat_groups
    ADD CONSTRAINT chat_groups_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: chat_groups chat_groups_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.chat_groups
    ADD CONSTRAINT chat_groups_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: chunks chunks_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.chunks
    ADD CONSTRAINT chunks_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: chunks chunks_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.chunks
    ADD CONSTRAINT chunks_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: custom_emojis custom_emojis_file_hash_global_files_hash_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.custom_emojis
    ADD CONSTRAINT custom_emojis_file_hash_global_files_hash_id_fk FOREIGN KEY (file_hash) REFERENCES public.global_files(hash_id) ON DELETE RESTRICT;


--
-- Name: custom_emojis custom_emojis_pack_id_emoji_packs_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.custom_emojis
    ADD CONSTRAINT custom_emojis_pack_id_emoji_packs_id_fk FOREIGN KEY (pack_id) REFERENCES public.emoji_packs(id) ON DELETE CASCADE;


--
-- Name: custom_emojis custom_emojis_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.custom_emojis
    ADD CONSTRAINT custom_emojis_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: dashboard_items dashboard_items_dashboard_id_dashboards_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.dashboard_items
    ADD CONSTRAINT dashboard_items_dashboard_id_dashboards_id_fk FOREIGN KEY (dashboard_id) REFERENCES public.dashboards(id) ON DELETE CASCADE;


--
-- Name: dashboard_items dashboard_items_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.dashboard_items
    ADD CONSTRAINT dashboard_items_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: dashboard_items dashboard_items_widget_id_widgets_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.dashboard_items
    ADD CONSTRAINT dashboard_items_widget_id_widgets_id_fk FOREIGN KEY (widget_id) REFERENCES public.widgets(id) ON DELETE CASCADE;


--
-- Name: dashboard_items dashboard_items_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.dashboard_items
    ADD CONSTRAINT dashboard_items_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: dashboards dashboards_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.dashboards
    ADD CONSTRAINT dashboards_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: dashboards dashboards_project_id_projects_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.dashboards
    ADD CONSTRAINT dashboards_project_id_projects_id_fk FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE;


--
-- Name: dashboards dashboards_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.dashboards
    ADD CONSTRAINT dashboards_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: dashboards dashboards_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.dashboards
    ADD CONSTRAINT dashboards_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: device_exec_grants device_exec_grants_granted_by_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.device_exec_grants
    ADD CONSTRAINT device_exec_grants_granted_by_users_id_fk FOREIGN KEY (granted_by) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: device_exec_grants device_exec_grants_grantee_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.device_exec_grants
    ADD CONSTRAINT device_exec_grants_grantee_id_users_id_fk FOREIGN KEY (grantee_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: device_exec_grants device_exec_grants_revoked_by_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.device_exec_grants
    ADD CONSTRAINT device_exec_grants_revoked_by_users_id_fk FOREIGN KEY (revoked_by) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: device_exec_grants device_exec_grants_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.device_exec_grants
    ADD CONSTRAINT device_exec_grants_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: devices devices_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.devices
    ADD CONSTRAINT devices_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: devices devices_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.devices
    ADD CONSTRAINT devices_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: document_chunks document_chunks_chunk_id_chunks_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.document_chunks
    ADD CONSTRAINT document_chunks_chunk_id_chunks_id_fk FOREIGN KEY (chunk_id) REFERENCES public.chunks(id) ON DELETE CASCADE;


--
-- Name: document_chunks document_chunks_document_id_documents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.document_chunks
    ADD CONSTRAINT document_chunks_document_id_documents_id_fk FOREIGN KEY (document_id) REFERENCES public.documents(id) ON DELETE CASCADE;


--
-- Name: document_chunks document_chunks_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.document_chunks
    ADD CONSTRAINT document_chunks_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: document_chunks document_chunks_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.document_chunks
    ADD CONSTRAINT document_chunks_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: document_comment_mentions document_comment_mentions_comment_id_document_comments_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.document_comment_mentions
    ADD CONSTRAINT document_comment_mentions_comment_id_document_comments_id_fk FOREIGN KEY (comment_id) REFERENCES public.document_comments(id) ON DELETE CASCADE;


--
-- Name: document_comment_mentions document_comment_mentions_mentioned_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.document_comment_mentions
    ADD CONSTRAINT document_comment_mentions_mentioned_user_id_users_id_fk FOREIGN KEY (mentioned_user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: document_comment_mentions document_comment_mentions_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.document_comment_mentions
    ADD CONSTRAINT document_comment_mentions_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: document_comments document_comments_author_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.document_comments
    ADD CONSTRAINT document_comments_author_user_id_users_id_fk FOREIGN KEY (author_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: document_comments document_comments_document_id_documents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.document_comments
    ADD CONSTRAINT document_comments_document_id_documents_id_fk FOREIGN KEY (document_id) REFERENCES public.documents(id) ON DELETE CASCADE;


--
-- Name: document_comments document_comments_parent_comment_id_document_comments_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.document_comments
    ADD CONSTRAINT document_comments_parent_comment_id_document_comments_id_fk FOREIGN KEY (parent_comment_id) REFERENCES public.document_comments(id);


--
-- Name: document_comments document_comments_reply_to_comment_id_document_comments_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.document_comments
    ADD CONSTRAINT document_comments_reply_to_comment_id_document_comments_id_fk FOREIGN KEY (reply_to_comment_id) REFERENCES public.document_comments(id) ON DELETE SET NULL;


--
-- Name: document_comments document_comments_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.document_comments
    ADD CONSTRAINT document_comments_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: document_histories document_histories_document_id_documents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.document_histories
    ADD CONSTRAINT document_histories_document_id_documents_id_fk FOREIGN KEY (document_id) REFERENCES public.documents(id) ON DELETE CASCADE;


--
-- Name: document_histories document_histories_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.document_histories
    ADD CONSTRAINT document_histories_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: document_histories document_histories_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.document_histories
    ADD CONSTRAINT document_histories_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: document_likes document_likes_document_id_documents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.document_likes
    ADD CONSTRAINT document_likes_document_id_documents_id_fk FOREIGN KEY (document_id) REFERENCES public.documents(id) ON DELETE CASCADE;


--
-- Name: document_likes document_likes_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.document_likes
    ADD CONSTRAINT document_likes_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: document_likes document_likes_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.document_likes
    ADD CONSTRAINT document_likes_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: document_shares document_shares_document_id_documents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.document_shares
    ADD CONSTRAINT document_shares_document_id_documents_id_fk FOREIGN KEY (document_id) REFERENCES public.documents(id) ON DELETE CASCADE;


--
-- Name: document_shares document_shares_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.document_shares
    ADD CONSTRAINT document_shares_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: document_shares document_shares_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.document_shares
    ADD CONSTRAINT document_shares_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: documents documents_file_id_files_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.documents
    ADD CONSTRAINT documents_file_id_files_id_fk FOREIGN KEY (file_id) REFERENCES public.files(id) ON DELETE SET NULL;


--
-- Name: documents documents_knowledge_base_id_knowledge_bases_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.documents
    ADD CONSTRAINT documents_knowledge_base_id_knowledge_bases_id_fk FOREIGN KEY (knowledge_base_id) REFERENCES public.knowledge_bases(id) ON DELETE SET NULL;


--
-- Name: documents documents_parent_id_documents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.documents
    ADD CONSTRAINT documents_parent_id_documents_id_fk FOREIGN KEY (parent_id) REFERENCES public.documents(id) ON DELETE SET NULL;


--
-- Name: documents documents_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.documents
    ADD CONSTRAINT documents_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: documents documents_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.documents
    ADD CONSTRAINT documents_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: embeddings embeddings_chunk_id_chunks_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.embeddings
    ADD CONSTRAINT embeddings_chunk_id_chunks_id_fk FOREIGN KEY (chunk_id) REFERENCES public.chunks(id) ON DELETE CASCADE;


--
-- Name: embeddings embeddings_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.embeddings
    ADD CONSTRAINT embeddings_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: embeddings embeddings_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.embeddings
    ADD CONSTRAINT embeddings_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: emoji_packs emoji_packs_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.emoji_packs
    ADD CONSTRAINT emoji_packs_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: emoji_packs emoji_packs_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.emoji_packs
    ADD CONSTRAINT emoji_packs_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: environment_instances environment_instances_device_id_devices_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.environment_instances
    ADD CONSTRAINT environment_instances_device_id_devices_id_fk FOREIGN KEY (device_id) REFERENCES public.devices(id) ON DELETE RESTRICT;


--
-- Name: environment_instances environment_instances_environment_id_environments_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.environment_instances
    ADD CONSTRAINT environment_instances_environment_id_environments_id_fk FOREIGN KEY (environment_id) REFERENCES public.environments(id) ON DELETE RESTRICT;


--
-- Name: environments environments_project_id_projects_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.environments
    ADD CONSTRAINT environments_project_id_projects_id_fk FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE RESTRICT;


--
-- Name: environments environments_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.environments
    ADD CONSTRAINT environments_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE RESTRICT;


--
-- Name: environments environments_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.environments
    ADD CONSTRAINT environments_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE RESTRICT;


--
-- Name: expertise_bindings expertise_bindings_added_by_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_bindings
    ADD CONSTRAINT expertise_bindings_added_by_user_id_users_id_fk FOREIGN KEY (added_by_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: expertise_bindings expertise_bindings_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_bindings
    ADD CONSTRAINT expertise_bindings_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: expertise_bindings expertise_bindings_bound_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_bindings
    ADD CONSTRAINT expertise_bindings_bound_user_id_users_id_fk FOREIGN KEY (bound_user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: expertise_bindings expertise_bindings_bound_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_bindings
    ADD CONSTRAINT expertise_bindings_bound_workspace_id_workspaces_id_fk FOREIGN KEY (bound_workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: expertise_bindings expertise_bindings_domain_id_expertise_domains_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_bindings
    ADD CONSTRAINT expertise_bindings_domain_id_expertise_domains_id_fk FOREIGN KEY (domain_id) REFERENCES public.expertise_domains(id) ON DELETE CASCADE;


--
-- Name: expertise_bindings expertise_bindings_project_id_projects_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_bindings
    ADD CONSTRAINT expertise_bindings_project_id_projects_id_fk FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE;


--
-- Name: expertise_bindings expertise_bindings_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_bindings
    ADD CONSTRAINT expertise_bindings_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: expertise_domain_snapshots expertise_domain_snapshots_domain_id_expertise_domains_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_domain_snapshots
    ADD CONSTRAINT expertise_domain_snapshots_domain_id_expertise_domains_id_fk FOREIGN KEY (domain_id) REFERENCES public.expertise_domains(id) ON DELETE CASCADE;


--
-- Name: expertise_domain_snapshots expertise_domain_snapshots_run_domain_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_domain_snapshots
    ADD CONSTRAINT expertise_domain_snapshots_run_domain_fk FOREIGN KEY (run_id, domain_id) REFERENCES public.expertise_runs(id, domain_id);


--
-- Name: expertise_domain_snapshots expertise_domain_snapshots_run_id_expertise_runs_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_domain_snapshots
    ADD CONSTRAINT expertise_domain_snapshots_run_id_expertise_runs_id_fk FOREIGN KEY (run_id) REFERENCES public.expertise_runs(id) ON DELETE SET NULL;


--
-- Name: expertise_domains expertise_domains_anchor_chosen_by_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_domains
    ADD CONSTRAINT expertise_domains_anchor_chosen_by_user_id_users_id_fk FOREIGN KEY (anchor_chosen_by_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: expertise_domains expertise_domains_canon_document_id_documents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_domains
    ADD CONSTRAINT expertise_domains_canon_document_id_documents_id_fk FOREIGN KEY (canon_document_id) REFERENCES public.documents(id) ON DELETE SET NULL;


--
-- Name: expertise_domains expertise_domains_lesson_base_document_id_documents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_domains
    ADD CONSTRAINT expertise_domains_lesson_base_document_id_documents_id_fk FOREIGN KEY (lesson_base_document_id) REFERENCES public.documents(id) ON DELETE SET NULL;


--
-- Name: expertise_domains expertise_domains_parent_domain_id_expertise_domains_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_domains
    ADD CONSTRAINT expertise_domains_parent_domain_id_expertise_domains_id_fk FOREIGN KEY (parent_domain_id) REFERENCES public.expertise_domains(id) ON DELETE SET NULL;


--
-- Name: expertise_domains expertise_domains_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_domains
    ADD CONSTRAINT expertise_domains_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: expertise_domains expertise_domains_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_domains
    ADD CONSTRAINT expertise_domains_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: expertise_hits expertise_hits_domain_id_expertise_domains_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_hits
    ADD CONSTRAINT expertise_hits_domain_id_expertise_domains_id_fk FOREIGN KEY (domain_id) REFERENCES public.expertise_domains(id) ON DELETE CASCADE;


--
-- Name: expertise_hits expertise_hits_evidence_id_verify_evidence_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_hits
    ADD CONSTRAINT expertise_hits_evidence_id_verify_evidence_id_fk FOREIGN KEY (evidence_id) REFERENCES public.verify_evidence(id) ON DELETE SET NULL;


--
-- Name: expertise_hits expertise_hits_lesson_domain_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_hits
    ADD CONSTRAINT expertise_hits_lesson_domain_fk FOREIGN KEY (lesson_id, domain_id) REFERENCES public.expertise_lessons(id, domain_id) ON DELETE CASCADE;


--
-- Name: expertise_hits expertise_hits_operation_id_agent_operations_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_hits
    ADD CONSTRAINT expertise_hits_operation_id_agent_operations_id_fk FOREIGN KEY (operation_id) REFERENCES public.agent_operations(id) ON DELETE SET NULL;


--
-- Name: expertise_hits expertise_hits_run_domain_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_hits
    ADD CONSTRAINT expertise_hits_run_domain_fk FOREIGN KEY (run_id, domain_id) REFERENCES public.expertise_runs(id, domain_id) ON DELETE CASCADE;


--
-- Name: expertise_hits expertise_hits_source_check_result_id_verify_check_results_id_f; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_hits
    ADD CONSTRAINT expertise_hits_source_check_result_id_verify_check_results_id_f FOREIGN KEY (source_check_result_id) REFERENCES public.verify_check_results(id) ON DELETE SET NULL;


--
-- Name: expertise_hits expertise_hits_source_message_id_messages_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_hits
    ADD CONSTRAINT expertise_hits_source_message_id_messages_id_fk FOREIGN KEY (source_message_id) REFERENCES public.messages(id) ON DELETE SET NULL;


--
-- Name: expertise_insights expertise_insights_domain_id_expertise_domains_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_insights
    ADD CONSTRAINT expertise_insights_domain_id_expertise_domains_id_fk FOREIGN KEY (domain_id) REFERENCES public.expertise_domains(id) ON DELETE CASCADE;


--
-- Name: expertise_insights expertise_insights_generated_by_operation_id_agent_operations_i; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_insights
    ADD CONSTRAINT expertise_insights_generated_by_operation_id_agent_operations_i FOREIGN KEY (generated_by_operation_id) REFERENCES public.agent_operations(id) ON DELETE SET NULL;


--
-- Name: expertise_insights expertise_insights_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_insights
    ADD CONSTRAINT expertise_insights_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: expertise_insights expertise_insights_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_insights
    ADD CONSTRAINT expertise_insights_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: expertise_lesson_revisions expertise_lesson_revisions_changed_by_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_lesson_revisions
    ADD CONSTRAINT expertise_lesson_revisions_changed_by_user_id_users_id_fk FOREIGN KEY (changed_by_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: expertise_lesson_revisions expertise_lesson_revisions_lesson_id_expertise_lessons_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_lesson_revisions
    ADD CONSTRAINT expertise_lesson_revisions_lesson_id_expertise_lessons_id_fk FOREIGN KEY (lesson_id) REFERENCES public.expertise_lessons(id) ON DELETE CASCADE;


--
-- Name: expertise_lesson_revisions expertise_lesson_revisions_operation_id_agent_operations_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_lesson_revisions
    ADD CONSTRAINT expertise_lesson_revisions_operation_id_agent_operations_id_fk FOREIGN KEY (operation_id) REFERENCES public.agent_operations(id) ON DELETE SET NULL;


--
-- Name: expertise_lessons expertise_lessons_compiled_criterion_id_verify_criteria_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_lessons
    ADD CONSTRAINT expertise_lessons_compiled_criterion_id_verify_criteria_id_fk FOREIGN KEY (compiled_criterion_id) REFERENCES public.verify_criteria(id) ON DELETE SET NULL;


--
-- Name: expertise_lessons expertise_lessons_created_by_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_lessons
    ADD CONSTRAINT expertise_lessons_created_by_user_id_users_id_fk FOREIGN KEY (created_by_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: expertise_lessons expertise_lessons_domain_id_expertise_domains_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_lessons
    ADD CONSTRAINT expertise_lessons_domain_id_expertise_domains_id_fk FOREIGN KEY (domain_id) REFERENCES public.expertise_domains(id) ON DELETE CASCADE;


--
-- Name: expertise_lessons expertise_lessons_salvaged_from_id_expertise_lessons_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_lessons
    ADD CONSTRAINT expertise_lessons_salvaged_from_id_expertise_lessons_id_fk FOREIGN KEY (salvaged_from_id) REFERENCES public.expertise_lessons(id) ON DELETE SET NULL;


--
-- Name: expertise_runs expertise_runs_domain_id_expertise_domains_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_runs
    ADD CONSTRAINT expertise_runs_domain_id_expertise_domains_id_fk FOREIGN KEY (domain_id) REFERENCES public.expertise_domains(id) ON DELETE CASCADE;


--
-- Name: expertise_runs expertise_runs_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_runs
    ADD CONSTRAINT expertise_runs_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: expertise_runs expertise_runs_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.expertise_runs
    ADD CONSTRAINT expertise_runs_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: file_chunks file_chunks_chunk_id_chunks_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.file_chunks
    ADD CONSTRAINT file_chunks_chunk_id_chunks_id_fk FOREIGN KEY (chunk_id) REFERENCES public.chunks(id) ON DELETE CASCADE;


--
-- Name: file_chunks file_chunks_file_id_files_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.file_chunks
    ADD CONSTRAINT file_chunks_file_id_files_id_fk FOREIGN KEY (file_id) REFERENCES public.files(id) ON DELETE CASCADE;


--
-- Name: file_chunks file_chunks_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.file_chunks
    ADD CONSTRAINT file_chunks_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: file_chunks file_chunks_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.file_chunks
    ADD CONSTRAINT file_chunks_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: file_shares file_shares_file_id_files_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.file_shares
    ADD CONSTRAINT file_shares_file_id_files_id_fk FOREIGN KEY (file_id) REFERENCES public.files(id) ON DELETE CASCADE;


--
-- Name: file_shares file_shares_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.file_shares
    ADD CONSTRAINT file_shares_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: file_shares file_shares_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.file_shares
    ADD CONSTRAINT file_shares_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: file_uploads file_uploads_file_id_files_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.file_uploads
    ADD CONSTRAINT file_uploads_file_id_files_id_fk FOREIGN KEY (file_id) REFERENCES public.files(id) ON DELETE SET NULL;


--
-- Name: file_uploads file_uploads_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.file_uploads
    ADD CONSTRAINT file_uploads_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: file_uploads file_uploads_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.file_uploads
    ADD CONSTRAINT file_uploads_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: files files_chunk_task_id_async_tasks_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.files
    ADD CONSTRAINT files_chunk_task_id_async_tasks_id_fk FOREIGN KEY (chunk_task_id) REFERENCES public.async_tasks(id) ON DELETE SET NULL;


--
-- Name: files files_embedding_task_id_async_tasks_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.files
    ADD CONSTRAINT files_embedding_task_id_async_tasks_id_fk FOREIGN KEY (embedding_task_id) REFERENCES public.async_tasks(id) ON DELETE SET NULL;


--
-- Name: files files_file_hash_global_files_hash_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.files
    ADD CONSTRAINT files_file_hash_global_files_hash_id_fk FOREIGN KEY (file_hash) REFERENCES public.global_files(hash_id);


--
-- Name: files files_parent_id_documents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.files
    ADD CONSTRAINT files_parent_id_documents_id_fk FOREIGN KEY (parent_id) REFERENCES public.documents(id) ON DELETE SET NULL;


--
-- Name: messages_files files_to_messages_file_id_files_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.messages_files
    ADD CONSTRAINT files_to_messages_file_id_files_id_fk FOREIGN KEY (file_id) REFERENCES public.files(id) ON DELETE CASCADE;


--
-- Name: messages_files files_to_messages_message_id_messages_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.messages_files
    ADD CONSTRAINT files_to_messages_message_id_messages_id_fk FOREIGN KEY (message_id) REFERENCES public.messages(id) ON DELETE CASCADE;


--
-- Name: files_to_sessions files_to_sessions_file_id_files_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.files_to_sessions
    ADD CONSTRAINT files_to_sessions_file_id_files_id_fk FOREIGN KEY (file_id) REFERENCES public.files(id) ON DELETE CASCADE;


--
-- Name: files_to_sessions files_to_sessions_session_id_sessions_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.files_to_sessions
    ADD CONSTRAINT files_to_sessions_session_id_sessions_id_fk FOREIGN KEY (session_id) REFERENCES public.sessions(id) ON DELETE CASCADE;


--
-- Name: files_to_sessions files_to_sessions_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.files_to_sessions
    ADD CONSTRAINT files_to_sessions_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: files_to_sessions files_to_sessions_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.files_to_sessions
    ADD CONSTRAINT files_to_sessions_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: files files_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.files
    ADD CONSTRAINT files_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: files files_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.files
    ADD CONSTRAINT files_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: generation_batches generation_batches_generation_topic_id_generation_topics_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.generation_batches
    ADD CONSTRAINT generation_batches_generation_topic_id_generation_topics_id_fk FOREIGN KEY (generation_topic_id) REFERENCES public.generation_topics(id) ON DELETE CASCADE;


--
-- Name: generation_batches generation_batches_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.generation_batches
    ADD CONSTRAINT generation_batches_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: generation_batches generation_batches_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.generation_batches
    ADD CONSTRAINT generation_batches_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: generation_topics generation_topics_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.generation_topics
    ADD CONSTRAINT generation_topics_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: generation_topics generation_topics_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.generation_topics
    ADD CONSTRAINT generation_topics_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: generations generations_async_task_id_async_tasks_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.generations
    ADD CONSTRAINT generations_async_task_id_async_tasks_id_fk FOREIGN KEY (async_task_id) REFERENCES public.async_tasks(id) ON DELETE SET NULL;


--
-- Name: generations generations_file_id_files_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.generations
    ADD CONSTRAINT generations_file_id_files_id_fk FOREIGN KEY (file_id) REFERENCES public.files(id) ON DELETE CASCADE;


--
-- Name: generations generations_generation_batch_id_generation_batches_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.generations
    ADD CONSTRAINT generations_generation_batch_id_generation_batches_id_fk FOREIGN KEY (generation_batch_id) REFERENCES public.generation_batches(id) ON DELETE CASCADE;


--
-- Name: generations generations_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.generations
    ADD CONSTRAINT generations_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: generations generations_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.generations
    ADD CONSTRAINT generations_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: global_files global_files_creator_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.global_files
    ADD CONSTRAINT global_files_creator_users_id_fk FOREIGN KEY (creator) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: goal_edges goal_edges_goal_id_goals_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_edges
    ADD CONSTRAINT goal_edges_goal_id_goals_id_fk FOREIGN KEY (goal_id) REFERENCES public.goals(id) ON DELETE CASCADE;


--
-- Name: goal_edges goal_edges_goal_source_node_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_edges
    ADD CONSTRAINT goal_edges_goal_source_node_fk FOREIGN KEY (goal_id, source_node_id) REFERENCES public.goal_nodes(goal_id, id) ON DELETE CASCADE;


--
-- Name: goal_edges goal_edges_goal_target_node_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_edges
    ADD CONSTRAINT goal_edges_goal_target_node_fk FOREIGN KEY (goal_id, target_node_id) REFERENCES public.goal_nodes(goal_id, id) ON DELETE CASCADE;


--
-- Name: goal_events goal_events_goal_id_goals_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_events
    ADD CONSTRAINT goal_events_goal_id_goals_id_fk FOREIGN KEY (goal_id) REFERENCES public.goals(id) ON DELETE CASCADE;


--
-- Name: goal_events goal_events_task_id_tasks_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_events
    ADD CONSTRAINT goal_events_task_id_tasks_id_fk FOREIGN KEY (task_id) REFERENCES public.tasks(id) ON DELETE SET NULL;


--
-- Name: goal_node_decisions goal_node_decisions_node_id_goal_nodes_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_node_decisions
    ADD CONSTRAINT goal_node_decisions_node_id_goal_nodes_id_fk FOREIGN KEY (node_id) REFERENCES public.goal_nodes(id) ON DELETE CASCADE;


--
-- Name: goal_node_decisions goal_node_decisions_requested_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_node_decisions
    ADD CONSTRAINT goal_node_decisions_requested_user_id_users_id_fk FOREIGN KEY (requested_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: goal_node_decisions goal_node_decisions_resolved_by_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_node_decisions
    ADD CONSTRAINT goal_node_decisions_resolved_by_agent_id_agents_id_fk FOREIGN KEY (resolved_by_agent_id) REFERENCES public.agents(id) ON DELETE SET NULL;


--
-- Name: goal_node_decisions goal_node_decisions_resolved_by_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_node_decisions
    ADD CONSTRAINT goal_node_decisions_resolved_by_user_id_users_id_fk FOREIGN KEY (resolved_by_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: goal_node_work_versions goal_node_work_versions_node_id_goal_nodes_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_node_work_versions
    ADD CONSTRAINT goal_node_work_versions_node_id_goal_nodes_id_fk FOREIGN KEY (node_id) REFERENCES public.goal_nodes(id) ON DELETE CASCADE;


--
-- Name: goal_node_work_versions goal_node_work_versions_work_version_id_work_versions_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_node_work_versions
    ADD CONSTRAINT goal_node_work_versions_work_version_id_work_versions_id_fk FOREIGN KEY (work_version_id) REFERENCES public.work_versions(id) ON DELETE CASCADE;


--
-- Name: goal_nodes goal_nodes_created_by_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_nodes
    ADD CONSTRAINT goal_nodes_created_by_agent_id_agents_id_fk FOREIGN KEY (created_by_agent_id) REFERENCES public.agents(id) ON DELETE SET NULL;


--
-- Name: goal_nodes goal_nodes_created_by_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_nodes
    ADD CONSTRAINT goal_nodes_created_by_user_id_users_id_fk FOREIGN KEY (created_by_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: goal_nodes goal_nodes_goal_id_goals_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_nodes
    ADD CONSTRAINT goal_nodes_goal_id_goals_id_fk FOREIGN KEY (goal_id) REFERENCES public.goals(id) ON DELETE CASCADE;


--
-- Name: goal_nodes goal_nodes_task_id_tasks_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_nodes
    ADD CONSTRAINT goal_nodes_task_id_tasks_id_fk FOREIGN KEY (task_id) REFERENCES public.tasks(id) ON DELETE SET NULL;


--
-- Name: goal_shares goal_shares_goal_id_goals_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_shares
    ADD CONSTRAINT goal_shares_goal_id_goals_id_fk FOREIGN KEY (goal_id) REFERENCES public.goals(id) ON DELETE CASCADE;


--
-- Name: goal_shares goal_shares_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_shares
    ADD CONSTRAINT goal_shares_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: goal_shares goal_shares_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_shares
    ADD CONSTRAINT goal_shares_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: goal_subscriptions goal_subscriptions_confirmed_version_id_widget_versions_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_subscriptions
    ADD CONSTRAINT goal_subscriptions_confirmed_version_id_widget_versions_id_fk FOREIGN KEY (confirmed_version_id) REFERENCES public.widget_versions(id) ON DELETE CASCADE;


--
-- Name: goal_subscriptions goal_subscriptions_goal_id_goals_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_subscriptions
    ADD CONSTRAINT goal_subscriptions_goal_id_goals_id_fk FOREIGN KEY (goal_id) REFERENCES public.goals(id) ON DELETE CASCADE;


--
-- Name: goal_subscriptions goal_subscriptions_metric_id_metrics_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_subscriptions
    ADD CONSTRAINT goal_subscriptions_metric_id_metrics_id_fk FOREIGN KEY (metric_id) REFERENCES public.metrics(id) ON DELETE CASCADE;


--
-- Name: goal_subscriptions goal_subscriptions_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_subscriptions
    ADD CONSTRAINT goal_subscriptions_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: goal_subscriptions goal_subscriptions_widget_id_widgets_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_subscriptions
    ADD CONSTRAINT goal_subscriptions_widget_id_widgets_id_fk FOREIGN KEY (widget_id) REFERENCES public.widgets(id) ON DELETE CASCADE;


--
-- Name: goal_subscriptions goal_subscriptions_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_subscriptions
    ADD CONSTRAINT goal_subscriptions_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: goal_traces goal_traces_goal_id_goals_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goal_traces
    ADD CONSTRAINT goal_traces_goal_id_goals_id_fk FOREIGN KEY (goal_id) REFERENCES public.goals(id) ON DELETE CASCADE;


--
-- Name: goals goals_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goals
    ADD CONSTRAINT goals_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE SET NULL;


--
-- Name: goals goals_project_id_projects_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goals
    ADD CONSTRAINT goals_project_id_projects_id_fk FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE SET NULL;


--
-- Name: goals goals_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goals
    ADD CONSTRAINT goals_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: goals goals_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goals
    ADD CONSTRAINT goals_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: inbound_webhooks inbound_webhooks_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.inbound_webhooks
    ADD CONSTRAINT inbound_webhooks_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: inbound_webhooks inbound_webhooks_connector_id_user_connectors_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.inbound_webhooks
    ADD CONSTRAINT inbound_webhooks_connector_id_user_connectors_id_fk FOREIGN KEY (connector_id) REFERENCES public.user_connectors(id) ON DELETE CASCADE;


--
-- Name: inbound_webhooks inbound_webhooks_topic_id_topics_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.inbound_webhooks
    ADD CONSTRAINT inbound_webhooks_topic_id_topics_id_fk FOREIGN KEY (topic_id) REFERENCES public.topics(id) ON DELETE CASCADE;


--
-- Name: inbound_webhooks inbound_webhooks_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.inbound_webhooks
    ADD CONSTRAINT inbound_webhooks_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: inbound_webhooks inbound_webhooks_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.inbound_webhooks
    ADD CONSTRAINT inbound_webhooks_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: knowledge_base_files knowledge_base_files_file_id_files_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.knowledge_base_files
    ADD CONSTRAINT knowledge_base_files_file_id_files_id_fk FOREIGN KEY (file_id) REFERENCES public.files(id) ON DELETE CASCADE;


--
-- Name: knowledge_base_files knowledge_base_files_knowledge_base_id_knowledge_bases_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.knowledge_base_files
    ADD CONSTRAINT knowledge_base_files_knowledge_base_id_knowledge_bases_id_fk FOREIGN KEY (knowledge_base_id) REFERENCES public.knowledge_bases(id) ON DELETE CASCADE;


--
-- Name: knowledge_base_files knowledge_base_files_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.knowledge_base_files
    ADD CONSTRAINT knowledge_base_files_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: knowledge_base_files knowledge_base_files_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.knowledge_base_files
    ADD CONSTRAINT knowledge_base_files_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: knowledge_bases knowledge_bases_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.knowledge_bases
    ADD CONSTRAINT knowledge_bases_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: knowledge_bases knowledge_bases_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.knowledge_bases
    ADD CONSTRAINT knowledge_bases_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: linear_connections linear_connections_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.linear_connections
    ADD CONSTRAINT linear_connections_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: linear_connections linear_connections_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.linear_connections
    ADD CONSTRAINT linear_connections_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: linear_sync_rules linear_sync_rules_connection_id_linear_connections_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.linear_sync_rules
    ADD CONSTRAINT linear_sync_rules_connection_id_linear_connections_id_fk FOREIGN KEY (connection_id) REFERENCES public.linear_connections(id) ON DELETE CASCADE;


--
-- Name: linear_sync_rules linear_sync_rules_project_id_projects_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.linear_sync_rules
    ADD CONSTRAINT linear_sync_rules_project_id_projects_id_fk FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE;


--
-- Name: linear_sync_rules linear_sync_rules_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.linear_sync_rules
    ADD CONSTRAINT linear_sync_rules_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: linear_sync_rules linear_sync_rules_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.linear_sync_rules
    ADD CONSTRAINT linear_sync_rules_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: live_surface_runs live_surface_runs_surface_id_live_surfaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.live_surface_runs
    ADD CONSTRAINT live_surface_runs_surface_id_live_surfaces_id_fk FOREIGN KEY (surface_id) REFERENCES public.live_surfaces(id) ON DELETE CASCADE;


--
-- Name: live_surface_runs live_surface_runs_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.live_surface_runs
    ADD CONSTRAINT live_surface_runs_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: live_surfaces live_surfaces_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.live_surfaces
    ADD CONSTRAINT live_surfaces_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: live_surfaces live_surfaces_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.live_surfaces
    ADD CONSTRAINT live_surfaces_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: llm_generation_tracing llm_generation_tracing_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.llm_generation_tracing
    ADD CONSTRAINT llm_generation_tracing_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: meeting_minutes meeting_minutes_document_id_documents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.meeting_minutes
    ADD CONSTRAINT meeting_minutes_document_id_documents_id_fk FOREIGN KEY (document_id) REFERENCES public.documents(id) ON DELETE SET NULL;


--
-- Name: meeting_minutes meeting_minutes_meeting_id_meetings_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.meeting_minutes
    ADD CONSTRAINT meeting_minutes_meeting_id_meetings_id_fk FOREIGN KEY (meeting_id) REFERENCES public.meetings(id) ON DELETE CASCADE;


--
-- Name: meeting_segments meeting_segments_meeting_id_meetings_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.meeting_segments
    ADD CONSTRAINT meeting_segments_meeting_id_meetings_id_fk FOREIGN KEY (meeting_id) REFERENCES public.meetings(id) ON DELETE CASCADE;


--
-- Name: meeting_segments meeting_segments_speaker_id_meeting_speakers_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.meeting_segments
    ADD CONSTRAINT meeting_segments_speaker_id_meeting_speakers_id_fk FOREIGN KEY (speaker_id) REFERENCES public.meeting_speakers(id) ON DELETE SET NULL;


--
-- Name: meeting_speakers meeting_speakers_meeting_id_meetings_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.meeting_speakers
    ADD CONSTRAINT meeting_speakers_meeting_id_meetings_id_fk FOREIGN KEY (meeting_id) REFERENCES public.meetings(id) ON DELETE CASCADE;


--
-- Name: meetings meetings_audio_file_id_files_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.meetings
    ADD CONSTRAINT meetings_audio_file_id_files_id_fk FOREIGN KEY (audio_file_id) REFERENCES public.files(id) ON DELETE SET NULL;


--
-- Name: meetings meetings_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.meetings
    ADD CONSTRAINT meetings_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: meetings meetings_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.meetings
    ADD CONSTRAINT meetings_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: message_chunks message_chunks_chunk_id_chunks_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_chunks
    ADD CONSTRAINT message_chunks_chunk_id_chunks_id_fk FOREIGN KEY (chunk_id) REFERENCES public.chunks(id) ON DELETE CASCADE;


--
-- Name: message_chunks message_chunks_message_id_messages_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_chunks
    ADD CONSTRAINT message_chunks_message_id_messages_id_fk FOREIGN KEY (message_id) REFERENCES public.messages(id) ON DELETE CASCADE;


--
-- Name: message_chunks message_chunks_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_chunks
    ADD CONSTRAINT message_chunks_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: message_chunks message_chunks_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_chunks
    ADD CONSTRAINT message_chunks_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: message_groups message_groups_parent_group_id_message_groups_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_groups
    ADD CONSTRAINT message_groups_parent_group_id_message_groups_id_fk FOREIGN KEY (parent_group_id) REFERENCES public.message_groups(id) ON DELETE CASCADE;


--
-- Name: message_groups message_groups_parent_message_id_messages_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_groups
    ADD CONSTRAINT message_groups_parent_message_id_messages_id_fk FOREIGN KEY (parent_message_id) REFERENCES public.messages(id) ON DELETE CASCADE;


--
-- Name: message_groups message_groups_topic_id_topics_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_groups
    ADD CONSTRAINT message_groups_topic_id_topics_id_fk FOREIGN KEY (topic_id) REFERENCES public.topics(id) ON DELETE CASCADE;


--
-- Name: message_groups message_groups_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_groups
    ADD CONSTRAINT message_groups_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: message_groups message_groups_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_groups
    ADD CONSTRAINT message_groups_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: message_plugins message_plugins_id_messages_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_plugins
    ADD CONSTRAINT message_plugins_id_messages_id_fk FOREIGN KEY (id) REFERENCES public.messages(id) ON DELETE CASCADE;


--
-- Name: message_plugins message_plugins_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_plugins
    ADD CONSTRAINT message_plugins_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: message_plugins message_plugins_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_plugins
    ADD CONSTRAINT message_plugins_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: message_queries message_queries_embeddings_id_embeddings_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_queries
    ADD CONSTRAINT message_queries_embeddings_id_embeddings_id_fk FOREIGN KEY (embeddings_id) REFERENCES public.embeddings(id) ON DELETE SET NULL;


--
-- Name: message_queries message_queries_message_id_messages_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_queries
    ADD CONSTRAINT message_queries_message_id_messages_id_fk FOREIGN KEY (message_id) REFERENCES public.messages(id) ON DELETE CASCADE;


--
-- Name: message_queries message_queries_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_queries
    ADD CONSTRAINT message_queries_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: message_queries message_queries_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_queries
    ADD CONSTRAINT message_queries_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: message_query_chunks message_query_chunks_chunk_id_chunks_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_query_chunks
    ADD CONSTRAINT message_query_chunks_chunk_id_chunks_id_fk FOREIGN KEY (chunk_id) REFERENCES public.chunks(id) ON DELETE CASCADE;


--
-- Name: message_query_chunks message_query_chunks_id_messages_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_query_chunks
    ADD CONSTRAINT message_query_chunks_id_messages_id_fk FOREIGN KEY (id) REFERENCES public.messages(id) ON DELETE CASCADE;


--
-- Name: message_query_chunks message_query_chunks_query_id_message_queries_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_query_chunks
    ADD CONSTRAINT message_query_chunks_query_id_message_queries_id_fk FOREIGN KEY (query_id) REFERENCES public.message_queries(id) ON DELETE CASCADE;


--
-- Name: message_query_chunks message_query_chunks_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_query_chunks
    ADD CONSTRAINT message_query_chunks_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: message_query_chunks message_query_chunks_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_query_chunks
    ADD CONSTRAINT message_query_chunks_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: message_translates message_translates_id_messages_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_translates
    ADD CONSTRAINT message_translates_id_messages_id_fk FOREIGN KEY (id) REFERENCES public.messages(id) ON DELETE CASCADE;


--
-- Name: message_translates message_translates_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_translates
    ADD CONSTRAINT message_translates_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: message_translates message_translates_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_translates
    ADD CONSTRAINT message_translates_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: message_tts message_tts_file_id_files_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_tts
    ADD CONSTRAINT message_tts_file_id_files_id_fk FOREIGN KEY (file_id) REFERENCES public.files(id) ON DELETE CASCADE;


--
-- Name: message_tts message_tts_id_messages_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_tts
    ADD CONSTRAINT message_tts_id_messages_id_fk FOREIGN KEY (id) REFERENCES public.messages(id) ON DELETE CASCADE;


--
-- Name: message_tts message_tts_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_tts
    ADD CONSTRAINT message_tts_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: message_tts message_tts_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.message_tts
    ADD CONSTRAINT message_tts_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: messages messages_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.messages
    ADD CONSTRAINT messages_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: messages_files messages_files_file_id_files_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.messages_files
    ADD CONSTRAINT messages_files_file_id_files_id_fk FOREIGN KEY (file_id) REFERENCES public.files(id) ON DELETE CASCADE;


--
-- Name: messages_files messages_files_message_id_messages_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.messages_files
    ADD CONSTRAINT messages_files_message_id_messages_id_fk FOREIGN KEY (message_id) REFERENCES public.messages(id) ON DELETE CASCADE;


--
-- Name: messages_files messages_files_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.messages_files
    ADD CONSTRAINT messages_files_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: messages_files messages_files_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.messages_files
    ADD CONSTRAINT messages_files_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: messages messages_group_id_chat_groups_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.messages
    ADD CONSTRAINT messages_group_id_chat_groups_id_fk FOREIGN KEY (group_id) REFERENCES public.chat_groups(id) ON DELETE SET NULL;


--
-- Name: messages messages_message_group_id_message_groups_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.messages
    ADD CONSTRAINT messages_message_group_id_message_groups_id_fk FOREIGN KEY (message_group_id) REFERENCES public.message_groups(id) ON DELETE CASCADE;


--
-- Name: messages messages_parent_id_messages_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.messages
    ADD CONSTRAINT messages_parent_id_messages_id_fk FOREIGN KEY (parent_id) REFERENCES public.messages(id) ON DELETE SET NULL;


--
-- Name: messages messages_quota_id_messages_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.messages
    ADD CONSTRAINT messages_quota_id_messages_id_fk FOREIGN KEY (quota_id) REFERENCES public.messages(id) ON DELETE SET NULL;


--
-- Name: messages messages_session_id_sessions_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.messages
    ADD CONSTRAINT messages_session_id_sessions_id_fk FOREIGN KEY (session_id) REFERENCES public.sessions(id) ON DELETE CASCADE;


--
-- Name: messages messages_thread_id_threads_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.messages
    ADD CONSTRAINT messages_thread_id_threads_id_fk FOREIGN KEY (thread_id) REFERENCES public.threads(id) ON DELETE CASCADE;


--
-- Name: messages messages_topic_id_topics_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.messages
    ADD CONSTRAINT messages_topic_id_topics_id_fk FOREIGN KEY (topic_id) REFERENCES public.topics(id) ON DELETE CASCADE;


--
-- Name: messages messages_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.messages
    ADD CONSTRAINT messages_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: messages messages_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.messages
    ADD CONSTRAINT messages_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: messenger_account_links messenger_account_links_active_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.messenger_account_links
    ADD CONSTRAINT messenger_account_links_active_agent_id_agents_id_fk FOREIGN KEY (active_agent_id) REFERENCES public.agents(id) ON DELETE SET NULL;


--
-- Name: messenger_account_links messenger_account_links_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.messenger_account_links
    ADD CONSTRAINT messenger_account_links_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: messenger_account_links messenger_account_links_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.messenger_account_links
    ADD CONSTRAINT messenger_account_links_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: messenger_installations messenger_installations_installed_by_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.messenger_installations
    ADD CONSTRAINT messenger_installations_installed_by_user_id_users_id_fk FOREIGN KEY (installed_by_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: metric_points metric_points_metric_id_metrics_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.metric_points
    ADD CONSTRAINT metric_points_metric_id_metrics_id_fk FOREIGN KEY (metric_id) REFERENCES public.metrics(id) ON DELETE CASCADE;


--
-- Name: metric_points metric_points_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.metric_points
    ADD CONSTRAINT metric_points_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: metric_points metric_points_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.metric_points
    ADD CONSTRAINT metric_points_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: metrics metrics_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.metrics
    ADD CONSTRAINT metrics_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: metrics metrics_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.metrics
    ADD CONSTRAINT metrics_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: nextauth_accounts nextauth_accounts_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.nextauth_accounts
    ADD CONSTRAINT nextauth_accounts_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: nextauth_authenticators nextauth_authenticators_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.nextauth_authenticators
    ADD CONSTRAINT nextauth_authenticators_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: nextauth_sessions nextauth_sessions_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.nextauth_sessions
    ADD CONSTRAINT nextauth_sessions_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: notification_deliveries notification_deliveries_notification_id_notifications_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.notification_deliveries
    ADD CONSTRAINT notification_deliveries_notification_id_notifications_id_fk FOREIGN KEY (notification_id) REFERENCES public.notifications(id) ON DELETE CASCADE;


--
-- Name: notifications notifications_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.notifications
    ADD CONSTRAINT notifications_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: notifications notifications_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.notifications
    ADD CONSTRAINT notifications_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: oidc_access_tokens oidc_access_tokens_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.oidc_access_tokens
    ADD CONSTRAINT oidc_access_tokens_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: oidc_authorization_codes oidc_authorization_codes_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.oidc_authorization_codes
    ADD CONSTRAINT oidc_authorization_codes_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: oidc_clients oidc_clients_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.oidc_clients
    ADD CONSTRAINT oidc_clients_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: oidc_clients oidc_clients_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.oidc_clients
    ADD CONSTRAINT oidc_clients_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: oidc_consents oidc_consents_client_id_oidc_clients_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.oidc_consents
    ADD CONSTRAINT oidc_consents_client_id_oidc_clients_id_fk FOREIGN KEY (client_id) REFERENCES public.oidc_clients(id) ON DELETE CASCADE;


--
-- Name: oidc_consents oidc_consents_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.oidc_consents
    ADD CONSTRAINT oidc_consents_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: oidc_device_codes oidc_device_codes_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.oidc_device_codes
    ADD CONSTRAINT oidc_device_codes_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: oidc_grants oidc_grants_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.oidc_grants
    ADD CONSTRAINT oidc_grants_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: oidc_refresh_tokens oidc_refresh_tokens_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.oidc_refresh_tokens
    ADD CONSTRAINT oidc_refresh_tokens_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: oidc_sessions oidc_sessions_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.oidc_sessions
    ADD CONSTRAINT oidc_sessions_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: passkey passkey_userId_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.passkey
    ADD CONSTRAINT "passkey_userId_users_id_fk" FOREIGN KEY ("userId") REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: project_agents project_agents_added_by_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_agents
    ADD CONSTRAINT project_agents_added_by_user_id_users_id_fk FOREIGN KEY (added_by_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: project_agents project_agents_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_agents
    ADD CONSTRAINT project_agents_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: project_agents project_agents_project_id_projects_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_agents
    ADD CONSTRAINT project_agents_project_id_projects_id_fk FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE;


--
-- Name: project_agents project_agents_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_agents
    ADD CONSTRAINT project_agents_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: project_chat_groups project_chat_groups_added_by_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_chat_groups
    ADD CONSTRAINT project_chat_groups_added_by_user_id_users_id_fk FOREIGN KEY (added_by_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: project_chat_groups project_chat_groups_chat_group_id_chat_groups_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_chat_groups
    ADD CONSTRAINT project_chat_groups_chat_group_id_chat_groups_id_fk FOREIGN KEY (chat_group_id) REFERENCES public.chat_groups(id) ON DELETE CASCADE;


--
-- Name: project_chat_groups project_chat_groups_project_id_projects_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_chat_groups
    ADD CONSTRAINT project_chat_groups_project_id_projects_id_fk FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE;


--
-- Name: project_chat_groups project_chat_groups_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_chat_groups
    ADD CONSTRAINT project_chat_groups_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: project_completion_reviews project_completion_reviews_project_id_projects_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_completion_reviews
    ADD CONSTRAINT project_completion_reviews_project_id_projects_id_fk FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE;


--
-- Name: project_completion_reviews project_completion_reviews_reviewer_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_completion_reviews
    ADD CONSTRAINT project_completion_reviews_reviewer_user_id_users_id_fk FOREIGN KEY (reviewer_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: project_completion_reviews project_completion_reviews_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_completion_reviews
    ADD CONSTRAINT project_completion_reviews_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: project_environments project_environments_added_by_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_environments
    ADD CONSTRAINT project_environments_added_by_user_id_users_id_fk FOREIGN KEY (added_by_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: project_environments project_environments_default_instance_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_environments
    ADD CONSTRAINT project_environments_default_instance_fk FOREIGN KEY (environment_id, default_instance_id) REFERENCES public.environment_instances(environment_id, id) ON DELETE RESTRICT;


--
-- Name: project_environments project_environments_environment_id_environments_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_environments
    ADD CONSTRAINT project_environments_environment_id_environments_id_fk FOREIGN KEY (environment_id) REFERENCES public.environments(id) ON DELETE RESTRICT;


--
-- Name: project_environments project_environments_project_id_projects_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_environments
    ADD CONSTRAINT project_environments_project_id_projects_id_fk FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE;


--
-- Name: project_environments project_environments_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_environments
    ADD CONSTRAINT project_environments_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: project_knowledge_bases project_knowledge_bases_added_by_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_knowledge_bases
    ADD CONSTRAINT project_knowledge_bases_added_by_user_id_users_id_fk FOREIGN KEY (added_by_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: project_knowledge_bases project_knowledge_bases_knowledge_base_id_knowledge_bases_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_knowledge_bases
    ADD CONSTRAINT project_knowledge_bases_knowledge_base_id_knowledge_bases_id_fk FOREIGN KEY (knowledge_base_id) REFERENCES public.knowledge_bases(id) ON DELETE CASCADE;


--
-- Name: project_knowledge_bases project_knowledge_bases_project_id_projects_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_knowledge_bases
    ADD CONSTRAINT project_knowledge_bases_project_id_projects_id_fk FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE;


--
-- Name: project_knowledge_bases project_knowledge_bases_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_knowledge_bases
    ADD CONSTRAINT project_knowledge_bases_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: project_members project_members_added_by_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_members
    ADD CONSTRAINT project_members_added_by_user_id_users_id_fk FOREIGN KEY (added_by_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: project_members project_members_project_id_projects_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_members
    ADD CONSTRAINT project_members_project_id_projects_id_fk FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE;


--
-- Name: project_members project_members_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_members
    ADD CONSTRAINT project_members_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: project_sites project_sites_acceptance_id_acceptances_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_sites
    ADD CONSTRAINT project_sites_acceptance_id_acceptances_id_fk FOREIGN KEY (acceptance_id) REFERENCES public.acceptances(id) ON DELETE SET NULL;


--
-- Name: project_sites project_sites_created_by_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_sites
    ADD CONSTRAINT project_sites_created_by_user_id_users_id_fk FOREIGN KEY (created_by_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: project_sites project_sites_project_id_projects_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_sites
    ADD CONSTRAINT project_sites_project_id_projects_id_fk FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE;


--
-- Name: project_sites project_sites_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_sites
    ADD CONSTRAINT project_sites_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: project_working_directories project_working_directories_added_by_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_working_directories
    ADD CONSTRAINT project_working_directories_added_by_user_id_users_id_fk FOREIGN KEY (added_by_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: project_working_directories project_working_directories_device_id_devices_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_working_directories
    ADD CONSTRAINT project_working_directories_device_id_devices_id_fk FOREIGN KEY (device_id) REFERENCES public.devices(id) ON DELETE SET NULL;


--
-- Name: project_working_directories project_working_directories_project_id_projects_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_working_directories
    ADD CONSTRAINT project_working_directories_project_id_projects_id_fk FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE;


--
-- Name: project_working_directories project_working_directories_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_working_directories
    ADD CONSTRAINT project_working_directories_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: project_works project_works_added_by_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_works
    ADD CONSTRAINT project_works_added_by_user_id_users_id_fk FOREIGN KEY (added_by_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: project_works project_works_project_id_projects_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_works
    ADD CONSTRAINT project_works_project_id_projects_id_fk FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE;


--
-- Name: project_works project_works_work_id_works_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_works
    ADD CONSTRAINT project_works_work_id_works_id_fk FOREIGN KEY (work_id) REFERENCES public.works(id) ON DELETE CASCADE;


--
-- Name: project_works project_works_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.project_works
    ADD CONSTRAINT project_works_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: projects projects_coordinator_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.projects
    ADD CONSTRAINT projects_coordinator_agent_id_agents_id_fk FOREIGN KEY (coordinator_agent_id) REFERENCES public.agents(id) ON DELETE SET NULL;


--
-- Name: projects projects_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.projects
    ADD CONSTRAINT projects_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: projects projects_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.projects
    ADD CONSTRAINT projects_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: push_live_activities push_live_activities_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.push_live_activities
    ADD CONSTRAINT push_live_activities_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: push_tokens push_tokens_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.push_tokens
    ADD CONSTRAINT push_tokens_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: rag_eval_dataset_records rag_eval_dataset_records_dataset_id_rag_eval_datasets_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rag_eval_dataset_records
    ADD CONSTRAINT rag_eval_dataset_records_dataset_id_rag_eval_datasets_id_fk FOREIGN KEY (dataset_id) REFERENCES public.rag_eval_datasets(id) ON DELETE CASCADE;


--
-- Name: rag_eval_dataset_records rag_eval_dataset_records_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rag_eval_dataset_records
    ADD CONSTRAINT rag_eval_dataset_records_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: rag_eval_dataset_records rag_eval_dataset_records_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rag_eval_dataset_records
    ADD CONSTRAINT rag_eval_dataset_records_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: rag_eval_datasets rag_eval_datasets_knowledge_base_id_knowledge_bases_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rag_eval_datasets
    ADD CONSTRAINT rag_eval_datasets_knowledge_base_id_knowledge_bases_id_fk FOREIGN KEY (knowledge_base_id) REFERENCES public.knowledge_bases(id) ON DELETE CASCADE;


--
-- Name: rag_eval_datasets rag_eval_datasets_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rag_eval_datasets
    ADD CONSTRAINT rag_eval_datasets_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: rag_eval_datasets rag_eval_datasets_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rag_eval_datasets
    ADD CONSTRAINT rag_eval_datasets_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: rag_eval_evaluation_records rag_eval_evaluation_records_question_embedding_id_embeddings_id; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rag_eval_evaluation_records
    ADD CONSTRAINT rag_eval_evaluation_records_question_embedding_id_embeddings_id FOREIGN KEY (question_embedding_id) REFERENCES public.embeddings(id) ON DELETE SET NULL;


--
-- Name: rag_eval_evaluation_records rag_eval_evaluation_records_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rag_eval_evaluation_records
    ADD CONSTRAINT rag_eval_evaluation_records_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: rag_eval_evaluation_records rag_eval_evaluation_records_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rag_eval_evaluation_records
    ADD CONSTRAINT rag_eval_evaluation_records_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: rag_eval_evaluations rag_eval_evaluations_dataset_id_rag_eval_datasets_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rag_eval_evaluations
    ADD CONSTRAINT rag_eval_evaluations_dataset_id_rag_eval_datasets_id_fk FOREIGN KEY (dataset_id) REFERENCES public.rag_eval_datasets(id) ON DELETE CASCADE;


--
-- Name: rag_eval_evaluations rag_eval_evaluations_knowledge_base_id_knowledge_bases_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rag_eval_evaluations
    ADD CONSTRAINT rag_eval_evaluations_knowledge_base_id_knowledge_bases_id_fk FOREIGN KEY (knowledge_base_id) REFERENCES public.knowledge_bases(id) ON DELETE CASCADE;


--
-- Name: rag_eval_evaluations rag_eval_evaluations_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rag_eval_evaluations
    ADD CONSTRAINT rag_eval_evaluations_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: rag_eval_evaluations rag_eval_evaluations_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rag_eval_evaluations
    ADD CONSTRAINT rag_eval_evaluations_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: rbac_role_permissions rbac_role_permissions_permission_id_rbac_permissions_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rbac_role_permissions
    ADD CONSTRAINT rbac_role_permissions_permission_id_rbac_permissions_id_fk FOREIGN KEY (permission_id) REFERENCES public.rbac_permissions(id) ON DELETE CASCADE;


--
-- Name: rbac_role_permissions rbac_role_permissions_role_id_rbac_roles_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rbac_role_permissions
    ADD CONSTRAINT rbac_role_permissions_role_id_rbac_roles_id_fk FOREIGN KEY (role_id) REFERENCES public.rbac_roles(id) ON DELETE CASCADE;


--
-- Name: rbac_roles rbac_roles_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rbac_roles
    ADD CONSTRAINT rbac_roles_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: rbac_user_roles rbac_user_roles_role_id_rbac_roles_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rbac_user_roles
    ADD CONSTRAINT rbac_user_roles_role_id_rbac_roles_id_fk FOREIGN KEY (role_id) REFERENCES public.rbac_roles(id) ON DELETE CASCADE;


--
-- Name: rbac_user_roles rbac_user_roles_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rbac_user_roles
    ADD CONSTRAINT rbac_user_roles_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: rbac_user_roles rbac_user_roles_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rbac_user_roles
    ADD CONSTRAINT rbac_user_roles_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: resource_permissions resource_permissions_created_by_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.resource_permissions
    ADD CONSTRAINT resource_permissions_created_by_users_id_fk FOREIGN KEY (created_by) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: resource_permissions resource_permissions_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.resource_permissions
    ADD CONSTRAINT resource_permissions_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: resource_permissions resource_permissions_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.resource_permissions
    ADD CONSTRAINT resource_permissions_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: resource_transfer_requests resource_transfer_requests_initiator_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.resource_transfer_requests
    ADD CONSTRAINT resource_transfer_requests_initiator_id_users_id_fk FOREIGN KEY (initiator_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: resource_transfer_requests resource_transfer_requests_previous_owner_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.resource_transfer_requests
    ADD CONSTRAINT resource_transfer_requests_previous_owner_id_users_id_fk FOREIGN KEY (previous_owner_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: resource_transfer_requests resource_transfer_requests_recipient_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.resource_transfer_requests
    ADD CONSTRAINT resource_transfer_requests_recipient_id_users_id_fk FOREIGN KEY (recipient_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: resource_transfer_requests resource_transfer_requests_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.resource_transfer_requests
    ADD CONSTRAINT resource_transfer_requests_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: scm_change_requests scm_change_requests_acceptance_id_acceptances_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scm_change_requests
    ADD CONSTRAINT scm_change_requests_acceptance_id_acceptances_id_fk FOREIGN KEY (acceptance_id) REFERENCES public.acceptances(id) ON DELETE SET NULL;


--
-- Name: scm_change_requests scm_change_requests_installation_id_scm_installations_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scm_change_requests
    ADD CONSTRAINT scm_change_requests_installation_id_scm_installations_id_fk FOREIGN KEY (installation_id) REFERENCES public.scm_installations(id) ON DELETE SET NULL;


--
-- Name: scm_change_requests scm_change_requests_task_id_tasks_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scm_change_requests
    ADD CONSTRAINT scm_change_requests_task_id_tasks_id_fk FOREIGN KEY (task_id) REFERENCES public.tasks(id) ON DELETE SET NULL;


--
-- Name: scm_change_requests scm_change_requests_topic_id_topics_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scm_change_requests
    ADD CONSTRAINT scm_change_requests_topic_id_topics_id_fk FOREIGN KEY (topic_id) REFERENCES public.topics(id) ON DELETE SET NULL;


--
-- Name: scm_change_requests scm_change_requests_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scm_change_requests
    ADD CONSTRAINT scm_change_requests_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: scm_change_requests scm_change_requests_work_id_works_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scm_change_requests
    ADD CONSTRAINT scm_change_requests_work_id_works_id_fk FOREIGN KEY (work_id) REFERENCES public.works(id) ON DELETE SET NULL;


--
-- Name: scm_change_requests scm_change_requests_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scm_change_requests
    ADD CONSTRAINT scm_change_requests_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: scm_identities scm_identities_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scm_identities
    ADD CONSTRAINT scm_identities_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: scm_installations scm_installations_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scm_installations
    ADD CONSTRAINT scm_installations_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: scm_installations scm_installations_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scm_installations
    ADD CONSTRAINT scm_installations_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: session_groups session_groups_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.session_groups
    ADD CONSTRAINT session_groups_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: session_groups session_groups_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.session_groups
    ADD CONSTRAINT session_groups_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: sessions sessions_group_id_session_groups_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sessions
    ADD CONSTRAINT sessions_group_id_session_groups_id_fk FOREIGN KEY (group_id) REFERENCES public.session_groups(id) ON DELETE SET NULL;


--
-- Name: sessions sessions_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sessions
    ADD CONSTRAINT sessions_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: sessions sessions_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sessions
    ADD CONSTRAINT sessions_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: signal_decision_labels signal_decision_labels_decision_id_signal_decisions_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.signal_decision_labels
    ADD CONSTRAINT signal_decision_labels_decision_id_signal_decisions_id_fk FOREIGN KEY (decision_id) REFERENCES public.signal_decisions(id) ON DELETE CASCADE;


--
-- Name: signal_decisions signal_decisions_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.signal_decisions
    ADD CONSTRAINT signal_decisions_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE SET NULL;


--
-- Name: signal_decisions signal_decisions_signal_id_signals_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.signal_decisions
    ADD CONSTRAINT signal_decisions_signal_id_signals_id_fk FOREIGN KEY (signal_id) REFERENCES public.signals(id) ON DELETE CASCADE;


--
-- Name: signal_decisions signal_decisions_topic_id_topics_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.signal_decisions
    ADD CONSTRAINT signal_decisions_topic_id_topics_id_fk FOREIGN KEY (topic_id) REFERENCES public.topics(id) ON DELETE SET NULL;


--
-- Name: signal_decisions signal_decisions_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.signal_decisions
    ADD CONSTRAINT signal_decisions_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: signal_decisions signal_decisions_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.signal_decisions
    ADD CONSTRAINT signal_decisions_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: signals signals_account_id_agent_accounts_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.signals
    ADD CONSTRAINT signals_account_id_agent_accounts_id_fk FOREIGN KEY (account_id) REFERENCES public.agent_accounts(id) ON DELETE SET NULL;


--
-- Name: signals signals_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.signals
    ADD CONSTRAINT signals_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE SET NULL;


--
-- Name: signals signals_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.signals
    ADD CONSTRAINT signals_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: signals signals_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.signals
    ADD CONSTRAINT signals_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: task_activities task_activities_actor_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_activities
    ADD CONSTRAINT task_activities_actor_agent_id_agents_id_fk FOREIGN KEY (actor_agent_id) REFERENCES public.agents(id) ON DELETE SET NULL;


--
-- Name: task_activities task_activities_actor_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_activities
    ADD CONSTRAINT task_activities_actor_user_id_users_id_fk FOREIGN KEY (actor_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: task_activities task_activities_task_id_tasks_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_activities
    ADD CONSTRAINT task_activities_task_id_tasks_id_fk FOREIGN KEY (task_id) REFERENCES public.tasks(id) ON DELETE CASCADE;


--
-- Name: task_activities task_activities_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_activities
    ADD CONSTRAINT task_activities_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: task_activities task_activities_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_activities
    ADD CONSTRAINT task_activities_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: task_comments task_comments_author_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_comments
    ADD CONSTRAINT task_comments_author_agent_id_agents_id_fk FOREIGN KEY (author_agent_id) REFERENCES public.agents(id) ON DELETE SET NULL;


--
-- Name: task_comments task_comments_author_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_comments
    ADD CONSTRAINT task_comments_author_user_id_users_id_fk FOREIGN KEY (author_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: task_comments task_comments_brief_id_briefs_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_comments
    ADD CONSTRAINT task_comments_brief_id_briefs_id_fk FOREIGN KEY (brief_id) REFERENCES public.briefs(id) ON DELETE SET NULL;


--
-- Name: task_comments task_comments_task_id_tasks_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_comments
    ADD CONSTRAINT task_comments_task_id_tasks_id_fk FOREIGN KEY (task_id) REFERENCES public.tasks(id) ON DELETE CASCADE;


--
-- Name: task_comments task_comments_topic_id_topics_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_comments
    ADD CONSTRAINT task_comments_topic_id_topics_id_fk FOREIGN KEY (topic_id) REFERENCES public.topics(id) ON DELETE SET NULL;


--
-- Name: task_comments task_comments_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_comments
    ADD CONSTRAINT task_comments_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: task_comments task_comments_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_comments
    ADD CONSTRAINT task_comments_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: task_dependencies task_dependencies_depends_on_id_tasks_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_dependencies
    ADD CONSTRAINT task_dependencies_depends_on_id_tasks_id_fk FOREIGN KEY (depends_on_id) REFERENCES public.tasks(id) ON DELETE CASCADE;


--
-- Name: task_dependencies task_dependencies_task_id_tasks_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_dependencies
    ADD CONSTRAINT task_dependencies_task_id_tasks_id_fk FOREIGN KEY (task_id) REFERENCES public.tasks(id) ON DELETE CASCADE;


--
-- Name: task_dependencies task_dependencies_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_dependencies
    ADD CONSTRAINT task_dependencies_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: task_dependencies task_dependencies_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_dependencies
    ADD CONSTRAINT task_dependencies_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: task_documents task_documents_document_id_documents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_documents
    ADD CONSTRAINT task_documents_document_id_documents_id_fk FOREIGN KEY (document_id) REFERENCES public.documents(id) ON DELETE CASCADE;


--
-- Name: task_documents task_documents_task_id_tasks_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_documents
    ADD CONSTRAINT task_documents_task_id_tasks_id_fk FOREIGN KEY (task_id) REFERENCES public.tasks(id) ON DELETE CASCADE;


--
-- Name: task_documents task_documents_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_documents
    ADD CONSTRAINT task_documents_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: task_documents task_documents_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_documents
    ADD CONSTRAINT task_documents_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: task_external_links task_external_links_task_id_tasks_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_external_links
    ADD CONSTRAINT task_external_links_task_id_tasks_id_fk FOREIGN KEY (task_id) REFERENCES public.tasks(id) ON DELETE CASCADE;


--
-- Name: task_external_links task_external_links_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_external_links
    ADD CONSTRAINT task_external_links_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: task_external_links task_external_links_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_external_links
    ADD CONSTRAINT task_external_links_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: task_label_links task_label_links_label_id_task_labels_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_label_links
    ADD CONSTRAINT task_label_links_label_id_task_labels_id_fk FOREIGN KEY (label_id) REFERENCES public.task_labels(id) ON DELETE CASCADE;


--
-- Name: task_label_links task_label_links_task_id_tasks_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_label_links
    ADD CONSTRAINT task_label_links_task_id_tasks_id_fk FOREIGN KEY (task_id) REFERENCES public.tasks(id) ON DELETE CASCADE;


--
-- Name: task_label_links task_label_links_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_label_links
    ADD CONSTRAINT task_label_links_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: task_label_links task_label_links_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_label_links
    ADD CONSTRAINT task_label_links_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: task_labels task_labels_parent_id_task_labels_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_labels
    ADD CONSTRAINT task_labels_parent_id_task_labels_id_fk FOREIGN KEY (parent_id) REFERENCES public.task_labels(id) ON DELETE CASCADE;


--
-- Name: task_labels task_labels_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_labels
    ADD CONSTRAINT task_labels_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: task_labels task_labels_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_labels
    ADD CONSTRAINT task_labels_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: task_topics task_topics_task_id_tasks_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_topics
    ADD CONSTRAINT task_topics_task_id_tasks_id_fk FOREIGN KEY (task_id) REFERENCES public.tasks(id) ON DELETE CASCADE;


--
-- Name: task_topics task_topics_topic_id_topics_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_topics
    ADD CONSTRAINT task_topics_topic_id_topics_id_fk FOREIGN KEY (topic_id) REFERENCES public.topics(id) ON DELETE CASCADE;


--
-- Name: task_topics task_topics_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_topics
    ADD CONSTRAINT task_topics_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: task_topics task_topics_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.task_topics
    ADD CONSTRAINT task_topics_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: tasks tasks_assignee_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.tasks
    ADD CONSTRAINT tasks_assignee_agent_id_agents_id_fk FOREIGN KEY (assignee_agent_id) REFERENCES public.agents(id) ON DELETE SET NULL;


--
-- Name: tasks tasks_assignee_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.tasks
    ADD CONSTRAINT tasks_assignee_user_id_users_id_fk FOREIGN KEY (assignee_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: tasks tasks_created_by_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.tasks
    ADD CONSTRAINT tasks_created_by_agent_id_agents_id_fk FOREIGN KEY (created_by_agent_id) REFERENCES public.agents(id) ON DELETE SET NULL;


--
-- Name: tasks tasks_created_by_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.tasks
    ADD CONSTRAINT tasks_created_by_user_id_users_id_fk FOREIGN KEY (created_by_user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: tasks tasks_current_topic_id_topics_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.tasks
    ADD CONSTRAINT tasks_current_topic_id_topics_id_fk FOREIGN KEY (current_topic_id) REFERENCES public.topics(id) ON DELETE SET NULL;


--
-- Name: tasks tasks_parent_task_id_tasks_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.tasks
    ADD CONSTRAINT tasks_parent_task_id_tasks_id_fk FOREIGN KEY (parent_task_id) REFERENCES public.tasks(id) ON DELETE SET NULL;


--
-- Name: tasks tasks_project_id_projects_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.tasks
    ADD CONSTRAINT tasks_project_id_projects_id_fk FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE SET NULL;


--
-- Name: tasks tasks_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.tasks
    ADD CONSTRAINT tasks_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: threads threads_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.threads
    ADD CONSTRAINT threads_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: threads threads_group_id_chat_groups_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.threads
    ADD CONSTRAINT threads_group_id_chat_groups_id_fk FOREIGN KEY (group_id) REFERENCES public.chat_groups(id) ON DELETE CASCADE;


--
-- Name: threads threads_parent_thread_id_threads_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.threads
    ADD CONSTRAINT threads_parent_thread_id_threads_id_fk FOREIGN KEY (parent_thread_id) REFERENCES public.threads(id) ON DELETE SET NULL;


--
-- Name: threads threads_topic_id_topics_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.threads
    ADD CONSTRAINT threads_topic_id_topics_id_fk FOREIGN KEY (topic_id) REFERENCES public.topics(id) ON DELETE CASCADE;


--
-- Name: threads threads_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.threads
    ADD CONSTRAINT threads_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: threads threads_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.threads
    ADD CONSTRAINT threads_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: topic_analyses topic_analyses_topic_id_topics_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topic_analyses
    ADD CONSTRAINT topic_analyses_topic_id_topics_id_fk FOREIGN KEY (topic_id) REFERENCES public.topics(id) ON DELETE CASCADE;


--
-- Name: topic_analyses topic_analyses_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topic_analyses
    ADD CONSTRAINT topic_analyses_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: topic_analyses topic_analyses_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topic_analyses
    ADD CONSTRAINT topic_analyses_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: topic_comment_mentions topic_comment_mentions_comment_id_topic_comments_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topic_comment_mentions
    ADD CONSTRAINT topic_comment_mentions_comment_id_topic_comments_id_fk FOREIGN KEY (comment_id) REFERENCES public.topic_comments(id) ON DELETE CASCADE;


--
-- Name: topic_comment_mentions topic_comment_mentions_mentioned_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topic_comment_mentions
    ADD CONSTRAINT topic_comment_mentions_mentioned_user_id_users_id_fk FOREIGN KEY (mentioned_user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: topic_comment_mentions topic_comment_mentions_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topic_comment_mentions
    ADD CONSTRAINT topic_comment_mentions_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: topic_comments topic_comments_author_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topic_comments
    ADD CONSTRAINT topic_comments_author_user_id_users_id_fk FOREIGN KEY (author_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: topic_comments topic_comments_message_id_messages_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topic_comments
    ADD CONSTRAINT topic_comments_message_id_messages_id_fk FOREIGN KEY (message_id) REFERENCES public.messages(id) ON DELETE SET NULL;


--
-- Name: topic_comments topic_comments_moderated_by_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topic_comments
    ADD CONSTRAINT topic_comments_moderated_by_user_id_users_id_fk FOREIGN KEY (moderated_by_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: topic_comments topic_comments_parent_comment_id_topic_comments_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topic_comments
    ADD CONSTRAINT topic_comments_parent_comment_id_topic_comments_id_fk FOREIGN KEY (parent_comment_id) REFERENCES public.topic_comments(id);


--
-- Name: topic_comments topic_comments_topic_id_topics_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topic_comments
    ADD CONSTRAINT topic_comments_topic_id_topics_id_fk FOREIGN KEY (topic_id) REFERENCES public.topics(id) ON DELETE CASCADE;


--
-- Name: topic_comments topic_comments_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topic_comments
    ADD CONSTRAINT topic_comments_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: topic_documents topic_documents_document_id_documents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topic_documents
    ADD CONSTRAINT topic_documents_document_id_documents_id_fk FOREIGN KEY (document_id) REFERENCES public.documents(id) ON DELETE CASCADE;


--
-- Name: topic_documents topic_documents_topic_id_topics_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topic_documents
    ADD CONSTRAINT topic_documents_topic_id_topics_id_fk FOREIGN KEY (topic_id) REFERENCES public.topics(id) ON DELETE CASCADE;


--
-- Name: topic_documents topic_documents_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topic_documents
    ADD CONSTRAINT topic_documents_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: topic_documents topic_documents_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topic_documents
    ADD CONSTRAINT topic_documents_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: topic_shares topic_shares_topic_id_topics_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topic_shares
    ADD CONSTRAINT topic_shares_topic_id_topics_id_fk FOREIGN KEY (topic_id) REFERENCES public.topics(id) ON DELETE CASCADE;


--
-- Name: topic_shares topic_shares_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topic_shares
    ADD CONSTRAINT topic_shares_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: topic_shares topic_shares_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topic_shares
    ADD CONSTRAINT topic_shares_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: topics topics_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topics
    ADD CONSTRAINT topics_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: topics topics_group_id_chat_groups_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topics
    ADD CONSTRAINT topics_group_id_chat_groups_id_fk FOREIGN KEY (group_id) REFERENCES public.chat_groups(id) ON DELETE CASCADE;


--
-- Name: topics topics_project_id_projects_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topics
    ADD CONSTRAINT topics_project_id_projects_id_fk FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE SET NULL;


--
-- Name: topics topics_project_working_directory_id_project_working_directories; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topics
    ADD CONSTRAINT topics_project_working_directory_id_project_working_directories FOREIGN KEY (project_working_directory_id) REFERENCES public.project_working_directories(id) ON DELETE SET NULL;


--
-- Name: topics topics_session_id_sessions_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topics
    ADD CONSTRAINT topics_session_id_sessions_id_fk FOREIGN KEY (session_id) REFERENCES public.sessions(id) ON DELETE CASCADE;


--
-- Name: topics topics_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topics
    ADD CONSTRAINT topics_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: topics topics_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.topics
    ADD CONSTRAINT topics_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: trash_items trash_items_deleted_by_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.trash_items
    ADD CONSTRAINT trash_items_deleted_by_user_id_users_id_fk FOREIGN KEY (deleted_by_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: trash_items trash_items_root_id_trash_items_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.trash_items
    ADD CONSTRAINT trash_items_root_id_trash_items_id_fk FOREIGN KEY (root_id) REFERENCES public.trash_items(id) ON DELETE CASCADE;


--
-- Name: trash_items trash_items_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.trash_items
    ADD CONSTRAINT trash_items_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: trash_items trash_items_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.trash_items
    ADD CONSTRAINT trash_items_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: two_factor two_factor_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.two_factor
    ADD CONSTRAINT two_factor_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: unstructured_chunks unstructured_chunks_composite_id_chunks_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.unstructured_chunks
    ADD CONSTRAINT unstructured_chunks_composite_id_chunks_id_fk FOREIGN KEY (composite_id) REFERENCES public.chunks(id) ON DELETE CASCADE;


--
-- Name: unstructured_chunks unstructured_chunks_file_id_files_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.unstructured_chunks
    ADD CONSTRAINT unstructured_chunks_file_id_files_id_fk FOREIGN KEY (file_id) REFERENCES public.files(id) ON DELETE CASCADE;


--
-- Name: unstructured_chunks unstructured_chunks_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.unstructured_chunks
    ADD CONSTRAINT unstructured_chunks_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: unstructured_chunks unstructured_chunks_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.unstructured_chunks
    ADD CONSTRAINT unstructured_chunks_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: user_connector_tools user_connector_tools_user_connector_id_user_connectors_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_connector_tools
    ADD CONSTRAINT user_connector_tools_user_connector_id_user_connectors_id_fk FOREIGN KEY (user_connector_id) REFERENCES public.user_connectors(id) ON DELETE CASCADE;


--
-- Name: user_connector_tools user_connector_tools_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_connector_tools
    ADD CONSTRAINT user_connector_tools_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_connector_tools user_connector_tools_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_connector_tools
    ADD CONSTRAINT user_connector_tools_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: user_connectors user_connectors_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_connectors
    ADD CONSTRAINT user_connectors_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: user_connectors user_connectors_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_connectors
    ADD CONSTRAINT user_connectors_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_connectors user_connectors_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_connectors
    ADD CONSTRAINT user_connectors_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: user_contact_requests user_contact_requests_addressee_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_contact_requests
    ADD CONSTRAINT user_contact_requests_addressee_id_users_id_fk FOREIGN KEY (addressee_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_contact_requests user_contact_requests_requester_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_contact_requests
    ADD CONSTRAINT user_contact_requests_requester_id_users_id_fk FOREIGN KEY (requester_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_contact_requests user_contact_requests_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_contact_requests
    ADD CONSTRAINT user_contact_requests_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: user_contact_tag_assignments user_contact_tag_assignments_contact_id_user_contacts_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_contact_tag_assignments
    ADD CONSTRAINT user_contact_tag_assignments_contact_id_user_contacts_id_fk FOREIGN KEY (contact_id) REFERENCES public.user_contacts(id) ON DELETE CASCADE;


--
-- Name: user_contact_tag_assignments user_contact_tag_assignments_tag_id_user_contact_tags_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_contact_tag_assignments
    ADD CONSTRAINT user_contact_tag_assignments_tag_id_user_contact_tags_id_fk FOREIGN KEY (tag_id) REFERENCES public.user_contact_tags(id) ON DELETE CASCADE;


--
-- Name: user_contact_tag_assignments user_contact_tag_assignments_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_contact_tag_assignments
    ADD CONSTRAINT user_contact_tag_assignments_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_contact_tags user_contact_tags_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_contact_tags
    ADD CONSTRAINT user_contact_tags_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_contacts user_contacts_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_contacts
    ADD CONSTRAINT user_contacts_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: user_contacts user_contacts_contact_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_contacts
    ADD CONSTRAINT user_contacts_contact_user_id_users_id_fk FOREIGN KEY (contact_user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_contacts user_contacts_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_contacts
    ADD CONSTRAINT user_contacts_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_contacts user_contacts_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_contacts
    ADD CONSTRAINT user_contacts_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: user_emoji_packs user_emoji_packs_pack_id_emoji_packs_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_emoji_packs
    ADD CONSTRAINT user_emoji_packs_pack_id_emoji_packs_id_fk FOREIGN KEY (pack_id) REFERENCES public.emoji_packs(id) ON DELETE CASCADE;


--
-- Name: user_emoji_packs user_emoji_packs_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_emoji_packs
    ADD CONSTRAINT user_emoji_packs_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_favorites user_favorites_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_favorites
    ADD CONSTRAINT user_favorites_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_favorites user_favorites_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_favorites
    ADD CONSTRAINT user_favorites_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: user_installed_plugins user_installed_plugins_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_installed_plugins
    ADD CONSTRAINT user_installed_plugins_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_installed_plugins user_installed_plugins_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_installed_plugins
    ADD CONSTRAINT user_installed_plugins_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: user_memories_activities user_memories_activities_dossier_id_user_memories_dossiers_id_f; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_activities
    ADD CONSTRAINT user_memories_activities_dossier_id_user_memories_dossiers_id_f FOREIGN KEY (dossier_id) REFERENCES public.user_memories_dossiers(id) ON DELETE SET NULL NOT VALID;


--
-- Name: user_memories_activities user_memories_activities_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_activities
    ADD CONSTRAINT user_memories_activities_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_memories_activities user_memories_activities_user_memory_id_user_memories_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_activities
    ADD CONSTRAINT user_memories_activities_user_memory_id_user_memories_id_fk FOREIGN KEY (user_memory_id) REFERENCES public.user_memories(id) ON DELETE CASCADE;


--
-- Name: user_memories_context_projects user_memories_context_projects_context_id_user_memories_context; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_context_projects
    ADD CONSTRAINT user_memories_context_projects_context_id_user_memories_context FOREIGN KEY (context_id) REFERENCES public.user_memories_contexts(id) ON DELETE CASCADE;


--
-- Name: user_memories_context_projects user_memories_context_projects_project_id_projects_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_context_projects
    ADD CONSTRAINT user_memories_context_projects_project_id_projects_id_fk FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE;


--
-- Name: user_memories_context_projects user_memories_context_projects_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_context_projects
    ADD CONSTRAINT user_memories_context_projects_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_memories_contexts user_memories_contexts_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_contexts
    ADD CONSTRAINT user_memories_contexts_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_memories_contexts user_memories_contexts_user_memory_id_user_memories_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_contexts
    ADD CONSTRAINT user_memories_contexts_user_memory_id_user_memories_id_fk FOREIGN KEY (user_memory_id) REFERENCES public.user_memories(id) ON DELETE CASCADE NOT VALID;


--
-- Name: user_memories_dossiers user_memories_dossiers_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_dossiers
    ADD CONSTRAINT user_memories_dossiers_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: user_memories_dossiers user_memories_dossiers_context_id_user_memories_contexts_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_dossiers
    ADD CONSTRAINT user_memories_dossiers_context_id_user_memories_contexts_id_fk FOREIGN KEY (context_id) REFERENCES public.user_memories_contexts(id) ON DELETE SET NULL;


--
-- Name: user_memories_dossiers user_memories_dossiers_project_id_projects_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_dossiers
    ADD CONSTRAINT user_memories_dossiers_project_id_projects_id_fk FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE;


--
-- Name: user_memories_dossiers user_memories_dossiers_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_dossiers
    ADD CONSTRAINT user_memories_dossiers_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_memories_dossiers user_memories_dossiers_user_memory_id_user_memories_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_dossiers
    ADD CONSTRAINT user_memories_dossiers_user_memory_id_user_memories_id_fk FOREIGN KEY (user_memory_id) REFERENCES public.user_memories(id) ON DELETE CASCADE;


--
-- Name: user_memories_dossiers user_memories_dossiers_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_dossiers
    ADD CONSTRAINT user_memories_dossiers_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: user_memories_edges user_memories_edges_source_memory_id_user_memories_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_edges
    ADD CONSTRAINT user_memories_edges_source_memory_id_user_memories_id_fk FOREIGN KEY (source_memory_id) REFERENCES public.user_memories(id) ON DELETE CASCADE;


--
-- Name: user_memories_edges user_memories_edges_target_memory_id_user_memories_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_edges
    ADD CONSTRAINT user_memories_edges_target_memory_id_user_memories_id_fk FOREIGN KEY (target_memory_id) REFERENCES public.user_memories(id) ON DELETE CASCADE;


--
-- Name: user_memories_edges user_memories_edges_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_edges
    ADD CONSTRAINT user_memories_edges_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_memories_edges user_memories_edges_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_edges
    ADD CONSTRAINT user_memories_edges_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: user_memories_entities user_memories_entities_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_entities
    ADD CONSTRAINT user_memories_entities_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: user_memories_entities user_memories_entities_parent_entity_id_user_memories_entities_; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_entities
    ADD CONSTRAINT user_memories_entities_parent_entity_id_user_memories_entities_ FOREIGN KEY (parent_entity_id) REFERENCES public.user_memories_entities(id) ON DELETE SET NULL;


--
-- Name: user_memories_entities user_memories_entities_project_id_projects_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_entities
    ADD CONSTRAINT user_memories_entities_project_id_projects_id_fk FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE;


--
-- Name: user_memories_entities user_memories_entities_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_entities
    ADD CONSTRAINT user_memories_entities_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_memories_entities user_memories_entities_user_memory_id_user_memories_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_entities
    ADD CONSTRAINT user_memories_entities_user_memory_id_user_memories_id_fk FOREIGN KEY (user_memory_id) REFERENCES public.user_memories(id) ON DELETE CASCADE;


--
-- Name: user_memories_entities user_memories_entities_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_entities
    ADD CONSTRAINT user_memories_entities_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: user_memories_entity_names user_memories_entity_names_entity_id_user_memories_entities_id_; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_entity_names
    ADD CONSTRAINT user_memories_entity_names_entity_id_user_memories_entities_id_ FOREIGN KEY (entity_id) REFERENCES public.user_memories_entities(id) ON DELETE CASCADE;


--
-- Name: user_memories_entity_names user_memories_entity_names_source_memory_id_user_memories_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_entity_names
    ADD CONSTRAINT user_memories_entity_names_source_memory_id_user_memories_id_fk FOREIGN KEY (source_memory_id) REFERENCES public.user_memories(id) ON DELETE SET NULL;


--
-- Name: user_memories_entity_names user_memories_entity_names_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_entity_names
    ADD CONSTRAINT user_memories_entity_names_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_memories_entity_names user_memories_entity_names_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_entity_names
    ADD CONSTRAINT user_memories_entity_names_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: user_memories_experiences user_memories_experiences_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_experiences
    ADD CONSTRAINT user_memories_experiences_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_memories_experiences user_memories_experiences_user_memory_id_user_memories_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_experiences
    ADD CONSTRAINT user_memories_experiences_user_memory_id_user_memories_id_fk FOREIGN KEY (user_memory_id) REFERENCES public.user_memories(id) ON DELETE CASCADE;


--
-- Name: user_memories_identities user_memories_identities_entity_id_user_memories_entities_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_identities
    ADD CONSTRAINT user_memories_identities_entity_id_user_memories_entities_id_fk FOREIGN KEY (entity_id) REFERENCES public.user_memories_entities(id) ON DELETE SET NULL NOT VALID;


--
-- Name: user_memories_identities user_memories_identities_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_identities
    ADD CONSTRAINT user_memories_identities_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_memories_identities user_memories_identities_user_memory_id_user_memories_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_identities
    ADD CONSTRAINT user_memories_identities_user_memory_id_user_memories_id_fk FOREIGN KEY (user_memory_id) REFERENCES public.user_memories(id) ON DELETE CASCADE;


--
-- Name: user_memories_operations user_memories_operations_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_operations
    ADD CONSTRAINT user_memories_operations_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_memories_operations user_memories_operations_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_operations
    ADD CONSTRAINT user_memories_operations_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: user_memories_preferences user_memories_preferences_applies_to_entity_id_user_memories_en; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_preferences
    ADD CONSTRAINT user_memories_preferences_applies_to_entity_id_user_memories_en FOREIGN KEY (applies_to_entity_id) REFERENCES public.user_memories_entities(id) ON DELETE SET NULL NOT VALID;


--
-- Name: user_memories_preferences user_memories_preferences_holder_entity_id_user_memories_entiti; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_preferences
    ADD CONSTRAINT user_memories_preferences_holder_entity_id_user_memories_entiti FOREIGN KEY (holder_entity_id) REFERENCES public.user_memories_entities(id) ON DELETE SET NULL NOT VALID;


--
-- Name: user_memories_preferences user_memories_preferences_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_preferences
    ADD CONSTRAINT user_memories_preferences_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_memories_preferences user_memories_preferences_user_memory_id_user_memories_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories_preferences
    ADD CONSTRAINT user_memories_preferences_user_memory_id_user_memories_id_fk FOREIGN KEY (user_memory_id) REFERENCES public.user_memories(id) ON DELETE CASCADE;


--
-- Name: user_memories user_memories_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memories
    ADD CONSTRAINT user_memories_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_memory_persona_document_histories user_memory_persona_document_histories_persona_id_user_memory_p; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memory_persona_document_histories
    ADD CONSTRAINT user_memory_persona_document_histories_persona_id_user_memory_p FOREIGN KEY (persona_id) REFERENCES public.user_memory_persona_documents(id) ON DELETE CASCADE;


--
-- Name: user_memory_persona_document_histories user_memory_persona_document_histories_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memory_persona_document_histories
    ADD CONSTRAINT user_memory_persona_document_histories_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_memory_persona_documents user_memory_persona_documents_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_memory_persona_documents
    ADD CONSTRAINT user_memory_persona_documents_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_settings user_settings_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_settings
    ADD CONSTRAINT user_settings_id_users_id_fk FOREIGN KEY (id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: verify_check_results verify_check_results_operation_id_agent_operations_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_check_results
    ADD CONSTRAINT verify_check_results_operation_id_agent_operations_id_fk FOREIGN KEY (operation_id) REFERENCES public.agent_operations(id) ON DELETE SET NULL;


--
-- Name: verify_check_results verify_check_results_repair_operation_id_agent_operations_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_check_results
    ADD CONSTRAINT verify_check_results_repair_operation_id_agent_operations_id_fk FOREIGN KEY (repair_operation_id) REFERENCES public.agent_operations(id) ON DELETE SET NULL;


--
-- Name: verify_check_results verify_check_results_source_criterion_id_verify_criteria_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_check_results
    ADD CONSTRAINT verify_check_results_source_criterion_id_verify_criteria_id_fk FOREIGN KEY (source_criterion_id) REFERENCES public.verify_criteria(id) ON DELETE SET NULL;


--
-- Name: verify_check_results verify_check_results_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_check_results
    ADD CONSTRAINT verify_check_results_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: verify_check_results verify_check_results_verifier_operation_id_agent_operations_id_; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_check_results
    ADD CONSTRAINT verify_check_results_verifier_operation_id_agent_operations_id_ FOREIGN KEY (verifier_operation_id) REFERENCES public.agent_operations(id) ON DELETE SET NULL;


--
-- Name: verify_check_results verify_check_results_verifier_tracing_id_llm_generation_tracing; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_check_results
    ADD CONSTRAINT verify_check_results_verifier_tracing_id_llm_generation_tracing FOREIGN KEY (verifier_tracing_id) REFERENCES public.llm_generation_tracing(id) ON DELETE SET NULL;


--
-- Name: verify_check_results verify_check_results_verify_run_id_verify_runs_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_check_results
    ADD CONSTRAINT verify_check_results_verify_run_id_verify_runs_id_fk FOREIGN KEY (verify_run_id) REFERENCES public.verify_runs(id) ON DELETE CASCADE;


--
-- Name: verify_check_results verify_check_results_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_check_results
    ADD CONSTRAINT verify_check_results_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: verify_criteria verify_criteria_document_id_documents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_criteria
    ADD CONSTRAINT verify_criteria_document_id_documents_id_fk FOREIGN KEY (document_id) REFERENCES public.documents(id) ON DELETE SET NULL;


--
-- Name: verify_criteria verify_criteria_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_criteria
    ADD CONSTRAINT verify_criteria_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: verify_criteria verify_criteria_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_criteria
    ADD CONSTRAINT verify_criteria_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: verify_evidence verify_evidence_check_result_id_verify_check_results_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_evidence
    ADD CONSTRAINT verify_evidence_check_result_id_verify_check_results_id_fk FOREIGN KEY (check_result_id) REFERENCES public.verify_check_results(id) ON DELETE CASCADE;


--
-- Name: verify_evidence verify_evidence_document_id_documents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_evidence
    ADD CONSTRAINT verify_evidence_document_id_documents_id_fk FOREIGN KEY (document_id) REFERENCES public.documents(id) ON DELETE SET NULL;


--
-- Name: verify_evidence verify_evidence_file_id_files_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_evidence
    ADD CONSTRAINT verify_evidence_file_id_files_id_fk FOREIGN KEY (file_id) REFERENCES public.files(id) ON DELETE SET NULL;


--
-- Name: verify_evidence verify_evidence_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_evidence
    ADD CONSTRAINT verify_evidence_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: verify_evidence verify_evidence_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_evidence
    ADD CONSTRAINT verify_evidence_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: verify_reports verify_reports_operation_id_agent_operations_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_reports
    ADD CONSTRAINT verify_reports_operation_id_agent_operations_id_fk FOREIGN KEY (operation_id) REFERENCES public.agent_operations(id) ON DELETE SET NULL;


--
-- Name: verify_reports verify_reports_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_reports
    ADD CONSTRAINT verify_reports_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: verify_reports verify_reports_verify_run_id_verify_runs_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_reports
    ADD CONSTRAINT verify_reports_verify_run_id_verify_runs_id_fk FOREIGN KEY (verify_run_id) REFERENCES public.verify_runs(id) ON DELETE CASCADE;


--
-- Name: verify_reports verify_reports_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_reports
    ADD CONSTRAINT verify_reports_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: verify_review_predictions verify_review_predictions_check_result_id_verify_check_results_; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_review_predictions
    ADD CONSTRAINT verify_review_predictions_check_result_id_verify_check_results_ FOREIGN KEY (check_result_id) REFERENCES public.verify_check_results(id) ON DELETE CASCADE;


--
-- Name: verify_review_predictions verify_review_predictions_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_review_predictions
    ADD CONSTRAINT verify_review_predictions_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: verify_review_predictions verify_review_predictions_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_review_predictions
    ADD CONSTRAINT verify_review_predictions_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: verify_rubric_criteria verify_rubric_criteria_criterion_id_verify_criteria_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_rubric_criteria
    ADD CONSTRAINT verify_rubric_criteria_criterion_id_verify_criteria_id_fk FOREIGN KEY (criterion_id) REFERENCES public.verify_criteria(id) ON DELETE CASCADE;


--
-- Name: verify_rubric_criteria verify_rubric_criteria_rubric_id_verify_rubrics_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_rubric_criteria
    ADD CONSTRAINT verify_rubric_criteria_rubric_id_verify_rubrics_id_fk FOREIGN KEY (rubric_id) REFERENCES public.verify_rubrics(id) ON DELETE CASCADE;


--
-- Name: verify_rubric_criteria verify_rubric_criteria_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_rubric_criteria
    ADD CONSTRAINT verify_rubric_criteria_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: verify_rubric_criteria verify_rubric_criteria_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_rubric_criteria
    ADD CONSTRAINT verify_rubric_criteria_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: verify_rubrics verify_rubrics_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_rubrics
    ADD CONSTRAINT verify_rubrics_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: verify_rubrics verify_rubrics_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_rubrics
    ADD CONSTRAINT verify_rubrics_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: verify_runs verify_runs_acceptance_id_acceptances_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_runs
    ADD CONSTRAINT verify_runs_acceptance_id_acceptances_id_fk FOREIGN KEY (acceptance_id) REFERENCES public.acceptances(id) ON DELETE SET NULL;


--
-- Name: verify_runs verify_runs_operation_id_agent_operations_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_runs
    ADD CONSTRAINT verify_runs_operation_id_agent_operations_id_fk FOREIGN KEY (operation_id) REFERENCES public.agent_operations(id) ON DELETE SET NULL;


--
-- Name: verify_runs verify_runs_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_runs
    ADD CONSTRAINT verify_runs_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: verify_runs verify_runs_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.verify_runs
    ADD CONSTRAINT verify_runs_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: widget_runs widget_runs_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.widget_runs
    ADD CONSTRAINT widget_runs_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: widget_runs widget_runs_version_id_widget_versions_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.widget_runs
    ADD CONSTRAINT widget_runs_version_id_widget_versions_id_fk FOREIGN KEY (version_id) REFERENCES public.widget_versions(id) ON DELETE CASCADE;


--
-- Name: widget_runs widget_runs_widget_id_widgets_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.widget_runs
    ADD CONSTRAINT widget_runs_widget_id_widgets_id_fk FOREIGN KEY (widget_id) REFERENCES public.widgets(id) ON DELETE CASCADE;


--
-- Name: widget_runs widget_runs_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.widget_runs
    ADD CONSTRAINT widget_runs_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: widget_versions widget_versions_parent_version_id_widget_versions_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.widget_versions
    ADD CONSTRAINT widget_versions_parent_version_id_widget_versions_id_fk FOREIGN KEY (parent_version_id) REFERENCES public.widget_versions(id) ON DELETE SET NULL;


--
-- Name: widget_versions widget_versions_published_by_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.widget_versions
    ADD CONSTRAINT widget_versions_published_by_user_id_users_id_fk FOREIGN KEY (published_by_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: widget_versions widget_versions_source_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.widget_versions
    ADD CONSTRAINT widget_versions_source_agent_id_agents_id_fk FOREIGN KEY (source_agent_id) REFERENCES public.agents(id) ON DELETE SET NULL;


--
-- Name: widget_versions widget_versions_source_topic_id_topics_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.widget_versions
    ADD CONSTRAINT widget_versions_source_topic_id_topics_id_fk FOREIGN KEY (source_topic_id) REFERENCES public.topics(id) ON DELETE SET NULL;


--
-- Name: widget_versions widget_versions_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.widget_versions
    ADD CONSTRAINT widget_versions_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: widget_versions widget_versions_widget_id_widgets_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.widget_versions
    ADD CONSTRAINT widget_versions_widget_id_widgets_id_fk FOREIGN KEY (widget_id) REFERENCES public.widgets(id) ON DELETE CASCADE;


--
-- Name: widget_versions widget_versions_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.widget_versions
    ADD CONSTRAINT widget_versions_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: widgets widgets_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.widgets
    ADD CONSTRAINT widgets_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE;


--
-- Name: widgets widgets_draft_version_id_widget_versions_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.widgets
    ADD CONSTRAINT widgets_draft_version_id_widget_versions_id_fk FOREIGN KEY (draft_version_id) REFERENCES public.widget_versions(id) ON DELETE SET NULL;


--
-- Name: widgets widgets_metric_id_metrics_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.widgets
    ADD CONSTRAINT widgets_metric_id_metrics_id_fk FOREIGN KEY (metric_id) REFERENCES public.metrics(id) ON DELETE SET NULL;


--
-- Name: widgets widgets_project_id_projects_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.widgets
    ADD CONSTRAINT widgets_project_id_projects_id_fk FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE;


--
-- Name: widgets widgets_published_version_id_widget_versions_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.widgets
    ADD CONSTRAINT widgets_published_version_id_widget_versions_id_fk FOREIGN KEY (published_version_id) REFERENCES public.widget_versions(id) ON DELETE SET NULL;


--
-- Name: widgets widgets_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.widgets
    ADD CONSTRAINT widgets_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: widgets widgets_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.widgets
    ADD CONSTRAINT widgets_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: work_versions work_versions_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.work_versions
    ADD CONSTRAINT work_versions_agent_id_agents_id_fk FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE SET NULL;


--
-- Name: work_versions work_versions_message_id_messages_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.work_versions
    ADD CONSTRAINT work_versions_message_id_messages_id_fk FOREIGN KEY (message_id) REFERENCES public.messages(id) ON DELETE SET NULL;


--
-- Name: work_versions work_versions_thread_id_threads_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.work_versions
    ADD CONSTRAINT work_versions_thread_id_threads_id_fk FOREIGN KEY (thread_id) REFERENCES public.threads(id) ON DELETE SET NULL;


--
-- Name: work_versions work_versions_topic_id_topics_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.work_versions
    ADD CONSTRAINT work_versions_topic_id_topics_id_fk FOREIGN KEY (topic_id) REFERENCES public.topics(id) ON DELETE SET NULL;


--
-- Name: work_versions work_versions_work_id_works_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.work_versions
    ADD CONSTRAINT work_versions_work_id_works_id_fk FOREIGN KEY (work_id) REFERENCES public.works(id) ON DELETE CASCADE;


--
-- Name: works works_origin_agent_id_agents_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.works
    ADD CONSTRAINT works_origin_agent_id_agents_id_fk FOREIGN KEY (origin_agent_id) REFERENCES public.agents(id) ON DELETE SET NULL;


--
-- Name: works works_origin_thread_id_threads_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.works
    ADD CONSTRAINT works_origin_thread_id_threads_id_fk FOREIGN KEY (origin_thread_id) REFERENCES public.threads(id) ON DELETE SET NULL;


--
-- Name: works works_origin_topic_id_topics_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.works
    ADD CONSTRAINT works_origin_topic_id_topics_id_fk FOREIGN KEY (origin_topic_id) REFERENCES public.topics(id) ON DELETE SET NULL;


--
-- Name: works works_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.works
    ADD CONSTRAINT works_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: works works_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.works
    ADD CONSTRAINT works_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: workspace_audit_logs workspace_audit_logs_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workspace_audit_logs
    ADD CONSTRAINT workspace_audit_logs_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: workspace_invitations workspace_invitations_inviter_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workspace_invitations
    ADD CONSTRAINT workspace_invitations_inviter_id_users_id_fk FOREIGN KEY (inviter_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: workspace_invitations workspace_invitations_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workspace_invitations
    ADD CONSTRAINT workspace_invitations_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: workspace_members workspace_members_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workspace_members
    ADD CONSTRAINT workspace_members_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: workspace_members workspace_members_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workspace_members
    ADD CONSTRAINT workspace_members_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: workspace_team_members workspace_team_members_team_workspace_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workspace_team_members
    ADD CONSTRAINT workspace_team_members_team_workspace_fk FOREIGN KEY (team_id, workspace_id) REFERENCES public.workspace_teams(id, workspace_id) ON DELETE CASCADE;


--
-- Name: workspace_team_members workspace_team_members_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workspace_team_members
    ADD CONSTRAINT workspace_team_members_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: workspace_team_members workspace_team_members_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workspace_team_members
    ADD CONSTRAINT workspace_team_members_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: workspace_teams workspace_teams_created_by_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workspace_teams
    ADD CONSTRAINT workspace_teams_created_by_users_id_fk FOREIGN KEY (created_by) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: workspace_teams workspace_teams_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workspace_teams
    ADD CONSTRAINT workspace_teams_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: workspace_user_settings workspace_user_settings_user_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workspace_user_settings
    ADD CONSTRAINT workspace_user_settings_user_id_users_id_fk FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: workspace_user_settings workspace_user_settings_workspace_id_workspaces_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workspace_user_settings
    ADD CONSTRAINT workspace_user_settings_workspace_id_workspaces_id_fk FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: workspaces workspaces_primary_owner_id_users_id_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workspaces
    ADD CONSTRAINT workspaces_primary_owner_id_users_id_fk FOREIGN KEY (primary_owner_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- PostgreSQL database dump complete
--
