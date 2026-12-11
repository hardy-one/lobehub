// @vitest-environment node
import { eq } from 'drizzle-orm';
import { describe, expect, it, vi } from 'vitest';

import { getTestDB } from '@/database/core/getTestDB';
import { messages, topics, userPersonalityProfiles, users } from '@/database/schemas';
import type { LobeChatDatabase } from '@/database/type';

import { countTokens, trimTextToTokenLimitAtSentenceBoundary } from '../../extract/embeddings';
import {
  collectPersonalityExtractionMaterial,
  formatRecentMessages,
  getLatestPersonalityMessage,
  isPersonalityMaterialConsumed,
  listRecentUserMessages,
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
      sessionDate: '2026-01-15T08:00:05.000Z',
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

    await expect(listRecentUserMessages(db, userId)).resolves.toEqual([]);
  });

  it('keeps only the newest 1000 candidate messages', async () => {
    const userId = 'personality-retrieval-cap';
    const db = await setupUser(userId);
    const topicId = 'personality-retrieval-cap-topic';
    await db.insert(topics).values({ id: topicId, title: 'long history', userId });

    const rows: MessageRow[] = Array.from({ length: 1001 }, (_, index) => ({
      content: `candidate message ${index}`,
      createdAt: new Date(Date.UTC(2026, 0, 1) + index * 1000),
      id: `personality-cap-${String(index).padStart(4, '0')}`,
      role: index % 2 === 0 ? 'user' : 'assistant',
      topicId,
      userId,
    }));
    await insertMessages(db, rows);

    const material = await collectPersonalityExtractionMaterial(db, userId);

    expect(material?.messageIds).toHaveLength(1000);
    expect(material?.messageIds).not.toContain(rows[0].id);
    expect(material?.messageIds).toEqual(rows.slice(1).map((row) => row.id));
    expect(material?.messageIds.at(-1)).toBe(rows[1000].id);
  });

  it('drops the oldest material when the rendered block exceeds 200K tokens', async () => {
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

    // The kept window is the newest contiguous suffix: nothing old survives, nothing new is lost.
    expect(material!.messageIds.length).toBeGreaterThan(0);
    expect(material!.messageIds.length).toBeLessThan(rows.length);
    expect(material!.messageIds).toEqual(
      rows.slice(-material!.messageIds.length).map((row) => row.id),
    );
    expect(material!.messageIds).not.toContain(rows[0].id);
    expect(material!.messageIds).toContain(rows.at(-1)!.id);

    const parsed = parseRenderedMessages(material!.recentMessages!);
    expect(parsed.at(-1)!.content).toBe(rows.at(-1)!.content);

    // The oldest kept message is the one the budget cut, and its kept tail starts at a sentence end.
    const first = parsed[0];
    const firstOriginal = rows
      .map((row) => row.content)
      .find((content) => content.trimEnd().endsWith(first.content));
    expect(firstOriginal).toBeTruthy();
    const cut = firstOriginal!.trimEnd().length - first.content.length;
    if (cut > 0) {
      expect(firstOriginal!.slice(0, cut).trimEnd().endsWith('.')).toBe(true);
      expect(first.content.startsWith('Message ')).toBe(true);
    }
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

describe('getLatestPersonalityMessage', () => {
  it('returns null when the user has no conversation', async () => {
    const userId = 'personality-latest-empty';
    const db = await setupUser(userId);

    await expect(getLatestPersonalityMessage(db, userId)).resolves.toBeNull();
  });

  it('reads one row: the newest user or assistant message, eval topics excluded', async () => {
    const userId = 'personality-latest-row';
    const db = await setupUser(userId);
    await db.insert(topics).values([
      { id: 'personality-latest-topic', title: 'planning', userId },
      { id: 'personality-latest-eval', title: 'eval', trigger: 'eval', userId },
    ]);
    await insertMessages(db, [
      {
        content: 'older user turn',
        createdAt: new Date('2026-01-15T08:00:00.000Z'),
        id: 'personality-latest-1',
        role: 'user',
        topicId: 'personality-latest-topic',
        userId,
      },
      {
        content: 'newest real turn',
        createdAt: new Date('2026-01-15T08:00:05.000Z'),
        id: 'personality-latest-2',
        role: 'assistant',
        topicId: 'personality-latest-topic',
        userId,
      },
      {
        content: 'eval turn that must never be the watermark',
        createdAt: new Date('2026-01-15T09:00:00.000Z'),
        id: 'personality-latest-eval-1',
        role: 'user',
        topicId: 'personality-latest-eval',
        userId,
      },
    ]);

    const latest = await getLatestPersonalityMessage(db, userId);

    expect(latest).toMatchObject({
      createdAt: new Date('2026-01-15T08:00:05.000Z'),
      id: 'personality-latest-2',
      role: 'assistant',
      sourceId: 'personality-latest-topic',
    });
  });
});

describe('isPersonalityMaterialConsumed', () => {
  /** Stores the metadata a previous revision would carry. */
  const storeWatermark = async (
    db: LobeChatDatabase,
    userId: string,
    material: Record<string, unknown> | undefined,
  ) => {
    await db.delete(userPersonalityProfiles).where(eq(userPersonalityProfiles.userId, userId));
    await db.insert(userPersonalityProfiles).values({
      document: {
        bigFive: { domains: [], facets: [] },
        conclusion: 'stored',
        mbti: { dimensions: [], type: 'XXXX' },
      },
      metadata: material ? { material } : {},
      userId,
      version: 1,
    });
  };

  it('lets a first revision run because it has no watermark', async () => {
    const userId = 'personality-consumed-first';
    const db = await setupUser(userId);

    await expect(isPersonalityMaterialConsumed(db, userId)).resolves.toBe(false);
  });

  it('reports a window whose newest message is the stored one as consumed', async () => {
    const userId = 'personality-consumed-same';
    const db = await setupUser(userId);
    const topicId = 'personality-consumed-topic';
    await db.insert(topics).values({ id: topicId, title: 'planning', userId });
    await insertMessages(db, [
      {
        content: 'one turn',
        createdAt: new Date('2026-01-15T08:00:00.000Z'),
        id: 'personality-consumed-1',
        role: 'user',
        topicId,
        userId,
      },
    ]);
    await storeWatermark(db, userId, {
      count: 1,
      newestMessageAt: '2026-01-15T08:00:00.000Z',
      newestMessageId: 'personality-consumed-1',
    });

    await expect(isPersonalityMaterialConsumed(db, userId)).resolves.toBe(true);
  });

  it('lets a round run when a newer message arrived after the stored window', async () => {
    const userId = 'personality-consumed-newer';
    const db = await setupUser(userId);
    const topicId = 'personality-consumed-newer-topic';
    await db.insert(topics).values({ id: topicId, title: 'planning', userId });
    await insertMessages(db, [
      {
        content: 'one turn',
        createdAt: new Date('2026-01-15T08:00:00.000Z'),
        id: 'personality-consumed-2',
        role: 'user',
        topicId,
        userId,
      },
      {
        content: 'a later turn',
        createdAt: new Date('2026-01-16T08:00:00.000Z'),
        id: 'personality-consumed-3',
        role: 'user',
        topicId,
        userId,
      },
    ]);
    await storeWatermark(db, userId, {
      count: 1,
      newestMessageAt: '2026-01-15T08:00:00.000Z',
      newestMessageId: 'personality-consumed-2',
    });

    await expect(isPersonalityMaterialConsumed(db, userId)).resolves.toBe(false);
  });

  it('lets a round run when no message can be read at all', async () => {
    const userId = 'personality-consumed-norows';
    const db = await setupUser(userId);
    await storeWatermark(db, userId, {
      count: 1,
      newestMessageAt: '2026-01-15T08:00:00.000Z',
      newestMessageId: 'personality-consumed-missing',
    });

    await expect(isPersonalityMaterialConsumed(db, userId)).resolves.toBe(false);
  });
});
