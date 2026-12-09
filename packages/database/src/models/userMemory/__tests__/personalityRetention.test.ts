// @vitest-environment node
import type { UserPersonalityDocument } from '@lobechat/types';
import { asc, eq } from 'drizzle-orm';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';

import { getTestDB } from '../../../core/getTestDB';
import { userPersonalityProfileHistories, userPersonalityProfiles, users } from '../../../schemas';
import type { LobeChatDatabase } from '../../../type';
import { HISTORY_MIN_KEEP, HISTORY_PRUNE_BATCH_LIMIT, UserPersonalityModel } from '../personality';

const userId = 'personality-retention-user';

const serverDB: LobeChatDatabase = await getTestDB();

const cleanup = () => serverDB.delete(users).where(eq(users.id, userId));

const NOW = new Date('2026-02-01T00:00:00.000Z');

const documentFixture = (conclusion: string): UserPersonalityDocument => ({
  bigFive: { domains: [], facets: [] },
  conclusion,
  mbti: {
    dimensions: (
      [
        ['EI', 'I'],
        ['SN', 'N'],
        ['TF', 'T'],
        ['JP', 'J'],
      ] as const
    ).map(([dimension, lean]) => ({ clarity: 'clear' as const, dimension, evidence: [], lean })),
    type: 'INTJ',
  },
});

const daysAgo = (days: number, minutes = 0): Date =>
  new Date(NOW.getTime() - days * 24 * 60 * 60 * 1000 - minutes * 60 * 1000);

const seedProfile = async (version: number) => {
  const [profile] = await serverDB
    .insert(userPersonalityProfiles)
    .values({ document: documentFixture(`v${version}`), userId, version })
    .returning();
  return profile;
};

interface SeedOptions {
  createdAt?: Date;
  editedBy?: string;
  metadata?: Record<string, unknown>;
  reasoning?: string;
}

const seedHistory = async (profileId: string, version: number, options: SeedOptions = {}) => {
  const [row] = await serverDB
    .insert(userPersonalityProfileHistories)
    .values({
      createdAt: options.createdAt,
      document: documentFixture(`v${version}`),
      editedBy: options.editedBy ?? 'agent',
      metadata: options.metadata ?? { model: 'test-model', typeSwitch: null },
      nextVersion: version,
      previousVersion: version - 1,
      profileId,
      reasoning: options.reasoning,
      sourceIds: [`source-${version}`],
      userId,
    })
    .returning();
  return row;
};

/** Seed `count` plain versions, all older than the 7-day retention window, newest = highest version. */
const seedAgedVersions = async (profileId: string, count: number) => {
  for (let version = 1; version <= count; version += 1) {
    await seedHistory(profileId, version, { createdAt: daysAgo(10, count - version) });
  }
};

const remainingVersions = async (): Promise<number[]> => {
  const rows = await serverDB
    .select({ nextVersion: userPersonalityProfileHistories.nextVersion })
    .from(userPersonalityProfileHistories)
    .where(eq(userPersonalityProfileHistories.userId, userId))
    .orderBy(asc(userPersonalityProfileHistories.nextVersion));
  return rows.map((row) => row.nextVersion ?? -1);
};

beforeEach(async () => {
  await cleanup();
  await serverDB.insert(users).values([{ id: userId }]);
});

afterEach(cleanup);

