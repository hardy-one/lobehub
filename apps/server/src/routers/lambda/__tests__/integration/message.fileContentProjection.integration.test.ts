// @vitest-environment node
import { type LobeChatDatabase } from '@lobechat/database';
import {
  agents,
  agentsToSessions,
  documents,
  files,
  messagesFiles,
  sessions,
  topics,
} from '@lobechat/database/schemas';
import { getTestDB } from '@lobechat/database/test-utils';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { messageRouter } from '../../message';
import { cleanupTestUser, createTestContext, createTestUser } from './setup';

// Mock FileService to avoid S3 initialization issues in tests.
vi.mock('@/server/services/file', () => ({
  FileService: vi.fn().mockImplementation(function () {
    return {
      deleteFile: vi.fn().mockResolvedValue(undefined),
      deleteFiles: vi.fn().mockResolvedValue(undefined),
      getFileAccessUrl: vi.fn().mockResolvedValue('mock-url'),
      getFullFileUrl: vi.fn().mockResolvedValue('mock-url'),
    };
  }),
}));

let testDB: LobeChatDatabase;
vi.mock('@/database/core/db-adaptor', () => ({
  getServerDB: vi.fn(function () {
    return testDB;
  }),
}));

/**
 * Which read surfaces get attachment text.
 *
 * Display lists (`message.getMessages` / `message.getMessagesByCursor`) must
 * omit `fileList[].content` by default and only return it when a caller that
 * assembles a model context opts in with `includeFileContent: true`.
 */
describe('message attachment content projection (router)', () => {
  let serverDB: LobeChatDatabase;
  let userId: string;
  let sessionId: string;
  let topicId: string;

  beforeEach(async () => {
    serverDB = await getTestDB();
    testDB = serverDB;
    userId = await createTestUser(serverDB);

    const [agent] = await serverDB
      .insert(agents)
      .values({ title: 'Attachment Agent', userId })
      .returning();
    const [session] = await serverDB.insert(sessions).values({ type: 'agent', userId }).returning();
    sessionId = session.id;

    await serverDB.insert(agentsToSessions).values({
      agentId: agent.id,
      sessionId,
      userId,
    });

    const [topic] = await serverDB
      .insert(topics)
      .values({ sessionId, title: 'Attachment Topic', userId })
      .returning();
    topicId = topic.id;
  });

  afterEach(async () => {
    await cleanupTestUser(serverDB, userId);
  });

  it('defaults to metadata and returns text only on opt-in', async () => {
    const caller = messageRouter.createCaller(createTestContext(userId));
    const content = 'attachment body '.repeat(200);

    const message = await caller.createMessage({
      content: 'Message with an attachment',
      role: 'user',
      sessionId,
      topicId,
    });

    const [file] = await serverDB
      .insert(files)
      .values({
        fileType: 'text/plain',
        name: 'note.txt',
        size: content.length,
        url: 'note.txt',
        userId,
      })
      .returning();
    await serverDB.insert(documents).values({
      content,
      fileId: file.id,
      fileType: 'text/plain',
      metadata: { originalCharCount: 5000 },
      source: 'note.txt',
      sourceType: 'file',
      totalCharCount: content.length,
      totalLineCount: 1,
      userId,
    });
    await serverDB.insert(messagesFiles).values({ fileId: file.id, messageId: message.id, userId });

    const defaultList = await caller.getMessages({ topicId });
    expect(defaultList[0].fileList![0]).not.toHaveProperty('content');
    expect(defaultList[0].fileList![0]).toMatchObject({ id: file.id, originalCharCount: 5000 });

    const defaultCursorPage = await caller.getMessagesByCursor({ topicId });
    expect(defaultCursorPage.messages[0].fileList![0]).not.toHaveProperty('content');
    expect(defaultCursorPage.messages[0].fileList![0].originalCharCount).toBe(5000);

    const withContent = await caller.getMessages({ includeFileContent: true, topicId });
    expect(withContent[0].fileList![0].content).toBe(content);

    const cursorWithContent = await caller.getMessagesByCursor({
      includeFileContent: true,
      topicId,
    });
    expect(cursorWithContent.messages[0].fileList![0].content).toBe(content);
  });
});
