#!/usr/bin/env bash
#
# Rebuild db/schema.sql from a completely empty PostgreSQL 17 database.
#
#   1. drop + create a throwaway database inside the local PG17 container
#   2. apply packages/database/migrations      (drizzle.__drizzle_migrations)
#   3. apply packages/database/migrations-fork (drizzle.__lobehub_fork_migrations)
#   4. pg_dump --schema-only (public + hardy; drizzle bookkeeping excluded)
#   5. assert record counts/hashes and print a short summary
#
# Requirements: docker with the PG17 container running, python3.
#
# Environment overrides:
#   PG_CONTAINER          default lobe-postgres
#   PG_USER               default postgres
#   PG_DATABASE           default lobe_native_schema (dropped and recreated!)
#   SCHEMA_FILE           default <repo>/db/schema.sql
#   DROP_DATABASE_AFTER   default 0; set to 1 to drop the throwaway DB at the end

set -euo pipefail

ROOT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
PG_CONTAINER=${PG_CONTAINER:-lobe-postgres}
PG_USER=${PG_USER:-postgres}
PG_DATABASE=${PG_DATABASE:-lobe_native_schema}
SCHEMA_FILE=${SCHEMA_FILE:-$ROOT_DIR/db/schema.sql}
DROP_DATABASE_AFTER=${DROP_DATABASE_AFTER:-0}

UPSTREAM_DIR="$ROOT_DIR/packages/database/migrations"
FORK_DIR="$ROOT_DIR/packages/database/migrations-fork"
UPSTREAM_TABLE=__drizzle_migrations
FORK_TABLE=__lobehub_fork_migrations

log() { printf '[export-schema] %s\n' "$*"; }
die() { printf '[export-schema] ERROR: %s\n' "$*" >&2; exit 1; }

[[ $PG_DATABASE =~ ^[a-z_][a-z0-9_]*$ ]] || die "PG_DATABASE must be a simple lowercase identifier: $PG_DATABASE"
command -v docker >/dev/null || die "docker is required"
command -v python3 >/dev/null || die "python3 is required"

running=$(docker inspect -f '{{.State.Running}}' "$PG_CONTAINER" 2>/dev/null || true)
[[ $running == true ]] || die "container $PG_CONTAINER is not running"
pg_version=$(docker exec "$PG_CONTAINER" psql -U "$PG_USER" -d postgres -Atqc 'show server_version_num')
[[ $pg_version == 17* ]] || die "expected PostgreSQL 17, got server_version_num=$pg_version"

psql_admin() {
  docker exec -i "$PG_CONTAINER" psql -X -q -v ON_ERROR_STOP=1 -U "$PG_USER" -d postgres "$@"
}
psql_db() {
  docker exec -i "$PG_CONTAINER" psql -X -q -v ON_ERROR_STOP=1 -U "$PG_USER" -d "$PG_DATABASE" "$@"
}
psql_value() {
  psql_db -At "$@"
}

apply_chain() {
  local label=$1 folder=$2 table=$3
  local expected actual expected_last_when actual_last_when expected_hash actual_hash
  log "applying $label chain ($folder -> drizzle.$table)"
  python3 "$ROOT_DIR/scripts/native-db/drizzle_chain_sql.py" \
    --folder "$folder" --table "$table" | psql_db

  expected=$(python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); print(len(d["entries"]))' "$folder/meta/_journal.json")
  actual=$(psql_value -c "select count(*) from drizzle.\"$table\"")
  expected_last_when=$(python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); print(d["entries"][-1]["when"])' "$folder/meta/_journal.json")
  actual_last_when=$(psql_value -c "select created_at from drizzle.\"$table\" order by created_at desc limit 1")
  expected_hash=$(python3 -c 'import hashlib,json,pathlib,sys; d=json.load(open(sys.argv[1])); p=pathlib.Path(sys.argv[2])/(d["entries"][-1]["tag"]+".sql"); print(hashlib.sha256(p.read_bytes()).hexdigest())' "$folder/meta/_journal.json" "$folder")
  actual_hash=$(psql_value -c "select hash from drizzle.\"$table\" order by created_at desc limit 1")

  [[ $expected == "$actual" ]] || die "$label: expected $expected records, found $actual"
  [[ $expected_last_when == "$actual_last_when" ]] || die "$label: latest created_at mismatch ($actual_last_when != $expected_last_when)"
  [[ $expected_hash == "$actual_hash" ]] || die "$label: latest hash mismatch"
  log "  $actual migrations recorded, latest $(basename "$(python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); print(d["entries"][-1]["tag"])' "$folder/meta/_journal.json")")"
}

log "recreating empty database $PG_DATABASE on $PG_CONTAINER (PostgreSQL $pg_version)"
psql_admin -c "DROP DATABASE IF EXISTS \"$PG_DATABASE\" WITH (FORCE);"
psql_admin -c "CREATE DATABASE \"$PG_DATABASE\" TEMPLATE template0 ENCODING 'UTF8';"

apply_chain upstream "$UPSTREAM_DIR" "$UPSTREAM_TABLE"
apply_chain fork "$FORK_DIR" "$FORK_TABLE"

log "dumping schema (public + hardy) to $SCHEMA_FILE"
mkdir -p "$(dirname "$SCHEMA_FILE")"
tmp=$(mktemp "${TMPDIR:-/tmp}/lobe-native-schema.XXXXXX.sql")
trap 'rm -f "$tmp"' EXIT
# --exclude-schema=drizzle keeps the Drizzle bookkeeping tables out of the snapshot.
# pg_dump >= 17.6 wraps its output in \restrict <random token> / \unrestrict lines;
# the token changes on every run, so drop those two psql meta-commands to keep the
# committed snapshot byte-stable across reruns.
docker exec "$PG_CONTAINER" pg_dump -U "$PG_USER" -d "$PG_DATABASE" \
  --schema-only --no-owner --no-privileges --exclude-schema=drizzle \
  | grep -v -E '^\\(un)?restrict ' > "$tmp"
[[ -s $tmp ]] || die "pg_dump produced an empty file"
if grep -q '^\\' "$tmp"; then
  die "unexpected psql meta-command left in dump: $(grep -n '^\\' "$tmp" | head -3)"
fi
mv "$tmp" "$SCHEMA_FILE"
chmod 644 "$SCHEMA_FILE"
trap - EXIT

log "summary"
psql_db <<'SQL'
SELECT 'tables' AS item,
       format('%s public / %s hardy / %s drizzle',
              count(*) FILTER (WHERE table_schema = 'public'),
              count(*) FILTER (WHERE table_schema = 'hardy'),
              count(*) FILTER (WHERE table_schema = 'drizzle')) AS value
FROM information_schema.tables
WHERE table_type = 'BASE TABLE' AND table_schema IN ('public', 'hardy', 'drizzle')
UNION ALL
SELECT 'extensions', string_agg(extname || ' ' || extversion, ', ' ORDER BY extname)
FROM pg_extension WHERE extname <> 'plpgsql'
UNION ALL
SELECT 'upstream records', count(*)::text FROM drizzle.__drizzle_migrations
UNION ALL
SELECT 'fork records', count(*)::text FROM drizzle.__lobehub_fork_migrations;
SQL
log "wrote $(wc -l < "$SCHEMA_FILE") lines, sha256 $(sha256sum "$SCHEMA_FILE" | cut -d' ' -f1)"

if [[ $DROP_DATABASE_AFTER == 1 ]]; then
  log "dropping $PG_DATABASE"
  psql_admin -c "DROP DATABASE IF EXISTS \"$PG_DATABASE\" WITH (FORCE);"
fi
