// @vitest-environment node
import type { UserPersonalityDocument } from '@lobechat/types';
import { and, eq, inArray } from 'drizzle-orm';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';

import { getTestDB } from '../../../core/getTestDB';
import { userPersonalityProfileHistories, userPersonalityProfiles, users } from '../../../schemas';
import type { LobeChatDatabase } from '../../../type';
import {
  UserPersonalityInvalidCursorError,
  UserPersonalityModel,
  UserPersonalityVersionNotFoundError,
} from '../personality';

const userId = 'personality-user';
const otherUserId = 'personality-other-user';

const serverDB: LobeChatDatabase = await getTestDB();

const cleanup = () => serverDB.delete(users).where(inArray(users.id, [userId, otherUserId]));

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

const seedHistory = async (
  profileId: string,
  version: number,
  owner: string,
  options: {
    createdAt?: Date;
    editedBy?: string;
    metadata?: Record<string, unknown>;
    sourceIds?: string[];
  } = {},
) => {
  const [row] = await serverDB
    .insert(userPersonalityProfileHistories)
    .values({
      createdAt: options.createdAt,
      document: documentFixture(`v${version}`),
      editedBy: options.editedBy ?? 'agent',
      ...(options.metadata ? { metadata: options.metadata } : {}),
      nextVersion: version,
      previousVersion: version - 1,
      profileId,
      sourceIds: options.sourceIds ?? [`source-${version}`],
      userId: owner,
    })
    .returning();

  return row;
};

beforeEach(async () => {
  await cleanup();
  await serverDB.insert(users).values([{ id: userId }, { id: otherUserId }]);
});

afterEach(cleanup);

