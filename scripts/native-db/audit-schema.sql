-- Read-only audit for the database built by scripts/native-db/export-schema.sh.
--
-- Usage:
--   docker exec -i lobe-postgres psql -X -v ON_ERROR_STOP=1 -U postgres \
--     -d lobe_native_schema < scripts/native-db/audit-schema.sql
--
-- The TRASH_AWARE list below mirrors packages/database/src/utils/workspace.ts
-- (TRASH_AWARE_TABLES). Keep them in sync when the baseline changes.

\pset footer off
\echo '== tables by schema'
select table_schema, count(*) as tables
from information_schema.tables
where table_type = 'BASE TABLE' and table_schema in ('public', 'hardy', 'drizzle', 'paradedb')
group by 1 order by 1;

\echo '== extensions'
select e.extname, e.extversion, n.nspname as schema
from pg_extension e join pg_namespace n on n.oid = e.extnamespace
where e.extname <> 'plpgsql' order by 1;

\echo '== object counts (public + hardy)'
select
  (select count(*) from pg_indexes where schemaname in ('public', 'hardy')) as indexes,
  (select count(*) from pg_constraint c join pg_namespace n on n.oid = c.connamespace
     where n.nspname in ('public', 'hardy') and c.contype = 'p') as primary_keys,
  (select count(*) from pg_constraint c join pg_namespace n on n.oid = c.connamespace
     where n.nspname in ('public', 'hardy') and c.contype = 'f') as foreign_keys,
  (select count(*) from pg_constraint c join pg_namespace n on n.oid = c.connamespace
     where n.nspname in ('public', 'hardy') and c.contype = 'u') as unique_constraints,
  (select count(*) from pg_constraint c join pg_namespace n on n.oid = c.connamespace
     where n.nspname in ('public', 'hardy') and c.contype = 'c') as check_constraints,
  (select count(*) from pg_type t join pg_namespace n on n.oid = t.typnamespace
     where t.typtype = 'e' and n.nspname in ('public', 'hardy')) as enums;

\echo '== index access methods (public + hardy)'
select am.amname, count(*) as indexes
from pg_index i
join pg_class ic on ic.oid = i.indexrelid
join pg_am am on am.oid = ic.relam
join pg_namespace n on n.oid = ic.relnamespace
where n.nspname in ('public', 'hardy')
group by 1 order by 2 desc;

\echo '== TRASH_AWARE_TABLES: is_deleted must be nullable boolean, default NULL, with deleted_at timestamptz'
create temporary view trash_aware(name) as
values ('agent_cron_jobs'), ('agent_skills'), ('agents'), ('channel_threads'), ('channels'),
       ('chat_groups'), ('dashboards'), ('documents'), ('files'), ('generation_batches'),
       ('generation_topics'), ('generations'), ('goals'), ('knowledge_bases'), ('messages'),
       ('metrics'), ('projects'), ('session_groups'), ('tasks'), ('threads'), ('topics'),
       ('user_memories'), ('widgets'), ('works');

with observed as (
  select t.name,
         ci.data_type as is_deleted_type,
         ci.is_nullable as is_deleted_nullable,
         ci.column_default as is_deleted_default,
         cd.data_type as deleted_at_type
  from trash_aware t
  left join information_schema.columns ci
    on ci.table_schema = 'public' and ci.table_name = t.name and ci.column_name = 'is_deleted'
  left join information_schema.columns cd
    on cd.table_schema = 'public' and cd.table_name = t.name and cd.column_name = 'deleted_at'
),
checked as (
  select name,
         is_deleted_type = 'boolean'
         and is_deleted_nullable = 'YES'
         and is_deleted_default is null
         and deleted_at_type = 'timestamp with time zone' as compliant
  from observed
)
select count(*) as expected,
       count(*) filter (where compliant) as compliant,
       coalesce(string_agg(name, ', ') filter (where not compliant), '') as non_compliant
from checked;

\echo '== is_deleted columns outside TRASH_AWARE_TABLES (expect 0)'
select count(*) as is_deleted_outside_trash_aware
from information_schema.columns c
where c.table_schema in ('public', 'hardy') and c.column_name = 'is_deleted'
  and not (c.table_schema = 'public' and c.table_name in (select name from trash_aware));

\echo '== deleted_at tombstone tables: must have deleted_at timestamptz and no is_deleted'
select t.name,
       (c.data_type = 'timestamp with time zone' and c.is_nullable = 'YES') as deleted_at_ok,
       not exists (
         select 1 from information_schema.columns x
         where x.table_schema = 'public' and x.table_name = t.name and x.column_name = 'is_deleted'
       ) as no_is_deleted
from (values ('agent_documents'), ('topic_comments'), ('workspace_members')) t(name)
left join information_schema.columns c
  on c.table_schema = 'public' and c.table_name = t.name and c.column_name = 'deleted_at'
order by 1;

\echo '== datetime column types (public + hardy)'
select data_type, count(*)
from information_schema.columns
where table_schema in ('public', 'hardy') and data_type like 'timestamp%'
group by 1 order by 1;

\echo '== datetime columns that are NOT timestamptz'
select table_schema || '.' || table_name as tbl, column_name
from information_schema.columns
where table_schema in ('public', 'hardy') and data_type = 'timestamp without time zone'
order by 1, 2;

\echo '== numeric columns by precision/scale (public + hardy)'
select coalesce(numeric_precision::text, '-') as precision,
       coalesce(numeric_scale::text, '-') as scale,
       count(*)
from information_schema.columns
where table_schema in ('public', 'hardy') and data_type = 'numeric'
group by 1, 2 order by 1, 2;

\echo '== numeric columns that are not numeric(20,6)'
select table_schema || '.' || table_name as tbl, column_name,
       coalesce(numeric_precision::text, '-') as precision,
       coalesce(numeric_scale::text, '-') as scale
from information_schema.columns
where table_schema in ('public', 'hardy') and data_type = 'numeric'
  and (numeric_precision, numeric_scale) is distinct from (20, 6)
order by 1, 2;

\echo '== id column types (public + hardy)'
select data_type, coalesce(character_maximum_length::text, '-') as max_length,
       coalesce(column_default, '-') as default_expr, count(*) as tables
from information_schema.columns
where table_schema in ('public', 'hardy') and column_name = 'id'
group by 1, 2, 3 order by 4 desc;

\echo '== tables without an id column'
select count(*) as tables_without_id,
       count(*) filter (where pk_columns = 1) as single_column_pk
from (
  select t.table_schema, t.table_name,
         (select array_length(c.conkey, 1) from pg_constraint c
          join pg_class r on r.oid = c.conrelid join pg_namespace ns on ns.oid = r.relnamespace
          where c.contype = 'p' and ns.nspname = t.table_schema and r.relname = t.table_name) as pk_columns
  from information_schema.tables t
  where t.table_type = 'BASE TABLE' and t.table_schema in ('public', 'hardy')
    and not exists (select 1 from information_schema.columns c
                    where c.table_schema = t.table_schema and c.table_name = t.table_name
                      and c.column_name = 'id')
) s;

\echo '== drizzle bookkeeping tables (excluded from db/schema.sql, counted in the live DB)'
select table_schema || '.' || table_name as tbl,
       string_agg(column_name || ' ' || data_type, ', ' order by ordinal_position) as columns
from information_schema.columns
where table_schema = 'drizzle'
group by 1 order by 1;
select 'drizzle.__drizzle_migrations' as tbl, count(*) as records from drizzle.__drizzle_migrations
union all
select 'drizzle.__lobehub_fork_migrations', count(*) from drizzle.__lobehub_fork_migrations;
