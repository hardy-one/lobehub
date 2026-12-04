import { eq } from 'drizzle-orm';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';

import { uuid } from '@/utils/uuid';

import { getTestDB } from '../../../core/getTestDB';
import { documents, files, messages, messagesFiles, topics, users } from '../../../schemas';
import type { LobeChatDatabase } from '../../../type';
import { MessageModel } from '../../message';

const serverDB: LobeChatDatabase = await getTestDB();

const userId = 'message-file-content-projection-test';
const messageModel = new MessageModel(serverDB, userId);

const content = 'attachment body '.repeat(200);

interface Seed {
  fileId: string;
  messageId: string;
  topicId: string;
}

const seedAttachment = async (): Promise<Seed> => {
  const fileId = uuid();
  const messageId = uuid();
  const topicId = uuid();

  await serverDB.transaction(async (trx) => {
    await trx.insert(topics).values({ id: topicId, userId });
    await trx.insert(files).values({
      fileType: 'text/plain',
      id: fileId,
      name: 'note.txt',
      size: content.length,
      url: 'note.txt',
      userId,
    });
    await trx.insert(documents).values({
      content,
      fileId,
      fileType: 'text/plain',
      metadata: { originalCharCount: 5000 },
      source: 'note.txt',
      sourceType: 'file',
      totalCharCount: content.length,
      totalLineCount: 1,
      userId,
    });
    await trx.insert(messages).values({
      content: 'Message with an attachment',
      createdAt: new Date('2024-01-01'),
      id: messageId,
      role: 'user',
      topicId,
      userId,
    });
    await trx.insert(messagesFiles).values({ fileId, messageId, userId });
  });

  return { fileId, messageId, topicId };
};

beforeEach(async () => {
  await serverDB.transaction(async (trx) => {
    await trx.delete(users).where(eq(users.id, userId));
    await trx.insert(users).values({ id: userId });
  });
});

afterEach(async () => {
  await serverDB.delete(users).where(eq(users.id, userId));
});

describe('message attachment content projection', () => {
  it('keeps text for model-context readers when includeFileContent is omitted', async () => {
    const { fileId, topicId } = await seedAttachment();

    const result = await messageModel.query({ topicId });

    expect(result[0].fileList).toHaveLength(1);
    expect(result[0].fileList![0]).toMatchObject({ content, id: fileId, originalCharCount: 5000 });
  });

  it('returns metadata only when includeFileContent is false', async () => {
    const { fileId, topicId } = await seedAttachment();

    const result = await messageModel.query({ includeFileContent: false, topicId });

    expect(result[0].fileList).toHaveLength(1);
    expect(result[0].fileList![0]).not.toHaveProperty('content');
    expect(result[0].fileList![0]).toMatchObject({ id: fileId, originalCharCount: 5000 });
  });

  it('applies the same projection to round-cursor pages', async () => {
    const { fileId, topicId } = await seedAttachment();

    const metadataOnly = await messageModel.queryTopicMessagesByCursor({
      includeFileContent: false,
      topicId,
    });

    expect(metadataOnly.messages[0].fileList![0]).not.toHaveProperty('content');
    expect(metadataOnly.messages[0].fileList![0]).toMatchObject({
      id: fileId,
      originalCharCount: 5000,
    });

    const withContent = await messageModel.queryTopicMessagesByCursor({
      includeFileContent: true,
      topicId,
    });

    expect(withContent.messages[0].fileList![0].content).toBe(content);
  });
});
