// @vitest-environment node
import { eq, sql } from 'drizzle-orm';
import { describe, expect, it, vi } from 'vitest';

import { getTestDB } from '@/database/core/getTestDB';
import { messages, topics, userPersonalityProfiles, users } from '@/database/schemas';
import type { LobeChatDatabase } from '@/database/type';

import { countTokens, trimTextToTokenLimitAtSentenceBoundary } from '../../extract/embeddings';
import {
  readPersonalityMetadataRevision,
  readPersonalityScanCursor,
  readPersonalityStagedSamples,
} from '../progress';
import {
  collectPersonalityExtractionMaterial,
  formatRecentMessages,
  hasUnprocessedPersonalityMessages,
  listUnprocessedUserMessages,
} from '../retrieval';

const configService = await import('@/server/globalConfig/parseMemoryExtractionConfig');

const setupUser = async (userId: string) => {
  const db = await getTestDB();
  await db.delete(users).where(eq(users.id, userId));
  await db.insert(users).values({ id: userId });
  return db;
};

type MessageRow = {
  content: string;
  createdAt: Date;
  id: string;
  role: 'assistant' | 'user';
  topicId: string;
  userId: string;
};

const insertMessages = async (db: LobeChatDatabase, rows: MessageRow[]) => {
  // PGlite accepts this comfortably, but chunking keeps large fixtures predictable.
  for (let index = 0; index < rows.length; index += 200) {
    await db.insert(messages).values(rows.slice(index, index + 200));
  }
};

const parseRenderedMessages = (rendered: string) =>
  [
    ...rendered.matchAll(
      /<message id="([^"]+)" role="[^"]+" created_at="[^"]+"(?: source_id="([^"]*)")?>([\s\S]*?)<\/message>/g,
    ),
  ].map(([, id, sourceId, content]) => ({ content, id, sourceId }));

const sumTokenCounts = async (texts: string[]) => {
  const counts = await Promise.all(texts.map((text) => countTokens(text)));

  return counts.reduce((total, count) => total + count, 0);
};

/**
 * A `db` that counts its `select` calls, so a test can see where a round's clock read sits relative
 * to its message queries. Only `select` is interposed; every other property is the real connection.
 */
const traceSelects = (db: LobeChatDatabase, onSelect: () => void): LobeChatDatabase =>
  new Proxy(db, {
    get(target, property, receiver) {
      const value = Reflect.get(target, property, receiver);
      if (property !== 'select' || typeof value !== 'function') return value;

      return (...args: unknown[]) => {
        onSelect();
        return (value as (...rest: unknown[]) => unknown).apply(target, args);
      };
    },
  });

