// @vitest-environment node
import type * as MemoryUserMemoryModule from '@lobechat/memory-user-memory';
import {
  appendLedgerWindow,
  appendLedgerWindowFailures,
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

import {
  collectPersonalityExtractionMaterial,
  hasUnprocessedPersonalityMessages,
} from '../retrieval';
import type { PersonalityExtractionOutcome } from '../service';
import { UserPersonalityExtractionService } from '../service';
import { document, documentWithFacetScore, outcomeOf } from './fixtures/personalityRound';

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
let lastExtractorOptions: Record<string, unknown> | undefined;

vi.mock('@/memory-user-memory/extractors/personality', async (importOriginal) => {
  const original = await importOriginal<typeof MemoryUserMemoryModule>();

  return {
    ...original,
    PersonalityExtractor: class {
      async extract(options?: Record<string, unknown>) {
        lastExtractorOptions = options;
        return extractorHandler(options);
      }
    },
  };
});

describe('personality material cursor', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    extractorHandler = async () => outcomeOf();
    lastExtractorOptions = undefined;
  });

  /** One message on its own topic, the raw material a round reads. */
  const insertMessage = async (
    db: Awaited<ReturnType<typeof getTestDB>>,
    userId: string,
    params: {
      content: string;
      createdAt: Date;
      id: string;
      role?: 'assistant' | 'user';
      topicId: string;
    },
  ) => {
    await db
      .insert(topics)
      .values({ id: params.topicId, title: 'planning', userId })
      .onConflictDoNothing();
    await db.insert(messages).values({
      content: params.content,
      createdAt: params.createdAt,
      id: params.id,
      role: params.role ?? 'user',
      topicId: params.topicId,
      userId,
    });
  };

  /** `count` User messages a second apart. */
  const insertConversation = async (
    db: Awaited<ReturnType<typeof getTestDB>>,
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

  const readProfile = async (db: Awaited<ReturnType<typeof getTestDB>>, userId: string) =>
    db.query.userPersonalityProfiles.findFirst({
      where: eq(userPersonalityProfiles.userId, userId),
    });

  const readStoredMaterial = async (db: Awaited<ReturnType<typeof getTestDB>>, userId: string) =>
    (await readProfile(db, userId))?.metadata?.material;

  it('moves the cursor to the newest message it read when a revision is persisted', async () => {
    configMock();
    const userId = 'cursor-persisted-user';
    const db = await setupUser(userId);
    const rows = await insertConversation(db, userId, {
      count: 5,
      idPrefix: 'cp',
      startAt: new Date('2026-01-15T08:00:00.000Z'),
      topicId: 'cursor-persisted-topic',
    });
    const service = new UserPersonalityExtractionService(
      db,
      runtimeForTest,
      () => new Date('2026-01-15T12:00:00.000Z'),
    );

    const material = await collectPersonalityExtractionMaterial(db, userId);
    await expect(service.extract(userId, material!)).resolves.toMatchObject({
      status: 'persisted',
      version: 1,
    });

    // The cursor names what the round actually included, and when it started collecting.
    expect(await readStoredMaterial(db, userId)).toEqual({
      count: 5,
      cursorAt: rows[4].createdAt.toISOString(),
      cursorId: rows[4].id,
      lastRunAt: material!.collectedAt,
    });
    // Nothing is left unread, so the next round is skipped before it collects anything.
    await expect(hasUnprocessedPersonalityMessages(db, userId)).resolves.toBe(false);
    await expect(collectPersonalityExtractionMaterial(db, userId)).resolves.toBeNull();
  });

  it('keeps a message written while the round was analysing unprocessed', async () => {
    configMock();
    const userId = 'cursor-during-user';
    const db = await setupUser(userId);
    const topicId = 'cursor-during-topic';
    await insertConversation(db, userId, {
      count: 5,
      idPrefix: 'cd',
      startAt: new Date('2026-01-15T08:00:00.000Z'),
      topicId,
    });

    // The message that lands while the model is answering. Its `createdAt` is real time, which
    // is after everything above, so it is genuinely new material.
    extractorHandler = async () => {
      await insertMessage(db, userId, {
        content: '分析期间新写的一条：这次我先把回滚方案定下来。',
        createdAt: new Date(),
        id: 'cd-during',
        topicId,
      });
      return outcomeOf();
    };

    const service = new UserPersonalityExtractionService(db, runtimeForTest);
    const material = await collectPersonalityExtractionMaterial(db, userId);
    await expect(service.extract(userId, material!)).resolves.toMatchObject({
      status: 'persisted',
    });

    // The cursor stops at the material's newest message; the message written during the round is
    // still waiting for the next one instead of being swallowed by it.
    expect(await readStoredMaterial(db, userId)).toMatchObject({ cursorId: 'cd-004' });
    await expect(hasUnprocessedPersonalityMessages(db, userId)).resolves.toBe(true);
    await expect(collectPersonalityExtractionMaterial(db, userId)).resolves.toMatchObject({
      messageIds: ['cd-during'],
    });
  });

  it('leaves the cursor alone when the model fails', async () => {
    configMock();
    const userId = 'cursor-failure-user';
    const db = await setupUser(userId);
    const topicId = 'cursor-failure-topic';
    await insertConversation(db, userId, {
      count: 3,
      idPrefix: 'cf',
      startAt: new Date('2026-01-15T08:00:00.000Z'),
      topicId,
    });
    const service = new UserPersonalityExtractionService(db, runtimeForTest);
    await service.extract(userId, (await collectPersonalityExtractionMaterial(db, userId))!);

    const before = await readStoredMaterial(db, userId);

    await insertConversation(db, userId, {
      count: 3,
      idPrefix: 'cf-next',
      startAt: new Date('2026-01-16T08:00:00.000Z'),
      topicId,
    });
    extractorHandler = async () => {
      throw new Error('model call failed');
    };

    await expect(
      service.extract(userId, (await collectPersonalityExtractionMaterial(db, userId))!),
    ).rejects.toThrow('model call failed');

    // A failed round consumed nothing: the next attempt reads the same messages again.
    expect(await readStoredMaterial(db, userId)).toEqual(before);
    await expect(collectPersonalityExtractionMaterial(db, userId)).resolves.toMatchObject({
      messageIds: ['cf-next-000', 'cf-next-001', 'cf-next-002'],
    });
  });

  it('leaves the cursor alone when the round cannot decide its dimensions', async () => {
    configMock();
    const userId = 'cursor-undecided-user';
    const db = await setupUser(userId);
    const topicId = 'cursor-undecided-topic';
    await insertConversation(db, userId, {
      count: 3,
      idPrefix: 'cu',
      startAt: new Date('2026-01-15T08:00:00.000Z'),
      topicId,
    });
    const service = new UserPersonalityExtractionService(db, runtimeForTest);
    await service.extract(userId, (await collectPersonalityExtractionMaterial(db, userId))!);

    const before = await readStoredMaterial(db, userId);

    await insertConversation(db, userId, {
      count: 3,
      idPrefix: 'cu-next',
      startAt: new Date('2026-01-16T08:00:00.000Z'),
      topicId,
    });
    const undetermined = document.mbti.dimensions.map((judgement, index) =>
      index === 0
        ? judgement
        : { ...judgement, clarity: 'undetermined' as const, evidence: [], lean: 'undetermined' },
    );
    extractorHandler = async () =>
      outcomeOf({
        dimensions: undetermined,
        document: { ...document, mbti: { dimensions: undetermined, type: 'IXXX' } },
        insufficientDimensions: true,
      });

    await expect(
      service.extract(userId, (await collectPersonalityExtractionMaterial(db, userId))!),
    ).resolves.toEqual({ reason: 'insufficient_dimensions', status: 'skipped' });

    expect(await readStoredMaterial(db, userId)).toEqual(before);
    // The material it could not judge is still there for a round that can.
    await expect(collectPersonalityExtractionMaterial(db, userId)).resolves.toMatchObject({
      messageIds: ['cu-next-000', 'cu-next-001', 'cu-next-002'],
    });
  });

  it('moves the cursor without adding a revision when a round resolves to no change', async () => {
    configMock();
    const userId = 'cursor-no-change-user';
    const db = await setupUser(userId);
    const topicId = 'cursor-no-change-topic';
    await insertConversation(db, userId, {
      count: 3,
      idPrefix: 'nc',
      startAt: new Date('2026-01-15T08:00:00.000Z'),
      topicId,
    });
    const firstCapturedAt = new Date('2026-01-15T12:00:00.000Z');
    const service = new UserPersonalityExtractionService(db, runtimeForTest, () => firstCapturedAt);
    await service.extract(userId, (await collectPersonalityExtractionMaterial(db, userId))!);

    // Three more messages, still resolving to exactly the stored document.
    await insertConversation(db, userId, {
      count: 3,
      idPrefix: 'nc-next',
      startAt: new Date('2026-01-16T08:00:00.000Z'),
      topicId,
    });

    await expect(
      service.extract(userId, (await collectPersonalityExtractionMaterial(db, userId))!),
    ).resolves.toEqual({ reason: 'no_change', status: 'skipped' });

    const profile = await readProfile(db, userId);
    // The revision still describes revision 1 ...
    expect(profile?.version).toBe(1);
    expect(profile?.capturedAt).toEqual(firstCapturedAt);
    expect(
      await db.query.userPersonalityProfileHistories.findMany({
        where: eq(userPersonalityProfileHistories.userId, userId),
      }),
    ).toHaveLength(1);
    // ... but the messages it judged are consumed, so they are not judged twice.
    expect(profile?.metadata?.material).toMatchObject({
      count: 3,
      cursorId: 'nc-next-002',
    });
    await expect(hasUnprocessedPersonalityMessages(db, userId)).resolves.toBe(false);
  });

  it('withdraws a pending candidate when new material resolves to the same document', async () => {
    configMock();
    const userId = 'cursor-pending-user';
    const db = await setupUser(userId);
    const topicId = 'cursor-pending-topic';
    await insertConversation(db, userId, {
      count: 3,
      idPrefix: 'pn',
      startAt: new Date('2026-01-15T08:00:00.000Z'),
      topicId,
    });
    const firstCapturedAt = new Date('2026-01-15T12:00:00.000Z');
    const service = new UserPersonalityExtractionService(db, runtimeForTest, () => firstCapturedAt);

    // Round 1: a differing letter is waiting for its second clear round.
    extractorHandler = async () => outcomeOf({ pending: { EI: { lean: 'E', rounds: 1 } } });
    await service.extract(userId, (await collectPersonalityExtractionMaterial(db, userId))!);

    // Round 2: new material, same document, and the model withdrew its candidate.
    await insertConversation(db, userId, {
      count: 3,
      idPrefix: 'pn-next',
      startAt: new Date('2026-01-16T08:00:00.000Z'),
      topicId,
    });
    extractorHandler = async () => outcomeOf({ pending: {} });
    await expect(
      service.extract(userId, (await collectPersonalityExtractionMaterial(db, userId))!),
    ).resolves.toEqual({ reason: 'no_change', status: 'skipped' });

    const after = await readProfile(db, userId);
    // Regression: `no_change` used to spread the previous metadata, so a withdrawn candidate
    // survived and the next round counted it as an already-waiting one.
    expect(after?.metadata?.pending).toEqual({});
    expect(after?.metadata?.material).toMatchObject({ cursorId: 'pn-next-002' });
    expect(after?.version).toBe(1);
    expect(after?.capturedAt).toEqual(firstCapturedAt);

    // Round 3 reports the candidate again. It only reaches the two-round switch threshold if the
    // withdrawn candidate were handed back, so the extractor must receive none at all.
    await insertConversation(db, userId, {
      count: 3,
      idPrefix: 'pn-third',
      startAt: new Date('2026-01-17T08:00:00.000Z'),
      topicId,
    });
    extractorHandler = async () => outcomeOf({ pending: { EI: { lean: 'E', rounds: 1 } } });
    await service.extract(userId, (await collectPersonalityExtractionMaterial(db, userId))!);

    expect(lastExtractorOptions?.previousPending).toEqual({});
  });

  it('writes a new revision and moves the cursor when new material changes the document', async () => {
    configMock();
    const userId = 'cursor-changed-user';
    const db = await setupUser(userId);
    const topicId = 'cursor-changed-topic';
    await insertConversation(db, userId, {
      count: 3,
      idPrefix: 'ch',
      startAt: new Date('2026-01-15T08:00:00.000Z'),
      topicId,
    });
    const service = new UserPersonalityExtractionService(db, runtimeForTest);
    await service.extract(userId, (await collectPersonalityExtractionMaterial(db, userId))!);

    await insertConversation(db, userId, {
      count: 3,
      idPrefix: 'ch-next',
      startAt: new Date('2026-01-16T08:00:00.000Z'),
      topicId,
    });
    extractorHandler = async () => outcomeOf({ document: documentWithFacetScore(64) });

    const material = await collectPersonalityExtractionMaterial(db, userId);
    expect(material?.messageIds).toEqual(['ch-next-000', 'ch-next-001', 'ch-next-002']);
    await expect(service.extract(userId, material!)).resolves.toMatchObject({
      previousVersion: 1,
      status: 'persisted',
      version: 2,
    });

    const profile = await readProfile(db, userId);
    expect(profile?.version).toBe(2);
    expect(profile?.metadata?.material).toMatchObject({
      count: 3,
      cursorId: 'ch-next-002',
      lastRunAt: material!.collectedAt,
    });
    expect(
      await db.query.userPersonalityProfileHistories.findMany({
        where: eq(userPersonalityProfileHistories.userId, userId),
      }),
    ).toHaveLength(2);
  });

  it('hands a sub-floor round to the next one unread instead of consuming it', async () => {
    configMock();
    const userId = 'cursor-sub-floor-user';
    const db = await setupUser(userId);
    const topicId = 'cursor-sub-floor-topic';
    await insertConversation(db, userId, {
      count: 2,
      idPrefix: 'sf',
      startAt: new Date('2026-01-15T08:00:00.000Z'),
      topicId,
    });
    const service = new UserPersonalityExtractionService(db, runtimeForTest);

    await expect(
      service.extract(userId, (await collectPersonalityExtractionMaterial(db, userId))!),
    ).resolves.toEqual({ reason: 'insufficient_material', status: 'skipped' });

    // Nothing was written, so the cursor has not moved and the two messages are still there.
    expect(await readProfile(db, userId)).toBeUndefined();
    await expect(hasUnprocessedPersonalityMessages(db, userId)).resolves.toBe(true);

    // The third message completes the sample; the round then reads all three, not just it.
    await insertConversation(db, userId, {
      count: 1,
      idPrefix: 'sf-third',
      startAt: new Date('2026-01-15T09:00:00.000Z'),
      topicId,
    });
    const material = await collectPersonalityExtractionMaterial(db, userId);
    expect(material?.messageIds).toEqual(['sf-000', 'sf-001', 'sf-third-000']);

    await expect(service.extract(userId, material!)).resolves.toMatchObject({
      status: 'persisted',
      version: 1,
    });
    expect(await readStoredMaterial(db, userId)).toMatchObject({ cursorId: 'sf-third-000' });
  });

  it('does not move the cursor when a round with an existing cursor is under the floor', async () => {
    configMock();
    const userId = 'cursor-sub-floor-existing-user';
    const db = await setupUser(userId);
    const topicId = 'cursor-sub-floor-existing-topic';
    await insertConversation(db, userId, {
      count: 3,
      idPrefix: 'se',
      startAt: new Date('2026-01-15T08:00:00.000Z'),
      topicId,
    });
    const service = new UserPersonalityExtractionService(db, runtimeForTest);
    await service.extract(userId, (await collectPersonalityExtractionMaterial(db, userId))!);

    const before = await readStoredMaterial(db, userId);

    // Two more messages: real material, but not enough to judge a profile on.
    await insertConversation(db, userId, {
      count: 2,
      idPrefix: 'se-next',
      startAt: new Date('2026-01-16T08:00:00.000Z'),
      topicId,
    });
    await expect(
      service.extract(userId, (await collectPersonalityExtractionMaterial(db, userId))!),
    ).resolves.toEqual({ reason: 'insufficient_material', status: 'skipped' });

    expect(await readStoredMaterial(db, userId)).toEqual(before);

    // The third one arrives: the round reads all three and catches up in one step.
    await insertConversation(db, userId, {
      count: 1,
      idPrefix: 'se-third',
      startAt: new Date('2026-01-16T09:00:00.000Z'),
      topicId,
    });
    extractorHandler = async () => outcomeOf({ document: documentWithFacetScore(64) });
    await expect(
      service.extract(userId, (await collectPersonalityExtractionMaterial(db, userId))!),
    ).resolves.toMatchObject({ status: 'persisted', version: 2 });

    expect(await readStoredMaterial(db, userId)).toMatchObject({
      count: 3,
      cursorId: 'se-third-000',
    });
  });

  it('runs a round that needed a second batch to reach the User floor', async () => {
    configMock();
    const userId = 'cursor-sparse-user';
    const db = await setupUser(userId);
    const topicId = 'cursor-sparse-topic';
    await db.insert(topics).values({ id: topicId, title: 'sparse', userId });

    // The first batch of 200 rows carries two User utterances, the second one five. Stopping at the
    // first batch would skip this profile on the same window every hour.
    const userIndexes = new Set([3, 150, 205, 260, 300, 350, 399]);
    const rows = Array.from({ length: 400 }, (_, index) => ({
      content: `row ${index} of a mostly assistant conversation`,
      createdAt: new Date(Date.UTC(2026, 0, 1) + index * 1000),
      id: `cursor-sparse-${String(index).padStart(3, '0')}`,
      role: (userIndexes.has(index) ? 'user' : 'assistant') as 'assistant' | 'user',
      topicId,
      userId,
    }));
    await db.insert(messages).values(rows);

    const service = new UserPersonalityExtractionService(db, runtimeForTest);
    const material = (await collectPersonalityExtractionMaterial(db, userId))!;

    expect(material.userMessageCount).toBe(7);
    await expect(service.extract(userId, material)).resolves.toMatchObject({
      status: 'persisted',
      version: 1,
    });

    // The cursor moved past every row this round read, so the window is not read a second time.
    expect(await readStoredMaterial(db, userId)).toMatchObject({
      count: rows.length,
      cursorId: rows.at(-1)!.id,
      lastRunAt: material.collectedAt,
    });
    await expect(hasUnprocessedPersonalityMessages(db, userId)).resolves.toBe(false);
  });

  it('skips a full batch whose User count never reaches the floor, then runs once it does', async () => {
    configMock();
    const userId = 'cursor-sparse-floor-user';
    const db = await setupUser(userId);
    const topicId = 'cursor-sparse-floor-topic';
    await db.insert(topics).values({ id: topicId, title: 'sparse floor', userId });

    // A whole history of 200 rows with only two User utterances in it.
    const rows = Array.from({ length: 200 }, (_, index) => ({
      content: `row ${index} of a mostly assistant conversation`,
      createdAt: new Date(Date.UTC(2026, 0, 1) + index * 1000),
      id: `cursor-sparse-floor-${String(index).padStart(3, '0')}`,
      role: (index === 3 || index === 150 ? 'user' : 'assistant') as 'assistant' | 'user',
      topicId,
      userId,
    }));
    await db.insert(messages).values(rows);

    const service = new UserPersonalityExtractionService(db, runtimeForTest);
    const material = (await collectPersonalityExtractionMaterial(db, userId))!;

    // The scan reached the end of the history: there is real material, just not enough of it.
    expect(material.userMessageCount).toBe(2);
    await expect(service.extract(userId, material)).resolves.toEqual({
      reason: 'insufficient_material',
      status: 'skipped',
    });

    // Nothing was consumed, so the two utterances are still waiting for the third.
    expect(await readProfile(db, userId)).toBeUndefined();
    await expect(hasUnprocessedPersonalityMessages(db, userId)).resolves.toBe(true);

    await db.insert(messages).values({
      content: '再来一条，把样本补齐。',
      createdAt: new Date(Date.UTC(2026, 0, 1) + 200 * 1000),
      id: 'cursor-sparse-floor-extra',
      role: 'user',
      topicId,
      userId,
    });

    const second = (await collectPersonalityExtractionMaterial(db, userId))!;
    expect(second.userMessageCount).toBe(3);
    await expect(service.extract(userId, second)).resolves.toMatchObject({
      status: 'persisted',
      version: 1,
    });
    expect(await readStoredMaterial(db, userId)).toMatchObject({
      cursorId: 'cursor-sparse-floor-extra',
    });
  });

  it('holds the cursor on a carried-over half so the batch is read again', async () => {
    configMock();
    const userId = 'cursor-carried-over-user';
    const db = await setupUser(userId);
    const topicId = 'cursor-carried-over-topic';
    await insertConversation(db, userId, {
      count: 3,
      idPrefix: 'co',
      startAt: new Date('2026-01-15T08:00:00.000Z'),
      topicId,
    });
    const service = new UserPersonalityExtractionService(db, runtimeForTest);
    await service.extract(userId, (await collectPersonalityExtractionMaterial(db, userId))!);
    const firstWatermark = await readStoredMaterial(db, userId);

    // Call A failed this round, so Big Five was filled with the previous revision while MBTI was
    // measured again, and the document moved. The carried half never judged these messages, so the
    // cursor stays where the last complete round left it and the next round reads them again.
    extractorHandler = async () =>
      outcomeOf({
        document: documentWithFacetScore(64),
        sources: { bigFive: 'carried-over', mbti: 'fresh' },
      });

    await insertConversation(db, userId, {
      count: 3,
      idPrefix: 'co-next',
      startAt: new Date('2026-01-16T08:00:00.000Z'),
      topicId,
    });
    const material = (await collectPersonalityExtractionMaterial(db, userId))!;

    await expect(service.extract(userId, material)).resolves.toMatchObject({
      status: 'persisted',
      version: 2,
    });

    expect(await readStoredMaterial(db, userId)).toEqual(firstWatermark);
    expect((await readProfile(db, userId))?.metadata?.sources).toMatchObject({
      bigFive: 'carried-over:1',
      mbti: 'fresh',
    });
    await expect(hasUnprocessedPersonalityMessages(db, userId)).resolves.toBe(true);
  });

  it('advances the cursor past a carried-over half that resolves to no change', async () => {
    configMock();
    const userId = 'cursor-carried-over-unread-user';
    const db = await setupUser(userId);
    const topicId = 'cursor-carried-over-unread-topic';
    await insertConversation(db, userId, {
      count: 3,
      idPrefix: 'cvu',
      startAt: new Date('2026-01-15T08:00:00.000Z'),
      topicId,
    });
    const service = new UserPersonalityExtractionService(db, runtimeForTest);
    await service.extract(userId, (await collectPersonalityExtractionMaterial(db, userId))!);

    // Same document as the stored revision, with one half carried over: holding the cursor here
    // would re-read this batch on every tick without ever producing a different document.
    extractorHandler = async () =>
      outcomeOf({ sources: { bigFive: 'carried-over', mbti: 'fresh' } });

    await insertConversation(db, userId, {
      count: 3,
      idPrefix: 'cvu-next',
      startAt: new Date('2026-01-16T08:00:00.000Z'),
      topicId,
    });

    await expect(
      service.extract(userId, (await collectPersonalityExtractionMaterial(db, userId))!),
    ).resolves.toEqual({ reason: 'no_change', status: 'skipped' });

    expect((await readProfile(db, userId))?.metadata?.material).toMatchObject({
      count: 3,
      cursorId: 'cvu-next-002',
    });
    await expect(hasUnprocessedPersonalityMessages(db, userId)).resolves.toBe(false);
  });

  it('leaves the stored material alone when the round loses the version race', async () => {
    configMock();
    const userId = 'cursor-conflict-user';
    const db = await setupUser(userId);
    const topicId = 'cursor-conflict-topic';
    await insertConversation(db, userId, {
      count: 3,
      idPrefix: 'vc',
      startAt: new Date('2026-01-15T08:00:00.000Z'),
      topicId,
    });
    const service = new UserPersonalityExtractionService(db, runtimeForTest);
    await service.extract(userId, (await collectPersonalityExtractionMaterial(db, userId))!);

    // Another round commits revision 2 while this one is analysing. Its material cursor is the one
    // that must survive: the loser reports a conflict and writes nothing, so the messages it read
    // stay unprocessed instead of being silently consumed by a discarded revision.
    const winnerMaterial = {
      count: 3,
      cursorAt: '2026-01-15T20:00:02.000Z',
      cursorId: 'vc-winner-002',
      lastRunAt: '2026-01-15T20:00:10.000Z',
    };
    extractorHandler = async () => {
      await db
        .update(userPersonalityProfiles)
        .set({
          capturedAt: new Date('2026-01-15T20:00:10.000Z'),
          document: documentWithFacetScore(70),
          metadata: { material: winnerMaterial, promptVersion: 'winner' },
          version: 2,
        })
        .where(eq(userPersonalityProfiles.userId, userId));

      return outcomeOf({ document: documentWithFacetScore(64) });
    };

    await insertConversation(db, userId, {
      count: 3,
      idPrefix: 'vc-loser',
      startAt: new Date('2026-01-16T08:00:00.000Z'),
      topicId,
    });
    const material = (await collectPersonalityExtractionMaterial(db, userId))!;
    expect(material.messageIds).toEqual(['vc-loser-000', 'vc-loser-001', 'vc-loser-002']);

    await expect(service.extract(userId, material)).resolves.toEqual({
      reason: 'version_conflict',
      status: 'skipped',
    });

    const profile = await readProfile(db, userId);
    expect(profile?.version).toBe(2);
    expect(profile?.metadata?.material).toEqual(winnerMaterial);
    expect(profile?.metadata?.promptVersion).toBe('winner');
    // The losing round's messages are still unprocessed, so the next round can pick them up.
    await expect(hasUnprocessedPersonalityMessages(db, userId)).resolves.toBe(true);
  });
  it('does not advance the cursor past a failed indicator window', async () => {
    configMock();
    const userId = 'cursor-failed-window-user';
    const db = await setupUser(userId);
    const topicId = 'cursor-failed-window-topic';
    await insertConversation(db, userId, {
      count: 3,
      idPrefix: 'fw',
      startAt: new Date('2026-01-15T08:00:00.000Z'),
      topicId,
    });
    const service = new UserPersonalityExtractionService(db, runtimeForTest);
    await service.extract(userId, (await collectPersonalityExtractionMaterial(db, userId))!);
    const firstWatermark = await readStoredMaterial(db, userId);

    await insertConversation(db, userId, {
      count: 3,
      idPrefix: 'fw-next',
      startAt: new Date('2026-01-16T08:00:00.000Z'),
      topicId,
    });
    const failedWindow = {
      attempts: 1,
      collectedAt: '2026-01-16T08:00:00.000Z',
      duplicateIndicators: [],
      kind: 'indicator-coverage' as const,
      missingIndicators: ['C4-a'],
      reason: 'window answered only 99 of 100 indicators',
      unknownIndicators: [],
      windowId: 'w-failed',
    };
    extractorHandler = async () =>
      outcomeOf({
        document: documentWithFacetScore(64),
        indicatorWindows: {
          failed: [failedWindow],
          status: 'partial',
          succeeded: 1,
          total: 2,
        },
      });

    const material = (await collectPersonalityExtractionMaterial(db, userId))!;
    expect(material.messageIds).toEqual(['fw-next-000', 'fw-next-001', 'fw-next-002']);
    await expect(service.extract(userId, material)).resolves.toMatchObject({
      status: 'persisted',
      version: 2,
    });

    // The cursor stays before the batch containing the failed window, so its text is read again.
    expect(await readStoredMaterial(db, userId)).toEqual(firstWatermark);
    await expect(hasUnprocessedPersonalityMessages(db, userId)).resolves.toBe(true);
    await expect(collectPersonalityExtractionMaterial(db, userId)).resolves.toMatchObject({
      messageIds: ['fw-next-000', 'fw-next-001', 'fw-next-002'],
      recentMessages: expect.stringContaining('第 1 条：我习惯先把边界写清楚再推进。'),
    });
  });

  it('holds the cursor until a repeatedly failing window is abandoned, then advances and lands new windows', async () => {
    configMock();
    const userId = 'cursor-abandoned-window-user';
    const db = await setupUser(userId);
    const topicId = 'cursor-abandoned-window-topic';
    await insertConversation(db, userId, {
      count: 3,
      idPrefix: 'ab-base',
      startAt: new Date('2026-01-15T08:00:00.000Z'),
      topicId,
    });
    const service = new UserPersonalityExtractionService(db, runtimeForTest);
    await service.extract(userId, (await collectPersonalityExtractionMaterial(db, userId))!);
    const firstWatermark = await readStoredMaterial(db, userId);

    await insertConversation(db, userId, {
      count: 3,
      idPrefix: 'ab-next',
      startAt: new Date('2026-01-16T08:00:00.000Z'),
      topicId,
    });
    let failedRounds = 0;
    extractorHandler = async (options) => {
      const previousLedger = (options as { previousLedger?: null | PersonalityEvidenceLedger })
        ?.previousLedger;
      failedRounds += 1;
      const failure = {
        attempts: 1,
        collectedAt: `2026-01-16T08:0${failedRounds}:00.000Z`,
        duplicateIndicators: [],
        kind: 'indicator-coverage' as const,
        missingIndicators: ['C4-a'],
        reason: `window answered only 99 of 100 indicators (round ${failedRounds})`,
        unknownIndicators: [],
        windowId: 'w-failed',
      };
      const ledger = appendLedgerWindowFailures(
        previousLedger ?? emptyPersonalityEvidenceLedger(),
        [failure],
      );
      const merged = ledger.failures?.find((item) => item.windowId === 'w-failed');
      return outcomeOf({
        document: documentWithFacetScore(60 + failedRounds),
        indicatorWindows: {
          failed: merged ? [merged] : [failure],
          status: 'partial',
          succeeded: 1,
          total: 2,
        },
        ledger,
      });
    };

    // ① under the limit: cursor stays on the batch so the next round reads the same messages.
    const materialOne = (await collectPersonalityExtractionMaterial(db, userId))!;
    expect(materialOne.messageIds).toEqual(['ab-next-000', 'ab-next-001', 'ab-next-002']);
    await expect(service.extract(userId, materialOne)).resolves.toMatchObject({
      status: 'persisted',
      version: 2,
    });
    expect(await readStoredMaterial(db, userId)).toEqual(firstWatermark);
    const firstFailure = (await readProfile(db, userId))?.metadata?.evidenceLedger?.failures?.[0];
    expect(firstFailure).toMatchObject({ consecutiveFailures: 1 });
    expect(firstFailure?.abandoned).toBeUndefined();

    const materialTwo = (await collectPersonalityExtractionMaterial(db, userId))!;
    await service.extract(userId, materialTwo);
    expect(await readStoredMaterial(db, userId)).toEqual(firstWatermark);
    const secondFailure = (await readProfile(db, userId))?.metadata?.evidenceLedger?.failures?.[0];
    expect(secondFailure).toMatchObject({ consecutiveFailures: 2 });
    expect(secondFailure?.abandoned).toBeUndefined();

    // ② at the limit: the record is marked abandoned and no longer blocks the cursor.
    const materialThree = (await collectPersonalityExtractionMaterial(db, userId))!;
    await service.extract(userId, materialThree);
    const profileAfterAbandon = await readProfile(db, userId);
    expect(profileAfterAbandon?.metadata?.evidenceLedger?.failures?.[0]).toMatchObject({
      abandoned: true,
      consecutiveFailures: 3,
      firstFailedAt: '2026-01-16T08:01:00.000Z',
      missingIndicators: ['C4-a'],
      windowId: 'w-failed',
    });
    expect(profileAfterAbandon?.metadata?.evidenceLedger?.failures?.[0]?.abandonedReason).toContain(
      '3 consecutive failed round',
    );
    expect(await readStoredMaterial(db, userId)).toMatchObject({ cursorId: 'ab-next-002' });

    // ③ new material after abandonment is collected normally and its window lands in the ledger.
    await insertConversation(db, userId, {
      count: 3,
      idPrefix: 'ab-later',
      startAt: new Date('2026-01-17T08:00:00.000Z'),
      topicId,
    });
    extractorHandler = async (options) => {
      const previousLedger = (options as { previousLedger?: null | PersonalityEvidenceLedger })
        ?.previousLedger;
      const [newWindow] = [
        {
          collectedAt: '2026-01-17T08:05:00.000Z',
          entries: [
            {
              code: 'n/a' as const,
              collectedAt: '2026-01-17T08:05:00.000Z',
              facet: 'C4' as const,
              indicatorId: 'C4-a',
              indicatorSetVersion: 'bigfive-1',
              polarity: null,
              windowId: 'w-later',
            },
          ],
          firstMessageId: 'ab-later-000',
          indicatorSetVersion: 'bigfive-1',
          lastMessageId: 'ab-later-002',
          messageIds: ['ab-later-000', 'ab-later-001', 'ab-later-002'],
          sourceIds: [topicId],
          windowId: 'w-later',
        },
      ];
      const ledger = appendLedgerWindow(
        previousLedger ?? emptyPersonalityEvidenceLedger(),
        newWindow!,
      );
      return outcomeOf({
        document: documentWithFacetScore(70),
        indicatorWindows: { failed: [], status: 'complete', succeeded: 1, total: 1 },
        ledger,
      });
    };
    const materialFour = (await collectPersonalityExtractionMaterial(db, userId))!;
    expect(materialFour.messageIds).toEqual(['ab-later-000', 'ab-later-001', 'ab-later-002']);
    await expect(service.extract(userId, materialFour)).resolves.toMatchObject({
      status: 'persisted',
    });
    const finalProfile = await readProfile(db, userId);
    expect(finalProfile?.metadata?.evidenceLedger?.windows.map((item) => item.windowId)).toContain(
      'w-later',
    );
    expect(finalProfile?.metadata?.evidenceLedger?.failures).toEqual([
      expect.objectContaining({ abandoned: true, windowId: 'w-failed' }),
    ]);
    expect(await readStoredMaterial(db, userId)).toMatchObject({ cursorId: 'ab-later-002' });
  });
});
