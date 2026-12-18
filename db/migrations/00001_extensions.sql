-- 00001_extensions.sql
-- LobeHub native baseline, part 1 of 2: server extensions.
--
-- vector (pgvector) is REQUIRED: the schema has vector columns and HNSW indexes.
-- pg_search (ParadeDB BM25) is OPTIONAL per spec §5.3 and the N-0.4 baseline
-- (§8 item 8): the original Drizzle chain installs it only when the server offers
-- it and guards every BM25 index behind a pg_extension check (migrations
-- 0090 / 0093 / 0205). This file keeps the same behaviour: install pg_search when
-- available, otherwise continue without BM25 indexes.
--
-- Source: db/schema.sql (sha256 9b01a406630a12455fce08a987da3f0f6575c9a8a9945fbfeeafb7cebe78a9a8).

-- +goose Up

CREATE SCHEMA IF NOT EXISTS paradedb;

CREATE EXTENSION IF NOT EXISTS vector WITH SCHEMA public;

COMMENT ON EXTENSION vector IS 'vector data type and ivfflat and hnsw access methods';

-- +goose StatementBegin
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_search')
     AND EXISTS (SELECT 1 FROM pg_available_extensions WHERE name = 'pg_search') THEN
    BEGIN
      CREATE EXTENSION IF NOT EXISTS pg_search WITH SCHEMA paradedb;
    EXCEPTION
      WHEN insufficient_privilege OR feature_not_supported THEN
        RAISE NOTICE 'pg_search is listed as available but could not be installed (%), continuing without BM25 indexes', SQLERRM;
    END;
  END IF;
  IF EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_search') THEN
    EXECUTE $c$COMMENT ON EXTENSION pg_search IS 'pg_search: One Postgres for your application data, full-text search, vector retrieval, and aggregations'$c$;
  END IF;
END $$;
-- +goose StatementEnd

