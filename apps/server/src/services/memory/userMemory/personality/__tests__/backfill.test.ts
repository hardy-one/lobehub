// @vitest-environment node
import type * as MemoryUserMemoryModule from '@lobechat/memory-user-memory';
import {
  emptyPersonalityEvidenceLedger,
  type MemoryExtractionRuntimeOptions,
} from '@lobechat/memory-user-memory';
import type { PersonalityEvidenceLedger } from '@lobechat/types';
import { eq } from 'drizzle-orm';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { getTestDB } from '@/database/core/getTestDB';
import {
  messages,
  topics,
  userPersonalityProfileHistories,
  userPersonalityProfiles,
  users,
} from '@/database/schemas';
import type { LobeChatDatabase } from '@/database/type';

import {
  collectPersonalityBackfillMaterial,
  collectPersonalityExtractionMaterial,
  hasUnprocessedPersonalityMessages,
} from '../retrieval';
import type { PersonalityExtractionOutcome } from '../service';
import { UserPersonalityExtractionService } from '../service';
import {
  document,
  documentWithFacetScore,
  ledgerWithWindow,
  outcomeOf,
} from './fixtures/personalityRound';

const configService = await import('@/server/globalConfig/parseMemoryExtractionConfig');

const setupUser = async (userId: string) => {
  const db = await getTestDB();
  await db.delete(users).where(eq(users.id, userId));
  await db.insert(users).values({ id: userId });
  return db;
};

const runtimeForTest = async (): Promise<{
  conclusionModel: string;
  model: string;
  runtimes: MemoryExtractionRuntimeOptions;
}> => ({
  conclusionModel: 'test-conclusion-model',
  model: 'test-model',
  runtimes: { layerExtractor: {} as never },
});

let extractorHandler: (
  options?: Record<string, unknown>,
) => Promise<PersonalityExtractionOutcome> = async () => outcomeOf();
let indicatorCalls = 0;
let lastIndicatorMaterial: Record<string, unknown> | undefined;
type IndicatorOutcome = {
  data: {
    ledger: PersonalityEvidenceLedger;
    summary: { failed: unknown[]; status: string; succeeded: number; total: number };
  };
  ok: boolean;
  reason?: string;
};

let indicatorHandler: (options: Record<string, unknown>) => Promise<IndicatorOutcome>;

const appendWindow = (
  previousLedger: null | undefined | PersonalityEvidenceLedger,
  material: Record<string, unknown>,
): PersonalityEvidenceLedger => {
  const base = previousLedger ?? emptyPersonalityEvidenceLedger();
  const messageIds = (material.messageIds as string[]) ?? [];
  const window = {
    ...ledgerWithWindow().windows[0],
    firstMessageId: messageIds[0] ?? 'msg-1',
    lastMessageId: messageIds.at(-1) ?? 'msg-1',
    messageIds,
  };

  return { ...base, windows: [...(base.windows ?? []), window] };
};

vi.mock('@/memory-user-memory/extractors/personality', async (importOriginal) => {
  const original = await importOriginal<typeof MemoryUserMemoryModule>();

  return {
    ...original,
    PersonalityExtractor: class {
      async extract(options?: Record<string, unknown>) {
        return extractorHandler(options);
      }

      async extractIndicators(options: Record<string, unknown>) {
        indicatorCalls += 1;
        lastIndicatorMaterial = options.material as Record<string, unknown>;
        return indicatorHandler(options);
      }
    },
  };
});