describe('collectPersonalityExtractionMaterial', () => {
  it('returns null when the user has no conversation to quote', async () => {
    const userId = 'personality-retrieval-empty';
    const db = await setupUser(userId);

    await expect(collectPersonalityExtractionMaterial(db, userId)).resolves.toBeNull();
  });

  it('collects message ids, source ids, session date and the rendered conversation', async () => {
    const userId = 'personality-retrieval-material';
    const db = await setupUser(userId);
    const topicId = 'personality-retrieval-topic';
    await db.insert(topics).values({ id: topicId, title: 'release planning', userId });
    await db.insert(messages).values([
      {
        content: '我习惯先把边界写清楚再推进。',
        createdAt: new Date('2026-01-15T08:00:00.000Z'),
        id: 'personality-message-1',
        role: 'user',
        topicId,
        userId,
      },
      {
        content: 'Understood. I will keep the scope explicit.',
        createdAt: new Date('2026-01-15T08:00:05.000Z'),
        id: 'personality-message-2',
        role: 'assistant',
        topicId,
        userId,
      },
      {
        content: '   ',
        createdAt: new Date('2026-01-15T08:00:06.000Z'),
        id: 'personality-message-3',
        role: 'user',
        topicId,
        userId,
      },
    ]);

    const material = await collectPersonalityExtractionMaterial(db, userId);

    expect(material).toMatchObject({
      messageIds: ['personality-message-1', 'personality-message-2'],
      retrievedContexts: [],
      sessionDate: '2026-01-15T08:00:05.000000Z',
      sourceIds: [topicId],
      topK: 10,
      // Only the single User row counts towards the minimum-material threshold; the assistant row
      // and the whitespace-only User row do not.
      userMessageCount: 1,
      username: 'User',
    });
    expect(material?.recentMessages).toContain('id="personality-message-1"');
    expect(material?.recentMessages).toContain('source_id="personality-retrieval-topic"');
    expect(material?.recentMessages).toContain('我习惯先把边界写清楚再推进。');
    // Empty content never becomes material.
    expect(material?.recentMessages).not.toContain('personality-message-3');
  });

  it('keeps eval dialogue and tool rows out of the material', async () => {
    const userId = 'personality-retrieval-eval';
    const db = await setupUser(userId);
    const topicId = 'personality-retrieval-eval-topic';
    await db.insert(topics).values({ id: topicId, title: 'eval', trigger: 'eval', userId });
    await db.insert(messages).values([
      {
        content: 'synthetic eval turn',
        id: 'personality-eval-message',
        role: 'user',
        topicId,
        userId,
      },
    ]);

    await expect(listUnprocessedUserMessages(db, userId, null)).resolves.toEqual([]);
  });

  it('reads the oldest batch when there is no cursor, so a backlog stays reachable', async () => {
    const userId = 'personality-retrieval-cap';
    const db = await setupUser(userId);
    const topicId = 'personality-retrieval-cap-topic';
    await db.insert(topics).values({ id: topicId, title: 'long history', userId });

    const rows: MessageRow[] = Array.from({ length: 201 }, (_, index) => ({
      content: `candidate message ${index}`,
      createdAt: new Date(Date.UTC(2026, 0, 1) + index * 1000),
      id: `personality-cap-${String(index).padStart(4, '0')}`,
      role: index % 2 === 0 ? 'user' : 'assistant',
      topicId,
      userId,
    }));
    await insertMessages(db, rows);

    const first = await collectPersonalityExtractionMaterial(db, userId);

    // A first round has no lower bound and reads the earliest 200 rows. Starting from the newest
    // batch instead would strand everything older behind a cursor that only moves forward.
    expect(first?.messageIds).toHaveLength(200);
    expect(first?.messageIds).toEqual(rows.slice(0, 200).map((row) => row.id));
    expect(first?.messageIds).not.toContain(rows[200].id);

    await storeMaterial(db, userId, {
      count: first!.messageIds.length,
      cursorAt: first!.sessionDate,
      cursorId: first!.messageIds.at(-1),
      lastRunAt: first!.collectedAt,
    });

    // The one row the batch stopped short of is the next round's material: nothing is lost.
    const second = await collectPersonalityExtractionMaterial(db, userId);
    expect(second?.messageIds).toEqual([rows[200].id]);
  });

  it('keeps the head of the material when the rendered block exceeds 200K tokens', async () => {
    const userId = 'personality-retrieval-budget';
    const db = await setupUser(userId);
    const topicId = 'personality-retrieval-budget-topic';
    await db.insert(topics).values({ id: topicId, title: 'budget', userId });

    const rows: MessageRow[] = Array.from({ length: 300 }, (_, index) => ({
      content: Array.from(
        { length: 80 },
        (_, sentence) =>
          `Message ${index} sentence ${sentence} keeps the profile grounded in quoted evidence. `,
      ).join(''),
      createdAt: new Date(Date.UTC(2026, 0, 1) + index * 1000),
      id: `personality-budget-${String(index).padStart(4, '0')}`,
      role: index % 2 === 0 ? 'user' : 'assistant',
      topicId,
      userId,
    }));
    await insertMessages(db, rows);

    expect(await sumTokenCounts(rows.map((row) => row.content))).toBeGreaterThan(200_000);

    const material = await collectPersonalityExtractionMaterial(db, userId);
    expect(material).not.toBeNull();

    const renderedTokens = await countTokens(material!.recentMessages!);
    expect(renderedTokens).toBeLessThanOrEqual(200_000);

    // The batch read is the oldest 200 rows, and the budget keeps its head: the rows it drops are
    // the newest ones, so they stay in front of the cursor this round stores and the next round
    // reads them instead of them being stranded behind it.
    const batch = rows.slice(0, 200);
    expect(material!.messageIds.length).toBeGreaterThan(0);
    expect(material!.messageIds.length).toBeLessThan(batch.length);
    expect(material!.messageIds).toEqual(
      batch.slice(0, material!.messageIds.length).map((row) => row.id),
    );
    expect(material!.messageIds).toContain(batch[0].id);
    expect(material!.messageIds).not.toContain(batch.at(-1)!.id);
    expect(material!.sessionDate).toBe(
      batch[material!.messageIds.length - 1].createdAt.toISOString().replace(/\.000Z$/, '.000000Z'),
    );

    // Each kept message is rendered whole: the row that straddles the budget is left for the next
    // round rather than sent as a fragment.
    const parsed = parseRenderedMessages(material!.recentMessages!);
    expect(parsed.map((item) => item.id)).toEqual(material!.messageIds);
    for (const item of parsed) {
      expect(item.content).toBe(rows.find((row) => row.id === item.id)!.content);
    }
  });

  it('stops at the last message that fits, so the rows a budget drops stay unread', async () => {
    const userId = 'personality-retrieval-head';
    const db = await setupUser(userId);
    const topicId = 'personality-retrieval-head-topic';
    await db.insert(topics).values({ id: topicId, title: 'head', userId });

    const rows: MessageRow[] = Array.from({ length: 5 }, (_, index) => ({
      content: `第 ${index + 1} 条：我习惯先把边界写清楚再推进，这条用于把一轮的预算占满。`,
      createdAt: new Date(Date.UTC(2026, 0, 1) + index * 1000),
      id: `personality-head-${index + 1}`,
      role: 'user',
      topicId,
      userId,
    }));
    await insertMessages(db, rows);

    // A budget that carries exactly the first three messages, wrappers included.
    const materialTokenLimit = await countTokens(
      formatRecentMessages(
        rows.slice(0, 3).map((row) => ({
          content: row.content,
          createdAt: row.createdAt,
          createdAtIso: row.createdAt.toISOString().replace(/\.000Z$/, '.000000Z'),
          id: row.id,
          role: 'user' as const,
          sourceId: topicId,
        })),
      ),
    );

    const first = await collectPersonalityExtractionMaterial(db, userId, { materialTokenLimit });
    expect(first?.messageIds).toEqual(rows.slice(0, 3).map((row) => row.id));
    expect(first?.sessionDate).toBe('2026-01-01T00:00:02.000000Z');

    await storeMaterial(db, userId, {
      count: first!.messageIds.length,
      cursorAt: first!.sessionDate,
      cursorId: first!.messageIds.at(-1),
      lastRunAt: first!.collectedAt,
    });

    // The cursor stopped at the third message, so the fourth and fifth are the next round's
    // material — and the three it consumed are not sent a second time.
    const second = await collectPersonalityExtractionMaterial(db, userId, { materialTokenLimit });
    expect(second?.messageIds).toEqual(rows.slice(3).map((row) => row.id));
    for (const row of rows.slice(0, 3)) {
      expect(second!.recentMessages).not.toContain(row.id);
    }
  });

  it('reads past a full batch that carries too few User messages', async () => {
    const userId = 'personality-retrieval-sparse';
    const db = await setupUser(userId);
    const topicId = 'personality-retrieval-sparse-topic';
    await db.insert(topics).values({ id: topicId, title: 'sparse', userId });

    // The first batch of 200 rows holds two User utterances, the second one holds five. A round that
    // stopped at the first batch would report insufficient material on the same window forever.
    const userIndexes = new Set([3, 150, 205, 260, 300, 350, 399]);
    const rows: MessageRow[] = Array.from({ length: 400 }, (_, index) => ({
      content: `row ${index} of a mostly assistant conversation`,
      createdAt: new Date(Date.UTC(2026, 0, 1) + index * 1000),
      id: `personality-sparse-${String(index).padStart(3, '0')}`,
      role: userIndexes.has(index) ? 'user' : 'assistant',
      topicId,
      userId,
    }));
    await insertMessages(db, rows);

    const material = await collectPersonalityExtractionMaterial(db, userId);

    // Both batches are material for this round, so the floor is met and the round can run.
    expect(material?.messageIds).toEqual(rows.map((row) => row.id));
    expect(material?.userMessageCount).toBe(7);
  });

  it('returns what the history holds when no batch reaches the User floor', async () => {
    const userId = 'personality-retrieval-sparse-exhausted';
    const db = await setupUser(userId);
    const topicId = 'personality-retrieval-sparse-exhausted-topic';
    await db.insert(topics).values({ id: topicId, title: 'sparse exhausted', userId });

    // A full batch with two User utterances and nothing after it: the scan reaches the end of the
    // history and stops there instead of reading the same 200 rows again.
    const rows: MessageRow[] = Array.from({ length: 200 }, (_, index) => ({
      content: `row ${index} of a mostly assistant conversation`,
      createdAt: new Date(Date.UTC(2026, 0, 1) + index * 1000),
      id: `personality-sparse-end-${String(index).padStart(3, '0')}`,
      role: index === 3 || index === 150 ? 'user' : 'assistant',
      topicId,
      userId,
    }));
    await insertMessages(db, rows);

    const first = await collectPersonalityExtractionMaterial(db, userId);
    expect(first?.userMessageCount).toBe(2);
    expect(first?.messageIds).toEqual(rows.map((row) => row.id));

    // The floor was not met, so nothing was consumed: the third utterance completes the sample and
    // the round then reads the whole history, old rows included.
    await insertMessages(db, [
      {
        content: '再来一条，把样本补齐。',
        createdAt: new Date(Date.UTC(2026, 0, 1) + 200 * 1000),
        id: 'personality-sparse-end-extra',
        role: 'user',
        topicId,
        userId,
      },
    ]);

    const second = await collectPersonalityExtractionMaterial(db, userId);
    expect(second?.userMessageCount).toBe(3);
    expect(second?.messageIds).toHaveLength(201);
    expect(second?.messageIds.at(-1)).toBe('personality-sparse-end-extra');
  });

  it('keeps reading past an oversized head so following User turns join the same round', async () => {
    const userId = 'personality-retrieval-oversized-head';
    const db = await setupUser(userId);
    const topicId = 'personality-retrieval-oversized-head-topic';
    await db.insert(topics).values({ id: topicId, title: 'oversized head', userId });
    await storeMaterial(db, userId, {
      count: 1,
      cursorAt: '2026-01-01T00:00:00.000Z',
      cursorId: 'personality-oversized-before',
      lastRunAt: '2026-01-01T00:00:00.000Z',
    });

    const huge = '这一条非常长，用于占满整轮预算。'.repeat(200);
    const rows: MessageRow[] = [
      {
        content: huge,
        createdAt: new Date('2026-01-02T00:00:00.000Z'),
        id: 'personality-oversized-1',
        role: 'user',
        topicId,
        userId,
      },
      ...Array.from({ length: 3 }, (_, index) => ({
        content: `第 ${index + 2} 条用户消息，需要在同轮被读到。`,
        createdAt: new Date(Date.UTC(2026, 0, 2, 0, 0, index + 1)),
        id: `personality-oversized-${index + 2}`,
        role: 'user' as const,
        topicId,
        userId,
      })),
    ];
    await insertMessages(db, rows);

    const shortBlockTokens = await countTokens(
      formatRecentMessages(
        rows.slice(1).map((row) => ({
          content: row.content,
          createdAt: row.createdAt,
          createdAtIso: row.createdAt.toISOString().replace(/\.000Z$/, '.000000Z'),
          id: row.id,
          role: 'user' as const,
          sourceId: topicId,
        })),
      ),
    );
    // Enough budget that the oversized head's quarter share still leaves room for all three.
    const materialTokenLimit = Math.ceil(shortBlockTokens / 0.6) + 20;

    const material = await collectPersonalityExtractionMaterial(db, userId, {
      materialTokenLimit,
    });

    // The oversized head keeps a fraction of the budget, leaving room for the following turns.
    expect(material?.messageIds).toEqual(rows.map((row) => row.id));
    expect(material?.userMessageCount).toBe(4);
    expect(material?.messages?.[0]?.content.length).toBeLessThan(huge.length);
    expect(parseRenderedMessages(material!.recentMessages!).map((item) => item.id)).toEqual(
      rows.map((row) => row.id),
    );
  });

  it('persists scan progress and staged User samples when a trimmed round stays below the floor', async () => {
    const userId = 'personality-retrieval-scan-progress';
    const db = await setupUser(userId);
    const topicId = 'personality-retrieval-scan-progress-topic';
    await db.insert(topics).values({ id: topicId, title: 'scan progress', userId });
    await storeMaterial(db, userId, {
      count: 1,
      cursorAt: '2026-01-01T00:00:00.000Z',
      cursorId: 'personality-scan-before',
      lastRunAt: '2026-01-01T00:00:00.000Z',
    });

    const userIndexes = new Set([3, 150, 250, 350]);
    const rows: MessageRow[] = Array.from({ length: 400 }, (_, index) => ({
      content: `row ${index} of a mostly assistant conversation`,
      createdAt: new Date(Date.UTC(2026, 0, 2) + index * 1000),
      id: `personality-scan-${String(index).padStart(3, '0')}`,
      role: userIndexes.has(index) ? 'user' : 'assistant',
      topicId,
      userId,
    }));
    await insertMessages(db, rows);

    const materialTokenLimit = 600;
    const first = await collectPersonalityExtractionMaterial(db, userId, { materialTokenLimit });

    // The head budget cannot hold three User turns, so the round stops below the floor...
    expect(first?.userMessageCount).toBeLessThan(3);

    const [profile] = await db
      .select({ metadata: userPersonalityProfiles.metadata })
      .from(userPersonalityProfiles)
      .where(eq(userPersonalityProfiles.userId, userId));
    const metadata = profile?.metadata as Record<string, unknown> | null;
    // ...but the scan position and the User samples are checkpointed instead of replaying row 0.
    expect(readPersonalityScanCursor(metadata?.scan)).toMatchObject({
      cursorId: rows.at(-1)!.id,
    });
    expect(
      readPersonalityStagedSamples(metadata?.stagedSamples).map((sample) => sample.id),
    ).toEqual([...userIndexes].map((index) => rows[index].id));
    expect(readPersonalityMetadataRevision(metadata)).toBe(1);

    // The next round resumes from the staged samples and reaches the floor without rescanning.
    const second = await collectPersonalityExtractionMaterial(db, userId, { materialTokenLimit });
    expect(second?.userMessageCount).toBeGreaterThanOrEqual(3);
    expect(second?.messageIds).toEqual(
      expect.arrayContaining([...userIndexes].map((index) => rows[index].id)),
    );
    expect(second?.messageIds).not.toContain(rows[0].id);
  });

  it('stamps the read instant after its queries, so a message cannot run in two rounds', async () => {
    const userId = 'personality-retrieval-race';
    const db = await setupUser(userId);
    const topicId = 'personality-retrieval-race-topic';
    await db.insert(topics).values({ id: topicId, title: 'race', userId });

    const stampedAt = new Date('2026-01-15T09:00:10.000Z');
    // The clock records how many message queries had already run when it was read. A round that
    // stamped before its reads would record zero; the fix is that it records at least one.
    const selects: number[] = [];
    let selectCount = 0;
    const now = () => {
      selects.push(selectCount);
      return stampedAt;
    };

    await insertMessages(db, [
      {
        content: '第一条：先写边界。',
        createdAt: new Date('2026-01-15T08:59:59.000Z'),
        id: 'race-1',
        role: 'user',
        topicId,
        userId,
      },
      {
        content: '第二条：再推进。',
        createdAt: new Date('2026-01-15T09:00:00.000Z'),
        id: 'race-2',
        role: 'assistant',
        topicId,
        userId,
      },
      {
        content: '第三条写在这轮读取的过程中，快照已经看到了它。',
        createdAt: new Date('2026-01-15T09:00:05.000Z'),
        id: 'race-late',
        role: 'user',
        topicId,
        userId,
      },
    ]);

    const first = await collectPersonalityExtractionMaterial(
      traceSelects(db, () => {
        selectCount += 1;
      }),
      userId,
      { now },
    );
    expect(first?.messageIds).toEqual(['race-1', 'race-2', 'race-late']);
    // The clock is read once, after the message queries: that is what keeps the messages this round
    // included from being handed to it again through the late branch.
    expect(selects).toHaveLength(1);
    expect(selects[0]).toBeGreaterThan(0);
    expect(first?.collectedAt).toBe(stampedAt.toISOString());

    await storeMaterial(db, userId, {
      count: first!.messageIds.length,
      cursorAt: first!.sessionDate,
      cursorId: first!.messageIds.at(-1),
      lastRunAt: first!.collectedAt,
    });

    // A message written while that round was collecting that its snapshot missed: newer than the
    // cursor but older than the stamp, so only the `(createdAt, id)` branch can reach it — and the
    // messages the round did include must not come back through the late branch.
    await insertMessages(db, [
      {
        content: '第四条：写在上一轮查询期间，快照没有看到它。',
        createdAt: new Date('2026-01-15T09:00:06.000Z'),
        id: 'race-missed',
        role: 'user',
        topicId,
        userId,
      },
    ]);

    const second = await collectPersonalityExtractionMaterial(db, userId, { now: () => stampedAt });
    expect(second?.messageIds).toEqual(['race-missed']);
  });

  it('truncates an oversized Chinese message after a sentence terminator', async () => {
    const userId = 'personality-retrieval-oversized-zh';
    const db = await setupUser(userId);
    const topicId = 'personality-retrieval-oversized-zh-topic';
    await db.insert(topics).values({ id: topicId, title: 'oversized zh', userId });
    const content = Array.from(
      { length: 12_000 },
      (_, index) => `这是第${index}句，用来验证性格材料在句子边界停止。`,
    ).join('');
    await insertMessages(db, [
      {
        content,
        createdAt: new Date('2026-01-01T00:00:00.000Z'),
        id: 'personality-oversized-zh',
        role: 'user',
        topicId,
        userId,
      },
    ]);

    const material = await collectPersonalityExtractionMaterial(db, userId);
    expect(material).not.toBeNull();
    expect(await countTokens(material!.recentMessages!)).toBeLessThanOrEqual(200_000);

    const [message] = parseRenderedMessages(material!.recentMessages!);
    expect(message.content.length).toBeLessThan(content.length);
    expect(content.endsWith(message.content)).toBe(true);
    expect(message.content.endsWith('。')).toBe(true);
    expect(message.content.startsWith('这是第')).toBe(true);

    const cut = content.length - message.content.length;
    expect(content.slice(0, cut).trimEnd().endsWith('。')).toBe(true);
  });

  it('truncates an oversized English message after a sentence terminator', async () => {
    const userId = 'personality-retrieval-oversized-en';
    const db = await setupUser(userId);
    const topicId = 'personality-retrieval-oversized-en-topic';
    await db.insert(topics).values({ id: topicId, title: 'oversized en', userId });
    const content = Array.from(
      { length: 18_000 },
      (_, index) =>
        `This is sentence ${index} in the personality material and it ends with a full stop. `,
    ).join('');
    await insertMessages(db, [
      {
        content,
        createdAt: new Date('2026-01-01T00:00:00.000Z'),
        id: 'personality-oversized-en',
        role: 'assistant',
        topicId,
        userId,
      },
    ]);

    const material = await collectPersonalityExtractionMaterial(db, userId);
    expect(material).not.toBeNull();
    expect(await countTokens(material!.recentMessages!)).toBeLessThanOrEqual(200_000);

    const [message] = parseRenderedMessages(material!.recentMessages!);
    expect(message.content.length).toBeLessThan(content.length);
    expect(content.trimEnd().endsWith(message.content)).toBe(true);
    expect(message.content.endsWith('.')).toBe(true);
    expect(message.content.startsWith('This is sentence ')).toBe(true);

    const cut = content.trimEnd().length - message.content.length;
    expect(content.slice(0, cut).trimEnd().endsWith('.')).toBe(true);
  });

  it('falls back to line breaks when the message has no sentence punctuation', async () => {
    const text = Array.from(
      { length: 3000 },
      (_, index) => `line ${index} carries no sentence punctuation`,
    ).join('\n');

    const trimmed = await trimTextToTokenLimitAtSentenceBoundary(text, 64);

    expect(trimmed.length).toBeGreaterThan(0);
    expect(text.endsWith(trimmed)).toBe(true);
    expect(trimmed.startsWith('line ')).toBe(true);
    const cut = text.length - trimmed.length;
    expect(text[cut - 1]).toBe('\n');
  });

  it('renders exactly the message ids and source ids it reports', async () => {
    const userId = 'personality-retrieval-mapping';
    const db = await setupUser(userId);
    const topicA = 'personality-retrieval-mapping-a';
    const topicB = 'personality-retrieval-mapping-b';
    await db.insert(topics).values([
      { id: topicA, title: 'a', userId },
      { id: topicB, title: 'b', userId },
    ]);
    await insertMessages(db, [
      {
        content: 'first message on topic a',
        createdAt: new Date('2026-01-01T00:00:00.000Z'),
        id: 'personality-mapping-1',
        role: 'user',
        topicId: topicA,
        userId,
      },
      {
        content: 'second message on topic a',
        createdAt: new Date('2026-01-01T00:00:01.000Z'),
        id: 'personality-mapping-2',
        role: 'assistant',
        topicId: topicA,
        userId,
      },
      {
        content: 'third message on topic b',
        createdAt: new Date('2026-01-01T00:00:02.000Z'),
        id: 'personality-mapping-3',
        role: 'user',
        topicId: topicB,
        userId,
      },
    ]);

    const material = await collectPersonalityExtractionMaterial(db, userId);
    expect(material).not.toBeNull();
    const parsed = parseRenderedMessages(material!.recentMessages!);

    expect(parsed.map((message) => message.id)).toEqual(material!.messageIds);
    expect(new Set(parsed.map((message) => message.id)).size).toBe(parsed.length);
    expect(new Set(parsed.map((message) => message.sourceId))).toEqual(
      new Set(material!.sourceIds),
    );
    expect(material!.sourceIds).toEqual([topicA, topicB]);
    // The same rows reach the extractor structured, so it can cut windows and verify a quotation
    // against the message it cites; the rendered block alone cannot prove where a quote came from.
    expect(material!.messages?.map((message) => message.id)).toEqual(material!.messageIds);
    expect(material!.messages?.map((message) => message.content)).toEqual(
      parsed.map((message) => message.content),
    );
    expect(material!.recentMessages).toContain(`count="${parsed.length}"`);
    for (const id of material!.messageIds) {
      expect(material!.recentMessages).toContain(`id="${id}"`);
    }
  });

  it('does not consult the five-layer extractor context limit', async () => {
    const userId = 'personality-retrieval-no-layer-limit';
    const db = await setupUser(userId);
    const topicId = 'personality-retrieval-no-layer-limit-topic';
    await db.insert(topics).values({ id: topicId, title: 'no layer limit', userId });
    await insertMessages(db, [
      {
        content: 'I prefer explicit scope before implementation.',
        createdAt: new Date('2026-01-01T00:00:00.000Z'),
        id: 'personality-no-layer-limit-message',
        role: 'user',
        topicId,
        userId,
      },
    ]);

    const spy = vi.spyOn(configService, 'parseMemoryExtractionConfig');
    await collectPersonalityExtractionMaterial(db, userId);

    expect(spy).not.toHaveBeenCalled();
    spy.mockRestore();
  });
});

