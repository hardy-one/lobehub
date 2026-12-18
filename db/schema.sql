-- Layer 0 placeholder schema for the native backend sqlc pipeline.
-- N-0.4 (database schema baseline) replaces this file with the authoritative
-- snapshot exported from the frozen Drizzle migrations.
CREATE TABLE native_l0_probe (
    id text PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now()
);
