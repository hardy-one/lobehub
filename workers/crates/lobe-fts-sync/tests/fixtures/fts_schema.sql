-- Minimal real PostgreSQL 17 fixture extracted verbatim from db/schema.sql for lobe-fts-sync tests.
-- It contains the fts_search_sync_* schema plus the 14 projection source tables and the
-- capture GIN index. Cross-table foreign keys are omitted so tests can insert focused rows.

CREATE EXTENSION IF NOT EXISTS vector;

CREATE SEQUENCE public.fts_search_sync_revision_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

CREATE TABLE public.fts_search_sync_capture_version (
    id text NOT NULL,
    version integer NOT NULL
);

ALTER TABLE ONLY public.fts_search_sync_capture_version
    ADD CONSTRAINT fts_search_sync_capture_version_pkey PRIMARY KEY (id);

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

ALTER TABLE ONLY public.fts_search_sync_outbox
    ADD CONSTRAINT fts_search_sync_outbox_pkey PRIMARY KEY (id);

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

ALTER TABLE ONLY public.agents
    ADD CONSTRAINT agents_pkey PRIMARY KEY (id);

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

ALTER TABLE ONLY public.topics
    ADD CONSTRAINT topics_pkey PRIMARY KEY (id);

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

ALTER TABLE ONLY public.files
    ADD CONSTRAINT files_pkey PRIMARY KEY (id);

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

ALTER TABLE ONLY public.knowledge_bases
    ADD CONSTRAINT knowledge_bases_pkey PRIMARY KEY (id);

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

ALTER TABLE ONLY public.user_memories
    ADD CONSTRAINT user_memories_pkey PRIMARY KEY (id);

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

ALTER TABLE ONLY public.chat_groups
    ADD CONSTRAINT chat_groups_pkey PRIMARY KEY (id);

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

ALTER TABLE ONLY public.user_memories_contexts
    ADD CONSTRAINT user_memories_contexts_pkey PRIMARY KEY (id);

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

ALTER TABLE ONLY public.user_memories_preferences
    ADD CONSTRAINT user_memories_preferences_pkey PRIMARY KEY (id);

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

ALTER TABLE ONLY public.user_memories_activities
    ADD CONSTRAINT user_memories_activities_pkey PRIMARY KEY (id);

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

ALTER TABLE ONLY public.user_memories_identities
    ADD CONSTRAINT user_memories_identities_pkey PRIMARY KEY (id);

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

ALTER TABLE ONLY public.user_memories_experiences
    ADD CONSTRAINT user_memories_experiences_pkey PRIMARY KEY (id);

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

ALTER TABLE ONLY public.user_memory_persona_documents
    ADD CONSTRAINT user_memory_persona_documents_pkey PRIMARY KEY (id);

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

ALTER TABLE ONLY public.documents
    ADD CONSTRAINT documents_pkey PRIMARY KEY (id);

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

ALTER TABLE ONLY public.messages
    ADD CONSTRAINT messages_pkey PRIMARY KEY (id);

CREATE TABLE public.knowledge_base_files (
    knowledge_base_id text NOT NULL,
    file_id text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    user_id text NOT NULL,
    workspace_id text
);

ALTER TABLE ONLY public.knowledge_base_files
    ADD CONSTRAINT knowledge_base_files_knowledge_base_id_file_id_pk PRIMARY KEY (knowledge_base_id, file_id);

