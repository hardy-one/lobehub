// @vitest-environment node
import { eq } from 'drizzle-orm';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { getTestDB } from '@/database/core/getTestDB';
import { messages, topics, users } from '@/database/schemas';

import {
  collectPersonalityExtractionMaterial,
  formatRecentMessages,
  listRecentUserMessages,
} from '../retrieval';

const configService = await import('@/server/globalConfig/parseMemoryExtractionConfig');

const setupUser = async (userId: string) => {
  const db = await getTestDB();
  await db.delete(users).where(eq(users.id, userId));
  await db.insert(users).values({ id: userId });
  return db;
};

describe('collectPersonalityExtractionMaterial', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
      agentLayerExtractor: { contextLimit: undefined },
    } as any);
  });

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
