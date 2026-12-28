// @vitest-environment node
import { type LobeChatDatabase } from '@lobechat/database';
import { topics } from '@lobechat/database/schemas';
import { getTestDB } from '@lobechat/database/test-utils';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { cleanupTestUser, createTestUser } from '../__tests__/integration/setup';

let testDB: LobeChatDatabase;
vi.mock('@/database/core/db-adaptor', () => ({
  getServerDB: vi.fn(function () {
    return testDB;
  }),
}));

const { topicRouter } = await import('./index');

describe('topic.queryTopics excludeTriggers', () => {
  let userId: string;
  const caller = () => topicRouter.createCaller({ userId } as any);

  beforeEach(async () => {
    testDB = await getTestDB();
    userId = await createTestUser(testDB);
  });

  afterEach(async () => {
    await cleanupTestUser(testDB, userId);
  });

  it('excludes verify sessions before the page limit while keeping them visible without the filter', async () => {
    await testDB.insert(topics).values([
      ...Array.from({ length: 200 }, (_, index) => ({
        id: `verify-${index}`,
        status: 'unread' as const,
        trigger: 'verify',
        updatedAt: new Date(Date.UTC(2026, 0, 1, 0, 0, index + 1)),
        userId,
      })),
      {
        id: 'unread-real',
        status: 'unread' as const,
        trigger: 'chat',
        updatedAt: new Date(Date.UTC(2025, 0, 1)),
        userId,
      },
    ]);

    const inbox = await caller().queryTopics({
      excludeTriggers: ['verify'],
      statuses: ['unread'],
      withLastMessage: true,
    });
    expect(inbox.map((t) => t.id)).toEqual(['unread-real']);

    // Other callers keep their current behavior: verify rows still fill the page.
    const unfiltered = await caller().queryTopics({ statuses: ['unread'] });
    expect(unfiltered).toHaveLength(200);
    expect(unfiltered.some((t) => t.id === 'unread-real')).toBe(false);
    expect(unfiltered.every((t) => t.trigger === 'verify')).toBe(true);
  });
});
