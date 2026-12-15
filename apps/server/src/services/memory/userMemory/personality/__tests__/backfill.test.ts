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

import { countTokens } from '../../extract/embeddings';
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
let extractCalls = 0;
let lastExtractorOptions: Record<string, unknown> | undefined;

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
      async extract(options: Record<string, unknown>) {
        extractCalls += 1;
        lastExtractorOptions = options;
        return extractorHandler(options);
      }
    },
  };
});

describe('reverse-history personality backfill', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    extractCalls = 0;
    lastExtractorOptions = undefined;
    extractorHandler = async (options) => {
      const material = options?.material as Record<string, unknown>;
      const previousLedger = options?.previousLedger as
        null | undefined | PersonalityEvidenceLedger;

      return outcomeOf({ ledger: appendWindow(previousLedger, material) });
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

  it('persists a full revision from a backfill-only round with historical evidence in the conclusion', async () => {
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

    const historicalConclusion = '结论基于历史会话中的证据重新生成。';
    extractorHandler = async (options) => {
      const material = options?.material as Record<string, unknown>;
      const previousLedger = options?.previousLedger as
        null | undefined | PersonalityEvidenceLedger;

      return outcomeOf({
        document: { ...document, conclusion: historicalConclusion },
        ledger: appendWindow(previousLedger, material),
      });
    };

    const round = await collectPersonalityBackfillMaterial(db, userId);
    const service = new UserPersonalityExtractionService(db, runtimeForTest);
    await expect(service.extract(userId, null, round)).resolves.toMatchObject({
      previousVersion: 3,
      status: 'persisted',
      version: 4,
    });

    expect(extractCalls).toBe(1);
    expect((lastExtractorOptions?.material as { messageIds: string[] }).messageIds).toEqual(
      rows.slice(0, 4).map((row) => row.id),
    );
    // The full round receives the old revision as its baseline, not a metadata-only special case.
    expect(lastExtractorOptions?.previousProfile).toMatchObject({
      conclusion: document.conclusion,
      mbti: { type: document.mbti.type },
    });

    const profile = await readProfile(db, userId);
    expect(
      (profile?.metadata?.evidenceLedger as PersonalityEvidenceLedger | undefined)?.windows,
    ).toHaveLength(1);
    expect(profile?.metadata?.backfillCursor).toEqual(round?.cursor);
    // The forward cursor is untouched by a reverse-only round.
    expect(profile?.metadata?.material).toEqual({
      count: 1,
      cursorAt: newest.createdAt.toISOString(),
      cursorId: newest.id,
      lastRunAt: newest.createdAt.toISOString(),
    });
    expect(profile?.version).toBe(4);
    expect(profile?.document?.conclusion).toBe(historicalConclusion);
    expect(
      await db.query.userPersonalityProfileHistories.findMany({
        where: eq(userPersonalityProfileHistories.userId, userId),
      }),
    ).toHaveLength(1);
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

    // A later backfill round walks the older history and persists its own revision while the
    // forward cursor stays on the newest message.
    extractorHandler = async (options) => {
      const material = options?.material as Record<string, unknown>;
      const previousLedger = options?.previousLedger as
        null | undefined | PersonalityEvidenceLedger;
      return outcomeOf({ ledger: appendWindow(previousLedger, material) });
    };
    const round = await collectPersonalityBackfillMaterial(db, userId);
    await expect(service.extract(userId, null, round)).resolves.toMatchObject({
      previousVersion: 4,
      status: 'persisted',
      version: 5,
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

  it('judges a combined forward and reverse round as one material and advances both cursors', async () => {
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

    const forward = await collectPersonalityExtractionMaterial(db, userId);
    const round = await collectPersonalityBackfillMaterial(db, userId);
    const service = new UserPersonalityExtractionService(db, runtimeForTest);
    await expect(service.extract(userId, forward, round)).resolves.toMatchObject({
      status: 'persisted',
      version: 4,
    });

    // One extraction judges the chronological union of the older batch and the forward material.
    expect(extractCalls).toBe(1);
    const combinedMaterial = lastExtractorOptions?.material as { messageIds: string[] };
    expect(combinedMaterial.messageIds).toEqual([
      ...rows.slice(0, 4).map((row) => row.id),
      ...newRows.map((row) => row.id),
    ]);

    const profile = await readProfile(db, userId);
    const ledger = profile?.metadata?.evidenceLedger as PersonalityEvidenceLedger;
    expect(ledger.windows).toHaveLength(1);
    expect(ledger.windows[0].messageIds).toEqual(combinedMaterial.messageIds);
    expect(profile?.metadata?.material).toMatchObject({
      cursorId: newRows.at(-1)!.id,
    });
    expect(profile?.metadata?.backfillCursor).toEqual(round?.cursor);
  });

  it('trims a reverse batch with the same token budget and truncates an oversized newest historical message', async () => {
    const userId = 'backfill-token-budget-user';
    const db = await setupUser(userId);
    const topicId = 'backfill-token-budget-topic';
    await insertConversation(db, userId, {
      count: 4,
      idPrefix: 'bt',
      startAt: new Date('2026-01-15T08:00:00.000Z'),
      topicId,
    });
    const hugeId = 'bt-huge';
    const hugeContent = '很长的历史消息。'.repeat(2000);
    await insertMessage(db, userId, {
      content: hugeContent,
      createdAt: new Date('2026-01-15T08:00:04.000Z'),
      id: hugeId,
      role: 'user',
      topicId,
    });
    await insertConversation(db, userId, {
      count: 1,
      idPrefix: 'bt-newest',
      startAt: new Date('2026-01-16T08:00:00.000Z'),
      topicId,
    });
    const newestRows = await db.query.messages.findMany({
      where: eq(messages.id, 'bt-newest-000'),
    });
    const newest = newestRows[0]!;
    await storeOldProfile(db, userId, {
      cursorAt: newest.createdAt.toISOString(),
      cursorId: newest.id,
    });

    const materialTokenLimit = 64;
    const round = await collectPersonalityBackfillMaterial(db, userId, { materialTokenLimit });
    expect(round).not.toBeNull();
    // The newest historical row is the oversized message; it is kept truncated as the head and the
    // older rows behind it stay unread.
    expect(round!.input.messageIds).toEqual([hugeId]);
    expect(round!.input.messages?.[0].content.length).toBeLessThan(hugeContent.length);
    expect(round!.input.messages?.[0].content.length).toBeGreaterThan(0);
    expect(await countTokens(round!.input.recentMessages!)).toBeLessThanOrEqual(materialTokenLimit);
    expect(round!.cursor).toEqual({
      cursorAt: new Date('2026-01-15T08:00:04.000Z').toISOString(),
      cursorId: hugeId,
      exhausted: false,
    });
  });
});
