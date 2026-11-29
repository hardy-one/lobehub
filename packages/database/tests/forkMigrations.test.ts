// @vitest-environment node
import { readFile } from 'node:fs/promises';
import path from 'node:path';

import { PGlite } from '@electric-sql/pglite';
import { vector } from '@electric-sql/pglite/vector';
import { drizzle } from 'drizzle-orm/pglite';
import { migrate } from 'drizzle-orm/pglite/migrator';
import { afterAll, describe, expect, it } from 'vitest';

const upstream = path.join(__dirname, '../migrations');
const fork = path.join(__dirname, '../migrations-fork');
const forkConfig = { migrationsFolder: fork, migrationsTable: '__lobehub_fork_migrations' };

const hasTable = async (client: PGlite, name: string) =>
  (await client.query<{ exists: boolean }>('select to_regclass($1) is not null as exists', [name]))
    .rows[0].exists;

describe('isolated fork database migrations', () => {
  const clients: PGlite[] = [];

  const createDatabase = () => {
    const client = new PGlite({ extensions: { vector } });
    clients.push(client);
    return { client, db: drizzle({ client }) };
  };

  afterAll(async () => {
    await Promise.all(clients.map((client) => client.close()));
  });

  it('keeps upstream and fork snapshots in separate migration chains', async () => {
    const latestSnapshot = async (folder: string) => {
      const journal = JSON.parse(await readFile(path.join(folder, 'meta/_journal.json'), 'utf8'));
      const { idx } = journal.entries.at(-1);
      const file = `meta/${String(idx).padStart(4, '0')}_snapshot.json`;
      return JSON.parse(await readFile(path.join(folder, file), 'utf8'));
    };

    const upstreamSnapshot = await latestSnapshot(upstream);
    const forkSnapshot = await latestSnapshot(fork);

    expect(Object.keys(forkSnapshot.tables).sort()).toEqual([
      'hardy.artifact_deployment_revisions',
      'hardy.artifact_deployments',
      'hardy.user_personality_profile_histories',
      'hardy.user_personality_profiles',
    ]);
    expect(Object.keys(forkSnapshot.tables).some((key) => key in upstreamSnapshot.tables)).toBe(
      false,
    );
  });

  it('migrates a new database with independent migration records', async () => {
    const { client, db } = createDatabase();
    await migrate(db, { migrationsFolder: upstream });
    await migrate(db, forkConfig);
    expect(await hasTable(client, 'public.linear_sync_rules')).toBe(true);
    expect(await hasTable(client, 'hardy.artifact_deployments')).toBe(true);
    expect(await hasTable(client, 'public.artifact_deployments')).toBe(false);
    expect(await hasTable(client, 'hardy.user_personality_profiles')).toBe(true);
    expect(await hasTable(client, 'public.user_personality_profiles')).toBe(false);
    expect(await hasTable(client, 'drizzle.__lobehub_fork_migrations')).toBe(true);
    await migrate(db, forkConfig);
    const journal = JSON.parse(await readFile(path.join(fork, 'meta/_journal.json'), 'utf8'));
    const rows = await client.query('select * from drizzle.__lobehub_fork_migrations');
    expect(rows.rows).toHaveLength(journal.entries.length);
  }, 60_000);
});
