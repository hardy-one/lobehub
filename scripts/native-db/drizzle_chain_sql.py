#!/usr/bin/env python3
"""Render a Drizzle migration chain as one replayable SQL script.

Mirrors drizzle-orm's PgDialect.migrate():
  * only files listed in <folder>/meta/_journal.json are applied (orphan .sql files
    such as 0065_add_document_fields.sql are ignored, exactly like drizzle does);
  * every statement chunk split on `--> statement-breakpoint` is executed in order;
  * `hash` is sha256(raw file bytes) and `created_at` is the journal entry `when`;
  * all pending migrations and their record rows share one transaction.

Output goes to stdout so it can be piped into psql on a fresh database.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import re
import sys
from pathlib import Path

IDENTIFIER = re.compile(r"^[A-Za-z_][A-Za-z0-9_]*$")


def quote_ident(name: str) -> str:
    if not IDENTIFIER.match(name):
        raise SystemExit(f"invalid SQL identifier: {name!r}")
    return f'"{name}"'


def render(folder: Path, schema: str, table: str) -> str:
    journal_path = folder / "meta" / "_journal.json"
    if not journal_path.is_file():
        raise SystemExit(f"missing journal: {journal_path}")
    journal = json.loads(journal_path.read_text(encoding="utf-8"))
    entries = journal.get("entries", [])
    if not entries:
        raise SystemExit(f"journal has no entries: {journal_path}")

    schema_sql = quote_ident(schema)
    table_sql = quote_ident(table)

    out: list[str] = []
    out.append(f"-- Drizzle chain: {folder.name} -> {schema}.{table}")
    out.append(f"-- journal entries: {len(entries)}")
    out.append(f'CREATE SCHEMA IF NOT EXISTS {schema_sql};')
    out.append(
        f"CREATE TABLE IF NOT EXISTS {schema_sql}.{table_sql} (\n"
        "\tid SERIAL PRIMARY KEY,\n"
        "\thash text NOT NULL,\n"
        "\tcreated_at bigint\n"
        ");"
    )
    out.append("BEGIN;")

    for entry in entries:
        tag = entry["tag"]
        when = int(entry["when"])
        path = folder / f"{tag}.sql"
        if not path.is_file():
            raise SystemExit(f"journal references a missing migration: {path}")
        raw = path.read_bytes()
        digest = hashlib.sha256(raw).hexdigest()
        sql = raw.decode("utf-8")

        out.append(f"-- migration {tag} ({when})")
        for chunk in sql.split("--> statement-breakpoint"):
            chunk = chunk.strip()
            if not chunk:
                continue
            if not chunk.endswith(";"):
                chunk += "\n;"
            out.append(chunk)
        out.append(
            f'INSERT INTO {schema_sql}.{table_sql} ("hash", "created_at") '
            f"VALUES ('{digest}', {when});"
        )

    out.append("COMMIT;")
    out.append("")
    return "\n".join(out)


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--folder", required=True, type=Path, help="migration folder with meta/_journal.json")
    parser.add_argument("--schema", default="drizzle", help="schema holding the Drizzle record table")
    parser.add_argument("--table", required=True, help="Drizzle record table name")
    args = parser.parse_args()

    sys.stdout.write(render(args.folder.resolve(), args.schema, args.table))


if __name__ == "__main__":
    main()