describe('UserPersonalityModel', () => {
  it('returns no profile, history page or detail when the user has none', async () => {
    const model = new UserPersonalityModel(serverDB, userId);

    await expect(model.getProfile()).resolves.toBeUndefined();
    await expect(model.listHistory({})).resolves.toEqual({ items: [] });
    await expect(model.getHistoryDetail('missing-history')).resolves.toBeUndefined();
  });

  it('returns the complete document of the current profile', async () => {
    const document = documentFixture('current personality');
    await serverDB.insert(userPersonalityProfiles).values({
      document,
      metadata: { model: 'test-model', promptVersion: 'v1' },
      userId,
      version: 4,
    });

    const model = new UserPersonalityModel(serverDB, userId);
    const profile = await model.getProfile();

    expect(profile).toMatchObject({
      document,
      metadata: { model: 'test-model', promptVersion: 'v1' },
      state: 'persistent',
      userId,
      version: 4,
    });
    expect(profile?.updatedAt).toBeInstanceOf(Date);
  });

  it('pages history newest first with an opaque cursor', async () => {
    const [profile] = await serverDB
      .insert(userPersonalityProfiles)
      .values({ document: documentFixture('v5'), userId, version: 5 })
      .returning();

    for (let version = 1; version <= 5; version += 1) {
      await seedHistory(profile.id, version, userId, {
        createdAt: new Date(Date.UTC(2026, 0, 1, 0, version)),
      });
    }

    const model = new UserPersonalityModel(serverDB, userId);

    const first = await model.listHistory({ limit: 2 });
    expect(first.items.map((item) => item.nextVersion)).toEqual([5, 4]);
    expect(first.items[0]).toMatchObject({
      document: { mbti: { type: 'INTJ' } },
      editedBy: 'agent',
      sourceIds: ['source-5'],
    });
    expect(first.nextCursor).toBeTruthy();

    const second = await model.listHistory({ limit: 2, cursor: first.nextCursor });
    expect(second.items.map((item) => item.nextVersion)).toEqual([3, 2]);
    expect(second.nextCursor).toBeTruthy();

    const third = await model.listHistory({ limit: 2, cursor: second.nextCursor });
    expect(third.items.map((item) => item.nextVersion)).toEqual([1]);
    expect(third.nextCursor).toBeUndefined();
  });

  it('rejects an invalid history cursor', async () => {
    const model = new UserPersonalityModel(serverDB, userId);

    await expect(model.listHistory({ cursor: 'not-a-cursor' })).rejects.toBeInstanceOf(
      UserPersonalityInvalidCursorError,
    );
  });

  it('returns one history detail with document, diff and provenance', async () => {
    const [profile] = await serverDB
      .insert(userPersonalityProfiles)
      .values({ document: documentFixture('v2'), userId, version: 2 })
      .returning();

    const [history] = await serverDB
      .insert(userPersonalityProfileHistories)
      .values({
        diff: [{ after: true, path: 'mbti.type' }],
        document: documentFixture('v2'),
        editedBy: 'user',
        memoryIds: ['memory-1'],
        metadata: { model: 'test-model' },
        nextVersion: 2,
        previousVersion: 1,
        profileId: profile.id,
        reasoning: 'manual edit',
        sourceIds: ['source-1'],
        userId,
      })
      .returning();

    const model = new UserPersonalityModel(serverDB, userId);
    const detail = await model.getHistoryDetail(history.id);

    expect(detail).toMatchObject({
      diff: [{ after: true, path: 'mbti.type' }],
      document: documentFixture('v2'),
      editedBy: 'user',
      id: history.id,
      memoryIds: ['memory-1'],
      metadata: { model: 'test-model' },
      nextVersion: 2,
      previousVersion: 1,
      reasoning: 'manual edit',
      sourceIds: ['source-1'],
    });
  });

  it('rolls back to the target version as a new version and keeps every history row', async () => {
    const [profile] = await serverDB
      .insert(userPersonalityProfiles)
      .values({ document: documentFixture('v3'), userId, version: 3 })
      .returning();

    const seeded = [];
    for (let version = 1; version <= 3; version += 1) {
      seeded.push(
        await seedHistory(profile.id, version, userId, {
          createdAt: new Date(Date.UTC(2026, 0, 2, 0, version)),
        }),
      );
    }

    const model = new UserPersonalityModel(serverDB, userId);
    await expect(model.rollback(1)).resolves.toEqual({ version: 4 });

    const current = await model.getProfile();
    expect(current?.version).toBe(4);
    expect(current?.document.conclusion).toBe('v1');

    const histories = await serverDB
      .select()
      .from(userPersonalityProfileHistories)
      .where(inArray(userPersonalityProfileHistories.userId, [userId]));

    expect(histories).toHaveLength(4);
    expect(histories.map((row) => row.id)).toEqual(
      expect.arrayContaining(seeded.map((row) => row.id)),
    );

    const rollbackRow = histories.find((row) => row.editedBy === 'rollback');
    expect(rollbackRow).toMatchObject({
      document: documentFixture('v1'),
      nextVersion: 4,
      previousVersion: 3,
      profileId: profile.id,
      reasoning: 'Rollback to version 1',
      sourceIds: ['source-1'],
      userId,
    });
  });

  it('rejects a rollback to a version that does not exist without touching the profile', async () => {
    const [profile] = await serverDB
      .insert(userPersonalityProfiles)
      .values({ document: documentFixture('v2'), userId, version: 2 })
      .returning();
    await seedHistory(profile.id, 2, userId);

    const model = new UserPersonalityModel(serverDB, userId);

    await expect(model.rollback(99)).rejects.toBeInstanceOf(UserPersonalityVersionNotFoundError);

    const current = await model.getProfile();
    expect(current?.version).toBe(2);
    expect(current?.document.conclusion).toBe('v2');

    const histories = await serverDB
      .select()
      .from(userPersonalityProfileHistories)
      .where(inArray(userPersonalityProfileHistories.userId, [userId]));
    expect(histories).toHaveLength(1);
  });

  it('restores the target version metadata along with its document on rollback', async () => {
    const targetMetadata = {
      evidenceLedger: {
        indicatorSetVersion: 'bigfive-1',
        rollup: {},
        version: 1,
        windows: [],
      },
      material: {
        count: 3,
        cursorAt: '2026-01-15T08:00:00.000Z',
        cursorId: 'msg-3',
        lastRunAt: '2026-01-15T09:00:00.000Z',
      },
      promptVersion: 'personality-extraction.v4',
    };
    const currentMetadata = {
      evidenceLedger: {
        indicatorSetVersion: 'bigfive-1',
        rollup: {},
        version: 1,
        windows: [{ windowId: 'w-later' }],
      },
      material: {
        count: 6,
        cursorAt: '2026-01-16T08:00:00.000Z',
        cursorId: 'msg-6',
        lastRunAt: '2026-01-16T09:00:00.000Z',
      },
      promptVersion: 'personality-extraction.v4',
    };

    const [profile] = await serverDB
      .insert(userPersonalityProfiles)
      .values({
        document: documentFixture('v2'),
        metadata: currentMetadata,
        userId,
        version: 2,
      })
      .returning();
    await seedHistory(profile.id, 1, userId, {
      createdAt: new Date(Date.UTC(2026, 0, 2, 0, 1)),
      metadata: targetMetadata,
    });
    await seedHistory(profile.id, 2, userId, {
      createdAt: new Date(Date.UTC(2026, 0, 2, 0, 2)),
      metadata: currentMetadata,
    });

    const model = new UserPersonalityModel(serverDB, userId);
    await expect(model.rollback(1)).resolves.toEqual({ version: 3 });

    const current = await model.getProfile();
    expect(current?.document.conclusion).toBe('v1');
    expect(current?.metadata).toEqual(targetMetadata);

    const rollbackRow = await serverDB.query.userPersonalityProfileHistories.findFirst({
      where: and(
        eq(userPersonalityProfileHistories.userId, userId),
        eq(userPersonalityProfileHistories.editedBy, 'rollback'),
      ),
    });
    expect(rollbackRow?.metadata).toEqual(targetMetadata);
  });

  it('never reads or rolls back another user’s profile', async () => {
    const [otherProfile] = await serverDB
      .insert(userPersonalityProfiles)
      .values({ document: documentFixture('other v5'), userId: otherUserId, version: 5 })
      .returning();
    const otherHistory = await seedHistory(otherProfile.id, 5, otherUserId);

    const [ownProfile] = await serverDB
      .insert(userPersonalityProfiles)
      .values({ document: documentFixture('own v1'), userId, version: 1 })
      .returning();
    await seedHistory(ownProfile.id, 1, userId);

    const model = new UserPersonalityModel(serverDB, userId);

    const profile = await model.getProfile();
    expect(profile?.document.conclusion).toBe('own v1');

    const page = await model.listHistory({});
    expect(page.items).toHaveLength(1);
    expect(page.items[0].sourceIds).toEqual(['source-1']);

    await expect(model.getHistoryDetail(otherHistory.id)).resolves.toBeUndefined();
    await expect(model.rollback(5)).rejects.toBeInstanceOf(UserPersonalityVersionNotFoundError);
  });
  it('deletes the current profile and every history row without touching other users', async () => {
    const [otherProfile] = await serverDB
      .insert(userPersonalityProfiles)
      .values({ document: documentFixture('other v5'), userId: otherUserId, version: 5 })
      .returning();
    await seedHistory(otherProfile.id, 5, otherUserId);

    const [ownProfile] = await serverDB
      .insert(userPersonalityProfiles)
      .values({ document: documentFixture('own v2'), userId, version: 2 })
      .returning();
    await seedHistory(ownProfile.id, 1, userId);
    await seedHistory(ownProfile.id, 2, userId);

    const model = new UserPersonalityModel(serverDB, userId);
    await expect(model.delete()).resolves.toBeUndefined();

    await expect(model.getProfile()).resolves.toBeUndefined();
    await expect(model.listHistory({})).resolves.toEqual({ items: [] });

    const other = new UserPersonalityModel(serverDB, otherUserId);
    expect((await other.getProfile())?.version).toBe(5);
    expect((await other.listHistory({})).items).toHaveLength(1);
  });

  it('runs both deletes in one transaction, histories first, and propagates failures', async () => {
    const calls: string[] = [];
    const fakeDb = {
      transaction: async (fn: (tx: LobeChatDatabase) => Promise<void>) => {
        await fn({
          delete: (table: unknown) => ({
            where: async () => {
              const name = table === userPersonalityProfileHistories ? 'histories' : 'profiles';
              calls.push(name);
              if (name === 'profiles') throw new Error('simulated failure');
            },
          }),
        } as unknown as LobeChatDatabase);
      },
    } as unknown as LobeChatDatabase;

    await expect(new UserPersonalityModel(fakeDb, userId).delete()).rejects.toThrow(
      'simulated failure',
    );
    expect(calls).toEqual(['histories', 'profiles']);
  });
});