CREATE INDEX agents_created_at_idx ON public.agents USING btree (created_at);
CREATE INDEX agents_description_idx ON public.agents USING btree (description);
CREATE INDEX agents_session_group_id_idx ON public.agents USING btree (session_group_id);
CREATE UNIQUE INDEX agents_slug_user_id_unique ON public.agents USING btree (slug, user_id) WHERE (workspace_id IS NULL);
CREATE UNIQUE INDEX agents_slug_workspace_id_unique ON public.agents USING btree (workspace_id, slug) WHERE (workspace_id IS NOT NULL);
CREATE INDEX agents_title_idx ON public.agents USING btree (title);
CREATE INDEX agents_user_id_idx ON public.agents USING btree (user_id);
CREATE INDEX agents_workspace_id_idx ON public.agents USING btree (workspace_id);
CREATE INDEX agents_workspace_visibility_idx ON public.agents USING btree (workspace_id, visibility, user_id);
CREATE UNIQUE INDEX chat_groups_client_id_user_id_unique ON public.chat_groups USING btree (client_id, user_id);
CREATE INDEX chat_groups_group_id_idx ON public.chat_groups USING btree (group_id);
CREATE INDEX chat_groups_user_id_idx ON public.chat_groups USING btree (user_id);
CREATE INDEX chat_groups_workspace_id_idx ON public.chat_groups USING btree (workspace_id);
CREATE INDEX chat_groups_workspace_visibility_idx ON public.chat_groups USING btree (workspace_id, visibility, user_id);
CREATE UNIQUE INDEX client_id_user_id_unique ON public.agents USING btree (client_id, user_id);
CREATE UNIQUE INDEX documents_client_id_user_id_unique ON public.documents USING btree (client_id, user_id);
CREATE INDEX documents_file_id_idx ON public.documents USING btree (file_id);
CREATE INDEX documents_file_type_idx ON public.documents USING btree (file_type);
CREATE INDEX documents_knowledge_base_id_idx ON public.documents USING btree (knowledge_base_id);
CREATE INDEX documents_parent_id_idx ON public.documents USING btree (parent_id);
CREATE UNIQUE INDEX documents_slug_user_id_unique ON public.documents USING btree (slug, user_id) WHERE ((workspace_id IS NULL) AND (slug IS NOT NULL));
CREATE UNIQUE INDEX documents_slug_workspace_id_unique ON public.documents USING btree (workspace_id, slug) WHERE (workspace_id IS NOT NULL);
CREATE INDEX documents_source_idx ON public.documents USING btree (source);
CREATE INDEX documents_source_type_idx ON public.documents USING btree (source_type);
CREATE INDEX documents_user_id_idx ON public.documents USING btree (user_id);
CREATE INDEX documents_workspace_id_idx ON public.documents USING btree (workspace_id);
CREATE INDEX documents_workspace_visibility_idx ON public.documents USING btree (workspace_id, visibility, user_id);
CREATE INDEX file_hash_idx ON public.files USING btree (file_hash);
CREATE INDEX files_chunk_task_id_idx ON public.files USING btree (chunk_task_id);
CREATE UNIQUE INDEX files_client_id_user_id_unique ON public.files USING btree (client_id, user_id);
CREATE INDEX files_embedding_task_id_idx ON public.files USING btree (embedding_task_id);
CREATE INDEX files_parent_id_idx ON public.files USING btree (parent_id);
CREATE INDEX files_user_id_idx ON public.files USING btree (user_id);
CREATE INDEX files_workspace_id_idx ON public.files USING btree (workspace_id);
CREATE INDEX files_workspace_visibility_idx ON public.files USING btree (workspace_id, visibility, user_id);
CREATE INDEX fts_search_sync_outbox_claim_idx ON public.fts_search_sync_outbox USING btree (priority, available_at, revision) WHERE (dead_at IS NULL);
CREATE INDEX fts_search_sync_outbox_dead_idx ON public.fts_search_sync_outbox USING btree (dead_at) WHERE (dead_at IS NOT NULL);
CREATE UNIQUE INDEX fts_search_sync_outbox_entity_document_id_unique ON public.fts_search_sync_outbox USING btree (entity, document_id);
CREATE INDEX fts_search_sync_outbox_lease_idx ON public.fts_search_sync_outbox USING btree (locked_until) WHERE ((dead_at IS NULL) AND (locked_until IS NOT NULL));
CREATE INDEX knowledge_base_files_file_id_idx ON public.knowledge_base_files USING btree (file_id);
CREATE INDEX knowledge_base_files_kb_id_idx ON public.knowledge_base_files USING btree (knowledge_base_id);
CREATE INDEX knowledge_base_files_user_id_idx ON public.knowledge_base_files USING btree (user_id);
CREATE INDEX knowledge_base_files_workspace_id_idx ON public.knowledge_base_files USING btree (workspace_id);
CREATE UNIQUE INDEX knowledge_bases_client_id_user_id_unique ON public.knowledge_bases USING btree (client_id, user_id);
CREATE INDEX knowledge_bases_user_id_idx ON public.knowledge_bases USING btree (user_id);
CREATE INDEX knowledge_bases_workspace_id_idx ON public.knowledge_bases USING btree (workspace_id);
CREATE INDEX knowledge_bases_workspace_visibility_idx ON public.knowledge_bases USING btree (workspace_id, visibility, user_id);
CREATE UNIQUE INDEX message_client_id_user_unique ON public.messages USING btree (client_id, user_id);
CREATE INDEX messages_agent_id_idx ON public.messages USING btree (agent_id);
CREATE INDEX messages_created_at_idx ON public.messages USING btree (created_at);
CREATE INDEX messages_group_id_idx ON public.messages USING btree (group_id);
CREATE INDEX messages_message_group_id_idx ON public.messages USING btree (message_group_id);
CREATE INDEX messages_parent_id_idx ON public.messages USING btree (parent_id);
CREATE INDEX messages_quota_id_idx ON public.messages USING btree (quota_id);
CREATE INDEX messages_session_id_idx ON public.messages USING btree (session_id);
CREATE INDEX messages_target_id_idx ON public.messages USING btree (target_id) WHERE (target_id IS NOT NULL);
CREATE INDEX messages_thread_id_idx ON public.messages USING btree (thread_id);
CREATE INDEX messages_topic_id_created_at_idx ON public.messages USING btree (topic_id, created_at);
CREATE INDEX messages_topic_id_updated_at_idx ON public.messages USING btree (topic_id, updated_at);
CREATE INDEX messages_usage_cost_idx ON public.messages USING btree ((((usage ->> 'cost'::text))::numeric));
CREATE INDEX messages_usage_total_tokens_idx ON public.messages USING btree ((((usage ->> 'totalTokens'::text))::numeric));
CREATE INDEX messages_user_id_created_at_id_idx ON public.messages USING btree (user_id, created_at, id) WHERE ((role)::text = ANY ((ARRAY['user'::character varying, 'assistant'::character varying])::text[]));
CREATE INDEX messages_user_id_idx ON public.messages USING btree (user_id);
CREATE INDEX messages_user_id_topic_id_idx ON public.messages USING btree (user_id, topic_id);
CREATE INDEX messages_workspace_id_idx ON public.messages USING btree (workspace_id);
CREATE INDEX topics_agent_id_idx ON public.topics USING btree (agent_id);
CREATE UNIQUE INDEX topics_client_id_user_id_unique ON public.topics USING btree (client_id, user_id);
CREATE INDEX topics_created_at_idx ON public.topics USING btree (created_at);
CREATE INDEX topics_extract_status_gin_idx ON public.topics USING gin (((metadata -> 'userMemoryExtractStatus'::text)) jsonb_path_ops);
CREATE INDEX topics_group_id_idx ON public.topics USING btree (group_id);
CREATE INDEX topics_id_user_id_idx ON public.topics USING btree (id, user_id);
CREATE INDEX topics_model_idx ON public.topics USING btree (model);
CREATE INDEX topics_project_id_idx ON public.topics USING btree (project_id) WHERE (project_id IS NOT NULL);
CREATE INDEX topics_project_working_directory_id_idx ON public.topics USING btree (project_working_directory_id) WHERE (project_working_directory_id IS NOT NULL);
CREATE INDEX topics_provider_idx ON public.topics USING btree (provider);
CREATE INDEX topics_sender_id_idx ON public.topics USING btree (sender_id);
CREATE INDEX topics_session_id_idx ON public.topics USING btree (session_id);
CREATE INDEX topics_status_idx ON public.topics USING btree (status);
CREATE INDEX topics_trigger_idx ON public.topics USING btree (trigger);
CREATE INDEX topics_user_id_completed_at_idx ON public.topics USING btree (user_id, completed_at);
CREATE INDEX topics_user_id_idx ON public.topics USING btree (user_id);
CREATE INDEX topics_workspace_id_idx ON public.topics USING btree (workspace_id);
CREATE INDEX user_memories_activities_dossier_id_index ON public.user_memories_activities USING btree (dossier_id) WHERE (dossier_id IS NOT NULL);
CREATE INDEX user_memories_activities_status_index ON public.user_memories_activities USING btree (status);
CREATE INDEX user_memories_activities_type_index ON public.user_memories_activities USING btree (type);
CREATE INDEX user_memories_activities_user_id_index ON public.user_memories_activities USING btree (user_id);
CREATE INDEX user_memories_activities_user_memory_id_index ON public.user_memories_activities USING btree (user_memory_id);
CREATE INDEX user_memories_contexts_type_index ON public.user_memories_contexts USING btree (type);
CREATE INDEX user_memories_contexts_user_id_index ON public.user_memories_contexts USING btree (user_id);
CREATE INDEX user_memories_contexts_user_id_last_evidence_at_index ON public.user_memories_contexts USING btree (user_id, last_evidence_at);
CREATE INDEX user_memories_contexts_user_memory_id_index ON public.user_memories_contexts USING btree (user_memory_id);
CREATE INDEX user_memories_contexts_user_memory_ids_gin_idx ON public.user_memories_contexts USING gin (user_memory_ids);
CREATE INDEX user_memories_experiences_type_index ON public.user_memories_experiences USING btree (type);
CREATE INDEX user_memories_experiences_user_id_index ON public.user_memories_experiences USING btree (user_id);
CREATE INDEX user_memories_experiences_user_memory_id_index ON public.user_memories_experiences USING btree (user_memory_id);
CREATE INDEX user_memories_identities_entity_id_index ON public.user_memories_identities USING btree (entity_id);
CREATE INDEX user_memories_identities_type_index ON public.user_memories_identities USING btree (type);
CREATE INDEX user_memories_identities_user_id_index ON public.user_memories_identities USING btree (user_id);
CREATE INDEX user_memories_identities_user_memory_id_index ON public.user_memories_identities USING btree (user_memory_id);
CREATE INDEX user_memories_preferences_applies_to_entity_id_index ON public.user_memories_preferences USING btree (applies_to_entity_id);
CREATE INDEX user_memories_preferences_holder_entity_id_index ON public.user_memories_preferences USING btree (holder_entity_id);
CREATE INDEX user_memories_preferences_user_id_index ON public.user_memories_preferences USING btree (user_id);
CREATE INDEX user_memories_preferences_user_memory_id_index ON public.user_memories_preferences USING btree (user_memory_id);
CREATE INDEX user_memories_user_id_index ON public.user_memories USING btree (user_id);
CREATE INDEX user_persona_documents_user_id_index ON public.user_memory_persona_documents USING btree (user_id);
CREATE UNIQUE INDEX user_persona_documents_user_id_profile_unique ON public.user_memory_persona_documents USING btree (user_id, profile);

