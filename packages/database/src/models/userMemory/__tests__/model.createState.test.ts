// @vitest-environment node
import { LayersEnum, TypesEnum } from '@lobechat/types';
import { eq } from 'drizzle-orm';
import { beforeEach, describe, expect, it } from 'vitest';

import { getTestDB } from '../../../core/getTestDB';
import {
  userMemories,
  userMemoriesIdentities,
  userMemoriesPreferences,
  users,
} from '../../../schemas';
import type { LobeChatDatabase } from '../../../type';
import { UserMemoryModel } from '../model';

const userId = 'memory-create-state-user';

let memoryModel: UserMemoryModel;
const serverDB: LobeChatDatabase = await getTestDB();

beforeEach(async () => {
  await serverDB.delete(userMemoriesIdentities);
  await serverDB.delete(userMemoriesPreferences);
  await serverDB.delete(userMemories);
  await serverDB.delete(users);

  await serverDB.insert(users).values([{ id: userId }]);
  memoryModel = new UserMemoryModel(serverDB, userId);
});

/**
 * 落库级回归：门的 `supersede` 判给候选条目 state='hypothesis' 时，新建路径必须把这个值真正写进
 * user_memories.state 列，而不是只放进 metadata 后再补一次 updateLifecycle。
 */
describe('新建路径落库 state 列', () => {
  it('createPreferenceMemory 写入并查回 state = hypothesis', async () => {
    const { memory, preference } = await memoryModel.createPreferenceMemory({
      capturedAt: new Date('2026-01-01T00:00:00.000Z'),
      details: 'hypothesis preference details',
      memoryLayer: LayersEnum.Preference,
      memoryType: TypesEnum.Preference,
      preference: {
        capturedAt: new Date('2026-01-01T00:00:00.000Z'),
        conclusionDirectives: 'Prefer concise responses',
        metadata: { state: 'hypothesis' },
      },
      state: 'hypothesis',
      summary: 'hypothesis preference',
      title: 'preference state gate test',
    });

    // 直接从表里按 id 查回，确认写入的是 state 列而不是仅 metadata。
    const [row] = await serverDB
      .select({ id: userMemories.id, state: userMemories.state })
      .from(userMemories)
      .where(eq(userMemories.id, memory.id));

    expect(preference.userMemoryId).toBe(memory.id);
    expect(row.state).toBe('hypothesis');
    expect(memory.state).toBe('hypothesis');
  });

  it('addIdentityEntry 写入并查回 state = hypothesis', async () => {
    const { identityId, userMemoryId } = await memoryModel.addIdentityEntry({
      base: {
        capturedAt: new Date('2026-01-01T00:00:00.000Z'),
        details: 'hypothesis identity details',
        memoryCategory: 'people',
        memoryLayer: LayersEnum.Identity,
        memoryType: TypesEnum.People,
        metadata: { state: 'hypothesis' },
        state: 'hypothesis',
        summary: 'hypothesis identity',
        title: 'identity state gate test',
      },
      identity: {
        capturedAt: new Date('2026-01-01T00:00:00.000Z'),
        description: 'A gated identity',
      },
    });

    const [row] = await serverDB
      .select({ id: userMemories.id, state: userMemories.state })
      .from(userMemories)
      .where(eq(userMemories.id, userMemoryId));

    const [identity] = await serverDB
      .select({ id: userMemoriesIdentities.id, userId: userMemoriesIdentities.userId })
      .from(userMemoriesIdentities)
      .where(eq(userMemoriesIdentities.id, identityId));

    expect(identity.userId).toBe(userId);
    expect(row.state).toBe('hypothesis');
  });
});