describe('formatRecentMessages', () => {
  it('escapes markup so message text cannot forge context items', () => {
    const rendered = formatRecentMessages([
      {
        content: '<script>alert(1)</script> & "quoted"',
        createdAt: new Date('2026-01-15T08:00:00.000Z'),
        createdAtIso: '2026-01-15T08:00:00.000000Z',
        id: 'msg-1',
        role: 'user',
        sourceId: 'topic-1',
      },
    ]);

    expect(rendered).toContain('&lt;script&gt;alert(1)&lt;/script&gt; &amp; "quoted"');
    expect(rendered).not.toContain('<script>');
    expect(rendered).toContain('count="1"');
  });
});

/** Stores the cursor a previous round would have left in `metadata.material`. */
const storeMaterial = async (
  db: LobeChatDatabase,
  userId: string,
  material: Record<string, unknown>,
) => {
  await db.delete(userPersonalityProfiles).where(eq(userPersonalityProfiles.userId, userId));
  await db.insert(userPersonalityProfiles).values({
    document: {
      bigFive: { domains: [], facets: [] },
      conclusion: 'stored',
      mbti: { dimensions: [], type: 'XXXX' },
    },
    metadata: { material },
    userId,
    version: 1,
  });
};

/** `count` messages one second apart, alternating roles, on their own topic. */
const insertSequence = async (
  db: LobeChatDatabase,
  userId: string,
  params: { count: number; idPrefix: string; startAt: Date; topicId: string },
) => {
  await db
    .insert(topics)
    .values({ id: params.topicId, title: 'sequence', userId })
    .onConflictDoNothing();

  const rows: MessageRow[] = Array.from({ length: params.count }, (_, index) => ({
    content: `message ${params.idPrefix} ${index}`,
    createdAt: new Date(params.startAt.getTime() + index * 1000),
    id: `${params.idPrefix}-${String(index).padStart(4, '0')}`,
    role: index % 2 === 0 ? 'user' : 'assistant',
    topicId: params.topicId,
    userId,
  }));
  await insertMessages(db, rows);

  return rows;
};

