-- The personality material scan reads a user's unconsumed conversation forward from a
-- `(created_at, id)` cursor over `user`/`assistant` rows only. Without this index the planner has
-- to filter or sort the user's whole message history on every round and on the cheap
-- "is there anything new" gate in front of it.
--
-- Created without `CONCURRENTLY` because a Drizzle migration runs inside a transaction. On a
-- large deployment, create the same index manually with `CONCURRENTLY` before deploying; this
-- statement then only records the migration.
CREATE INDEX IF NOT EXISTS "messages_user_id_created_at_id_idx"
  ON "public"."messages" USING btree ("user_id", "created_at", "id")
  WHERE "role" IN ('user', 'assistant');