describe('reverse-history personality backfill', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    indicatorCalls = 0;
    lastIndicatorMaterial = undefined;
    extractorHandler = async () => outcomeOf();
    indicatorHandler = async (options) => {
      const material = options.material as Record<string, unknown>;
      const previousLedger = options.previousLedger as null | undefined | PersonalityEvidenceLedger;

      return {
        data: {
          ledger: appendWindow(previousLedger, material),
          summary: { failed: [], status: 'complete', succeeded: 1, total: 1 },
        },
        ok: true,
      };
    };
  });

  const insertMessage = async (
    db: LobeChatDatabase,
    userId: string,
    params: {
      content?: string;
      createdAt: Date;
      id: string;
      role?: 'assistant' | 'user';
      topicId: string;
    },
  ) => {
    await db
      .insert(topics)
      .values({ id: params.topicId, title: 'history', userId })
      .onConflictDoNothing();
    await db.insert(messages).values({
      content: params.content ?? `message ${params.id}`,
      createdAt: params.createdAt,
      id: params.id,
      role: params.role ?? 'user',
      topicId: params.topicId,
      userId,
    });
  };

  const insertConversation = async (
    db: LobeChatDatabase,
    userId: string,
    params: { count: number; idPrefix: string; startAt: Date; topicId: string },
  ) => {
    const rows = Array.from({ length: params.count }, (_, index) => ({
      content: `第 ${index + 1} 条：我习惯先把边界写清楚再推进。`,
      createdAt: new Date(params.startAt.getTime() + index * 1000),
      id: `${params.idPrefix}-${String(index).padStart(3, '0')}`,
      role: 'user' as const,
      topicId: params.topicId,
      userId,
    }));
    for (const row of rows) await insertMessage(db, userId, row);
    return rows;
  };

  const configMock = () => {
    vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
      agentLayerExtractor: { provider: 'test-provider' },
      featureFlags: { enableBenchmarkLoCoMo: false },
    } as any);
  };

  const readProfile = async (db: LobeChatDatabase, userId: string) =>
    db.query.userPersonalityProfiles.findFirst({
      where: eq(userPersonalityProfiles.userId, userId),
    });

  /** An old v3 profile whose forward cursor already consumed the whole conversation. */
  const storeOldProfile = async (
    db: LobeChatDatabase,
    userId: string,
    params: { cursorAt: string; cursorId: string },
  ) => {
    await db.insert(userPersonalityProfiles).values({
      document,
      metadata: {
        material: {
          count: 1,
          cursorAt: params.cursorAt,
          cursorId: params.cursorId,
          lastRunAt: params.cursorAt,
        },
      },
      userId,
      version: 3,
    });
  };

  it('seeds the reverse cursor at the forward cursor and reads only older history', async () => {
    const userId = 'backfill-seed-user';
    const db = await setupUser(userId);
    const rows = await insertConversation(db, userId, {
      count: 5,
      idPrefix: 'bs',
      startAt: new Date('2026-01-15T08:00:00.000Z'),
      topicId: 'backfill-seed-topic',
    });
    const newest = rows[4];
    await storeOldProfile(db, userId, {
      cursorAt: newest.createdAt.toISOString(),
      cursorId: newest.id,
    });

    // The forward cursor already covers every message, but the old profile still has history the
    // v4 ledger has never judged, so the cheap gate reports work.
    await expect(hasUnprocessedPersonalityMessages(db, userId)).resolves.toBe(true);
    await expect(collectPersonalityExtractionMaterial(db, userId)).resolves.toBeNull();

    const round = await collectPersonalityBackfillMaterial(db, userId);
    expect(round?.input.messageIds).toEqual(rows.slice(0, 4).map((row) => row.id));
    expect(round?.cursor).toEqual({
      cursorAt: rows[0].createdAt.toISOString(),
      cursorId: rows[0].id,
      exhausted: true,
    });
  });

  it('walks backwards one bounded batch per round and stops when exhausted', async () => {
    const userId = 'backfill-pages-user';
    const db = await setupUser(userId);
    const rows = await insertConversation(db, userId, {
      count: 202,
      idPrefix: 'bp',
      startAt: new Date('2026-01-01T00:00:00.000Z'),
      topicId: 'backfill-pages-topic',
    });
    const newest = rows.at(-1)!;
    await storeOldProfile(db, userId, {
      cursorAt: newest.createdAt.toISOString(),
      cursorId: newest.id,
    });

    const first = await collectPersonalityBackfillMaterial(db, userId);
    // 201 messages are older than the forward cursor; the first batch takes the newest 200 of them.
    expect(first?.input.messageIds).toEqual(rows.slice(1, 201).map((row) => row.id));
    expect(first?.cursor).toEqual({
      cursorAt: rows[1].createdAt.toISOString(),
      cursorId: rows[1].id,
      exhausted: false,
    });

    // Persist the advanced reverse cursor; the next round continues strictly older.
    await db
      .update(userPersonalityProfiles)
      .set({
        metadata: {
          material: {
            count: 1,
            cursorAt: newest.createdAt.toISOString(),
            cursorId: newest.id,
            lastRunAt: newest.createdAt.toISOString(),
          },
          backfillCursor: first!.cursor,
        },
      })
      .where(eq(userPersonalityProfiles.userId, userId));

    const second = await collectPersonalityBackfillMaterial(db, userId);
    expect(second?.input.messageIds).toEqual([rows[0].id]);
    expect(second?.cursor).toEqual({
      cursorAt: rows[0].createdAt.toISOString(),
      cursorId: rows[0].id,
      exhausted: true,
    });

    await db
      .update(userPersonalityProfiles)
      .set({
        metadata: {
          material: {
            count: 1,
            cursorAt: newest.createdAt.toISOString(),
            cursorId: newest.id,
            lastRunAt: newest.createdAt.toISOString(),
          },
          backfillCursor: second!.cursor,
        },
      })
      .where(eq(userPersonalityProfiles.userId, userId));

    await expect(collectPersonalityBackfillMaterial(db, userId)).resolves.toBeNull();
    await expect(hasUnprocessedPersonalityMessages(db, userId)).resolves.toBe(false);
  });

  it('gives an old profile historical evidence on its first backfill round without a new revision', async () => {
    configMock();
    const userId = 'backfill-old-profile-user';
    const db = await setupUser(userId);
    const rows = await insertConversation(db, userId, {
      count: 5,
      idPrefix: 'bo',
      startAt: new Date('2026-01-15T08:00:00.000Z'),
      topicId: 'backfill-old-profile-topic',
    });
    const newest = rows[4];
    await storeOldProfile(db, userId, {
      cursorAt: newest.createdAt.toISOString(),
      cursorId: newest.id,
    });

    const round = await collectPersonalityBackfillMaterial(db, userId);
    const service = new UserPersonalityExtractionService(db, runtimeForTest);
    await expect(service.extract(userId, null, round)).resolves.toEqual({
      reason: 'backfill_progress',
      status: 'skipped',
    });

    expect(indicatorCalls).toBe(1);
    expect(lastIndicatorMaterial?.messageIds).toEqual(rows.slice(0, 4).map((row) => row.id));

    const profile = await readProfile(db, userId);
    // The v4 evidence is now in the ledger, while the revision, document and forward cursor stay
    // untouched: historical evidence does not fabricate a new revision.
    expect(
      (profile?.metadata?.evidenceLedger as PersonalityEvidenceLedger | undefined)?.windows,
    ).toHaveLength(1);
    expect(profile?.metadata?.backfillCursor).toEqual(round?.cursor);
    expect(profile?.metadata?.material).toMatchObject({ cursorId: newest.id });
    expect(profile?.version).toBe(3);
    expect(profile?.document?.conclusion).toBe(document.conclusion);
    expect(
      await db.query.userPersonalityProfileHistories.findMany({
        where: eq(userPersonalityProfileHistories.userId, userId),
      }),
    ).toHaveLength(0);
  });

  it('keeps forward and reverse cursors independent across rounds', async () => {
    configMock();
    const userId = 'backfill-independent-user';
    const db = await setupUser(userId);
    const rows = await insertConversation(db, userId, {
      count: 5,
      idPrefix: 'bi',
      startAt: new Date('2026-01-15T08:00:00.000Z'),
      topicId: 'backfill-independent-topic',
    });
    const newest = rows[4];
    await storeOldProfile(db, userId, {
      cursorAt: newest.createdAt.toISOString(),
      cursorId: newest.id,
    });

    // New forward messages arrive; the forward round runs without a backfill batch. The reverse
    // cursor is seeded at the pre-round forward position instead of following the new cursor.
    const newRows = await insertConversation(db, userId, {
      count: 3,
      idPrefix: 'bi-new',
      startAt: new Date('2026-01-16T08:00:00.000Z'),
      topicId: 'backfill-independent-topic',
    });
    extractorHandler = async () => outcomeOf({ document: documentWithFacetScore(64) });
    const forward = await collectPersonalityExtractionMaterial(db, userId);
    expect(forward?.messageIds).toEqual(newRows.map((row) => row.id));

    const service = new UserPersonalityExtractionService(db, runtimeForTest);
    await expect(service.extract(userId, forward, null)).resolves.toMatchObject({
      status: 'persisted',
      version: 4,
    });

    const afterForward = await readProfile(db, userId);
    expect(afterForward?.metadata?.material).toMatchObject({
      cursorId: newRows.at(-1)!.id,
    });
    expect(afterForward?.metadata?.backfillCursor).toEqual({
      cursorAt: newest.createdAt.toISOString(),
      cursorId: newest.id,
      exhausted: false,
    });

    // A later backfill round walks the older history while the forward cursor stays on the newest
    // message.
    const round = await collectPersonalityBackfillMaterial(db, userId);
    await expect(service.extract(userId, null, round)).resolves.toEqual({
      reason: 'backfill_progress',
      status: 'skipped',
    });

    const afterBackfill = await readProfile(db, userId);
    expect(afterBackfill?.metadata?.material).toMatchObject({
      cursorId: newRows.at(-1)!.id,
    });
    expect(afterBackfill?.metadata?.backfillCursor).toEqual({
      cursorAt: rows[0].createdAt.toISOString(),
      cursorId: rows[0].id,
      exhausted: true,
    });
    expect(
      (afterBackfill?.metadata?.evidenceLedger as PersonalityEvidenceLedger | undefined)?.windows
        .length,
    ).toBeGreaterThanOrEqual(1);
  });

  it('appends the reverse batch to the same ledger as a forward round', async () => {
    configMock();
    const userId = 'backfill-combined-user';
    const db = await setupUser(userId);
    const rows = await insertConversation(db, userId, {
      count: 5,
      idPrefix: 'bc',
      startAt: new Date('2026-01-15T08:00:00.000Z'),
      topicId: 'backfill-combined-topic',
    });
    const newest = rows[4];
    await storeOldProfile(db, userId, {
      cursorAt: newest.createdAt.toISOString(),
      cursorId: newest.id,
    });

    const newRows = await insertConversation(db, userId, {
      count: 3,
      idPrefix: 'bc-new',
      startAt: new Date('2026-01-16T08:00:00.000Z'),
      topicId: 'backfill-combined-topic',
    });

    // The forward judge records one window too.
    extractorHandler = async () =>
      outcomeOf({ ledger: ledgerWithWindow('2026-01-16T08:00:00.000Z') });

    const forward = await collectPersonalityExtractionMaterial(db, userId);
    const round = await collectPersonalityBackfillMaterial(db, userId);
    const service = new UserPersonalityExtractionService(db, runtimeForTest);
    await expect(service.extract(userId, forward, round)).resolves.toMatchObject({
      status: 'persisted',
      version: 4,
    });

    const profile = await readProfile(db, userId);
    const ledger = profile?.metadata?.evidenceLedger as PersonalityEvidenceLedger;
    expect(ledger.windows).toHaveLength(2);
    expect(profile?.metadata?.material).toMatchObject({
      cursorId: newRows.at(-1)!.id,
    });
    expect(profile?.metadata?.backfillCursor).toEqual(round?.cursor);
  });
});