describe('listUnprocessedUserMessages', () => {
  it('reads only the messages after the stored cursor', async () => {
    const userId = 'personality-cursor-incremental';
    const db = await setupUser(userId);
    const rows = await insertSequence(db, userId, {
      count: 5,
      idPrefix: 'inc',
      startAt: new Date('2026-01-15T08:00:00.000Z'),
      topicId: 'personality-cursor-incremental-topic',
    });

    const first = await collectPersonalityExtractionMaterial(db, userId);
    expect(first?.messageIds).toEqual(rows.map((row) => row.id));

    // What the persisted round leaves behind: the newest message it actually included.
    await storeMaterial(db, userId, {
      count: first!.messageIds.length,
      cursorAt: first!.sessionDate,
      cursorId: first!.messageIds.at(-1),
      lastRunAt: first!.collectedAt,
    });

    await db.insert(messages).values({
      content: '这周我把边界先写清楚，再开工。',
      createdAt: new Date('2026-01-15T09:00:00.000Z'),
      id: 'inc-new',
      role: 'user',
      topicId: 'personality-cursor-incremental-topic',
      userId,
    });

    const second = await collectPersonalityExtractionMaterial(db, userId);

    // The consumed messages are not sent to the model a second time: the round is exactly the one
    // message that arrived after the cursor.
    expect(second?.messageIds).toEqual(['inc-new']);
    expect(second?.userMessageCount).toBe(1);
    expect(second?.sessionDate).toBe('2026-01-15T09:00:00.000000Z');
    expect(parseRenderedMessages(second!.recentMessages!).map((item) => item.id)).toEqual([
      'inc-new',
    ]);
    for (const row of rows) {
      expect(second!.recentMessages).not.toContain(row.id);
    }
  });

  it('reads a legacy window watermark as a cursor instead of replaying history', async () => {
    const userId = 'personality-cursor-legacy';
    const db = await setupUser(userId);
    const rows = await insertSequence(db, userId, {
      count: 6,
      idPrefix: 'leg',
      startAt: new Date('2026-01-15T08:00:00.000Z'),
      topicId: 'personality-cursor-legacy-topic',
    });

    // A row written before the cursor existed: it names the newest message of its own window.
    await storeMaterial(db, userId, {
      count: 5,
      newestMessageAt: rows[4].createdAt.toISOString(),
      newestMessageId: rows[4].id,
    });

    const material = await collectPersonalityExtractionMaterial(db, userId);

    expect(material?.messageIds).toEqual([rows[5].id]);
  });

  it('recovers a cursor that has an id but no timestamp instead of replaying history', async () => {
    const userId = 'personality-cursor-legacy-id-only';
    const db = await setupUser(userId);
    const rows = await insertSequence(db, userId, {
      count: 6,
      idPrefix: 'legid',
      startAt: new Date('2026-01-15T08:00:00.000Z'),
      topicId: 'personality-cursor-legacy-id-only-topic',
    });

    // A row written by a build that stored the id without its timestamp: an id alone cannot bound
    // the read, so the message's own `createdAt` has to be looked up.
    await storeMaterial(db, userId, { count: 3, cursorId: rows[2].id });

    const material = await collectPersonalityExtractionMaterial(db, userId);

    expect(material?.messageIds).toEqual(rows.slice(3).map((row) => row.id));
  });

  it('logs a cursor whose message is gone instead of replaying silently', async () => {
    const userId = 'personality-cursor-legacy-missing';
    const db = await setupUser(userId);
    const rows = await insertSequence(db, userId, {
      count: 3,
      idPrefix: 'legmiss',
      startAt: new Date('2026-01-15T08:00:00.000Z'),
      topicId: 'personality-cursor-legacy-missing-topic',
    });
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});

    await storeMaterial(db, userId, { count: 3, cursorId: 'legmiss-deleted' });

    const material = await collectPersonalityExtractionMaterial(db, userId);

    // Nothing can bound the read any more, so the history is read again — visibly, not silently.
    expect(material?.messageIds).toEqual(rows.map((row) => row.id));
    expect(warn).toHaveBeenCalledWith(
      '[personality-extraction] material cursor names an unknown message',
      { cursorId: 'legmiss-deleted' },
    );
    warn.mockRestore();
  });

  it('catches up a backlog oldest-first without dropping or repeating a message', async () => {
    const userId = 'personality-cursor-backlog';
    const db = await setupUser(userId);
    const rows = await insertSequence(db, userId, {
      count: 251,
      idPrefix: 'blg',
      startAt: new Date('2026-01-15T08:00:00.000Z'),
      topicId: 'personality-cursor-backlog-topic',
    });

    // The first row was consumed by an earlier round; 250 messages are waiting behind it.
    await storeMaterial(db, userId, {
      count: 1,
      cursorAt: rows[0].createdAt.toISOString(),
      cursorId: rows[0].id,
      // The round that wrote it started collecting just after the message it consumed.
      lastRunAt: new Date('2026-01-15T08:00:00.500Z').toISOString(),
    });

    const first = await collectPersonalityExtractionMaterial(db, userId);
    expect(first?.messageIds).toEqual(rows.slice(1, 201).map((row) => row.id));

    await storeMaterial(db, userId, {
      count: first!.messageIds.length,
      cursorAt: first!.sessionDate,
      cursorId: first!.messageIds.at(-1),
      lastRunAt: first!.collectedAt,
    });

    const second = await collectPersonalityExtractionMaterial(db, userId);
    expect(second?.messageIds).toEqual(rows.slice(201).map((row) => row.id));

    // No message is lost and none is read twice.
    const seen = [...first!.messageIds, ...second!.messageIds];
    expect(new Set(seen).size).toBe(250);
    expect(seen).toEqual(rows.slice(1).map((row) => row.id));

    await storeMaterial(db, userId, {
      count: second!.messageIds.length,
      cursorAt: second!.sessionDate,
      cursorId: second!.messageIds.at(-1),
      lastRunAt: second!.collectedAt,
    });
    await expect(collectPersonalityExtractionMaterial(db, userId)).resolves.toBeNull();
  });

  it('pages within one millisecond without repeating or skipping any message', async () => {
    const userId = 'personality-cursor-microseconds';
    const db = await setupUser(userId);
    const topicId = 'personality-cursor-microseconds-topic';
    await db.insert(topics).values({ id: topicId, title: 'microseconds', userId });

    const rows = Array.from({ length: 201 }, (_, index) => ({
      content: `microsecond message ${index}`,
      createdAt: sql`${`2026-01-15T08:00:00.${String(123100 + index).padStart(6, '0')}Z`}::timestamptz`,
      id: `personality-micro-${String(index).padStart(3, '0')}`,
      role: 'user' as const,
      topicId,
      userId,
    }));
    for (let index = 0; index < rows.length; index += 200) {
      await db.insert(messages).values(rows.slice(index, index + 200));
    }

    const first = await collectPersonalityExtractionMaterial(db, userId);
    expect(first?.messageIds).toEqual(rows.slice(0, 200).map((row) => row.id));
    expect(first?.sessionDate).toBe('2026-01-15T08:00:00.123299Z');

    await storeMaterial(db, userId, {
      count: first!.messageIds.length,
      cursorAt: first!.sessionDate,
      cursorId: first!.messageIds.at(-1),
      lastRunAt: first!.collectedAt,
    });

    const second = await collectPersonalityExtractionMaterial(db, userId);
    expect(second?.messageIds).toEqual([rows[200].id]);
    expect(second?.sessionDate).toBe('2026-01-15T08:00:00.123300Z');

    await storeMaterial(db, userId, {
      count: second!.messageIds.length,
      cursorAt: second!.sessionDate,
      cursorId: second!.messageIds.at(-1),
      lastRunAt: second!.collectedAt,
    });
    await expect(collectPersonalityExtractionMaterial(db, userId)).resolves.toBeNull();
  });

  it('picks up a message written during the round that sorts behind the cursor', async () => {
    const userId = 'personality-cursor-late';
    const db = await setupUser(userId);
    const topicId = 'personality-cursor-late-topic';
    await db.insert(topics).values({ id: topicId, title: 'late', userId });
    await insertMessages(db, [
      {
        content: 'read by the round that started at 09:00:00.000',
        createdAt: new Date('2026-01-15T09:00:00.100Z'),
        id: 'late-included',
        role: 'user',
        topicId,
        userId,
      },
      {
        content: 'the late arrival the cursor would have swallowed',
        createdAt: new Date('2026-01-15T09:00:00.150Z'),
        id: 'late-arrival',
        role: 'user',
        topicId,
        userId,
      },
      {
        content: 'the newest message that round included',
        createdAt: new Date('2026-01-15T09:00:00.200Z'),
        id: 'late-cursor',
        role: 'user',
        topicId,
        userId,
      },
      {
        content: 'a plainly newer turn',
        createdAt: new Date('2026-01-15T09:00:05.000Z'),
        id: 'late-newer',
        role: 'user',
        topicId,
        userId,
      },
    ]);

    // The round started collecting at 09:00:00.000 and its newest included message is
    // 09:00:00.200, so `late-arrival` sorts behind the cursor while still being material that
    // round could not have been expected to include: `createdAt > lastRunAt` has to read it.
    //
    // A cursor whose stamp sits *before* the messages it names — what a build that stamped the
    // round's start, or a writer whose clock lags, leaves behind — therefore re-reads them
    // (`late-included`, `late-cursor`). A round stamps `lastRunAt` after its own queries, so this
    // window is never created by the current build; it costs a bounded overlap and never a lost row.
    // Nothing stays unprocessed afterwards: once the cursor moves past them, both are gone.
    await storeMaterial(db, userId, {
      count: 3,
      cursorAt: '2026-01-15T09:00:00.200Z',
      cursorId: 'late-cursor',
      lastRunAt: '2026-01-15T09:00:00.000Z',
    });

    const material = await collectPersonalityExtractionMaterial(db, userId);
    expect(material?.messageIds).toEqual([
      'late-included',
      'late-arrival',
      'late-cursor',
      'late-newer',
    ]);

    // The next round stores the cursor it reached; the late message is not sent again.
    await storeMaterial(db, userId, {
      count: 4,
      cursorAt: '2026-01-15T09:00:05.000Z',
      cursorId: 'late-newer',
      lastRunAt: '2026-01-15T09:00:05.100Z',
    });
    await expect(collectPersonalityExtractionMaterial(db, userId)).resolves.toBeNull();
  });
});