describe('UserPersonalityModel.pruneHistories retention policy', () => {
  it('deletes versions older than 7 days that are outside the newest 20 and have no typeSwitch', async () => {
    const profile = await seedProfile(22);
    await seedAgedVersions(profile.id, 22);

    const model = new UserPersonalityModel(serverDB, userId);
    const result = await model.pruneHistories({ now: NOW });

    expect(result).toEqual({ deleted: 2 });
    expect(await remainingVersions()).toEqual(Array.from({ length: 20 }, (_, i) => i + 3));
    // The profile row itself is never touched by pruning.
    expect((await model.getProfile())?.version).toBe(22);
  });

  it('always retains the newest 20 versions, even when all are older than 7 days', async () => {
    const profile = await seedProfile(20);
    await seedAgedVersions(profile.id, HISTORY_MIN_KEEP);

    const model = new UserPersonalityModel(serverDB, userId);

    await expect(model.pruneHistories({ now: NOW })).resolves.toEqual({ deleted: 0 });
    expect(await remainingVersions()).toHaveLength(HISTORY_MIN_KEEP);
  });

  it('permanently retains a version whose metadata.typeSwitch is non-empty', async () => {
    const profile = await seedProfile(22);
    await seedAgedVersions(profile.id, 22);
    const rows = await serverDB
      .select()
      .from(userPersonalityProfileHistories)
      .where(eq(userPersonalityProfileHistories.userId, userId));
    const v1 = rows.find((row) => row.nextVersion === 1);
    if (!v1) throw new Error('seeded v1 missing');
    await serverDB
      .update(userPersonalityProfileHistories)
      .set({
        metadata: {
          model: 'test-model',
          typeSwitch: { dimension: 'TF', from: 'T', to: 'F' },
        },
      })
      .where(eq(userPersonalityProfileHistories.id, v1.id));

    const model = new UserPersonalityModel(serverDB, userId);
    const result = await model.pruneHistories({ now: NOW });

    // Only v2 is a candidate; v1 survives despite being oldest and >7 days.
    expect(result).toEqual({ deleted: 1 });
    const remaining = await remainingVersions();
    expect(remaining).toContain(1);
    expect(remaining).not.toContain(2);
  });

  it('retains both a rollback row and the version it rolls back to', async () => {
    const profile = await seedProfile(30);
    // Newest 20 plain versions (10..29), then — beyond the keep window —
    // the rollback target (v5), a plain version (v4), the rollback row
    // itself (v30, oldest of all), and another plain version (v1).
    for (let version = 10; version <= 29; version += 1) {
      await seedHistory(profile.id, version, { createdAt: daysAgo(10, 29 - version) });
    }
    await seedHistory(profile.id, 5, { createdAt: daysAgo(10, 21) });
    await seedHistory(profile.id, 4, { createdAt: daysAgo(10, 22) });
    await seedHistory(profile.id, 30, {
      createdAt: daysAgo(10, 23),
      editedBy: 'rollback',
      reasoning: 'Rollback to version 5',
    });
    await seedHistory(profile.id, 1, { createdAt: daysAgo(10, 24) });

    const model = new UserPersonalityModel(serverDB, userId);
    const result = await model.pruneHistories({ now: NOW });

    expect(result).toEqual({ deleted: 2 });
    const remaining = await remainingVersions();
    expect(remaining).toContain(30);
    expect(remaining).toContain(5);
    expect(remaining).not.toContain(4);
    expect(remaining).not.toContain(1);
  });

  it('is idempotent: a second run deletes nothing', async () => {
    const profile = await seedProfile(22);
    await seedAgedVersions(profile.id, 22);

    const model = new UserPersonalityModel(serverDB, userId);
    await expect(model.pruneHistories({ now: NOW })).resolves.toEqual({ deleted: 2 });
    await expect(model.pruneHistories({ now: NOW })).resolves.toEqual({ deleted: 0 });
    expect(await remainingVersions()).toHaveLength(20);
  });

  it('deletes at most HISTORY_PRUNE_BATCH_LIMIT rows in a single run', async () => {
    const profile = await seedProfile(125);
    const total = HISTORY_MIN_KEEP + HISTORY_PRUNE_BATCH_LIMIT + 5;
    await serverDB.insert(userPersonalityProfileHistories).values(
      Array.from({ length: total }, (_, i) => ({
        createdAt: daysAgo(10, total - 1 - i),
        document: documentFixture(`v${i + 1}`),
        editedBy: 'agent',
        metadata: { model: 'test-model', typeSwitch: null },
        nextVersion: i + 1,
        previousVersion: i,
        profileId: profile.id,
        sourceIds: [`source-${i + 1}`],
        userId,
      })),
    );

    const model = new UserPersonalityModel(serverDB, userId);
    const result = await model.pruneHistories({ now: NOW });

    expect(result.deleted).toBe(HISTORY_PRUNE_BATCH_LIMIT);
    expect(result.deleted).toBeLessThanOrEqual(HISTORY_PRUNE_BATCH_LIMIT);
    expect(await remainingVersions()).toHaveLength(total - HISTORY_PRUNE_BATCH_LIMIT);
  });
});