describe('hasUnprocessedPersonalityMessages', () => {
  it('reports a profile that has never read anything as having new material', async () => {
    const userId = 'personality-unprocessed-first';
    const db = await setupUser(userId);
    await insertSequence(db, userId, {
      count: 1,
      idPrefix: 'up-first',
      startAt: new Date('2026-01-15T08:00:00.000Z'),
      topicId: 'personality-unprocessed-first-topic',
    });

    await expect(hasUnprocessedPersonalityMessages(db, userId)).resolves.toBe(true);
  });

  it('reports nothing to read when the cursor covers the conversation', async () => {
    const userId = 'personality-unprocessed-consumed';
    const db = await setupUser(userId);
    const rows = await insertSequence(db, userId, {
      count: 3,
      idPrefix: 'up-done',
      startAt: new Date('2026-01-15T08:00:00.000Z'),
      topicId: 'personality-unprocessed-consumed-topic',
    });
    await storeMaterial(db, userId, {
      count: 3,
      cursorAt: rows[2].createdAt.toISOString(),
      cursorId: rows[2].id,
      lastRunAt: new Date('2026-01-15T08:00:10.000Z').toISOString(),
    });

    await expect(hasUnprocessedPersonalityMessages(db, userId)).resolves.toBe(false);
  });

  it('reports a newer message as unprocessed', async () => {
    const userId = 'personality-unprocessed-newer';
    const db = await setupUser(userId);
    const rows = await insertSequence(db, userId, {
      count: 4,
      idPrefix: 'up-newer',
      startAt: new Date('2026-01-15T08:00:00.000Z'),
      topicId: 'personality-unprocessed-newer-topic',
    });
    await storeMaterial(db, userId, {
      count: 3,
      cursorAt: rows[2].createdAt.toISOString(),
      cursorId: rows[2].id,
      lastRunAt: new Date('2026-01-15T08:00:10.000Z').toISOString(),
    });

    await expect(hasUnprocessedPersonalityMessages(db, userId)).resolves.toBe(true);
  });

  it('ignores eval dialogue, empty rows and other users', async () => {
    const userId = 'personality-unprocessed-scope';
    const db = await setupUser(userId);
    const topicId = 'personality-unprocessed-scope-topic';
    await storeMaterial(db, userId, {
      count: 1,
      cursorAt: '2026-01-15T08:00:00.000Z',
      cursorId: 'scoped-1',
      lastRunAt: '2026-01-15T08:00:00.000Z',
    });
    await db.insert(topics).values([
      { id: topicId, title: 'scoped', userId },
      { id: `${topicId}-eval`, title: 'eval', trigger: 'eval', userId },
    ]);
    await insertMessages(db, [
      {
        content: 'eval turn',
        createdAt: new Date('2026-01-15T09:00:00.000Z'),
        id: 'scoped-eval',
        role: 'user',
        topicId: `${topicId}-eval`,
        userId,
      },
      {
        content: '   ',
        createdAt: new Date('2026-01-15T09:00:01.000Z'),
        id: 'scoped-empty',
        role: 'user',
        topicId,
        userId,
      },
    ]);

    await expect(hasUnprocessedPersonalityMessages(db, userId)).resolves.toBe(false);
  });
});
