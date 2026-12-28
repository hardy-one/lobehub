// `aiModel.test.ts` stays under the 1200-line limit; the SDK-metadata cases that
// `batchUpdateAiModels` grew live here.
import { eq } from 'drizzle-orm';
import type { AiProviderModelListItem } from 'model-bank';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { getTestDB } from '../../core/getTestDB';
import { aiModels, users, workspaces } from '../../schemas';
import type { LobeChatDatabase } from '../../type';
import { AiModelModel } from '../aiModel';

vi.mock('@lobechat/business-model-bank/model-config', () => ({
  loadModels: vi.fn().mockResolvedValue([
    { id: 'gpt-4', providerId: 'openai', type: 'chat' },
    { id: 'dall-e-3', providerId: 'openai', type: 'image' },
  ]),
}));

const serverDB: LobeChatDatabase = await getTestDB();

const userId = 'ai-model-sdk-test-user-id';
const otherUserId = 'ai-model-sdk-test-user-2';
const workspaceId = 'ai-model-sdk-test-workspace-id';
const aiProviderModel = new AiModelModel(serverDB, userId);
const workspaceAiModelModel = new AiModelModel(serverDB, userId, workspaceId);

beforeEach(async () => {
  await serverDB.delete(users);
  await serverDB.insert(users).values([{ id: userId }, { id: otherUserId }]);
  await serverDB.insert(workspaces).values({
    id: workspaceId,
    name: 'Model SDK Test Workspace',
    primaryOwnerId: userId,
    slug: workspaceId,
  });
});

afterEach(async () => {
  await serverDB.delete(users).where(eq(users.id, userId));
  await serverDB.delete(aiModels).where(eq(aiModels.userId, userId));
});

describe('AiModelModel SDK metadata', () => {
  it('persists SDK metadata and refreshes it without overwriting a user protocol override', async () => {
    const providerId = 'sdk-provider';
    const id = 'same-model';
    await aiProviderModel.batchUpdateAiModels(providerId, [
      { enabled: false, id, source: 'remote', sdkType: 'anthropic', type: 'chat' },
    ]);
    expect((await aiProviderModel.getModelListByProviderId(providerId))[0].sdkType).toBe(
      'anthropic',
    );
    await aiProviderModel.update(id, providerId, { config: { sdkType: 'google' } });
    await aiProviderModel.batchUpdateAiModels(providerId, [
      { enabled: false, id, source: 'remote', sdkType: 'openai', type: 'chat' },
    ]);
    const stored = await aiProviderModel.findByIdAndProvider(id, providerId);
    expect(stored?.settings?.sdkType).toBe('openai');
    expect(stored?.config).toMatchObject({ sdkType: 'google' });
    expect((await aiProviderModel.getModelListByProviderId(providerId))[0].sdkType).toBe('google');
    await aiProviderModel.batchUpdateAiModels(providerId, [
      { enabled: false, id, source: 'remote', type: 'chat' },
    ]);
    expect((await aiProviderModel.findByIdAndProvider(id, providerId))?.settings?.sdkType).toBe(
      'openai',
    );
  });

  it('keeps SDK metadata isolated by user, workspace and provider', async () => {
    const row = {
      enabled: false,
      id: 'same-model',
      source: 'remote' as const,
      type: 'chat' as const,
    };
    const otherUser = new AiModelModel(serverDB, otherUserId);
    await aiProviderModel.batchUpdateAiModels('sdk-a', [{ ...row, sdkType: 'anthropic' }]);
    await workspaceAiModelModel.batchUpdateAiModels('sdk-a', [{ ...row, sdkType: 'google' }]);
    await otherUser.batchUpdateAiModels('sdk-a', [{ ...row, sdkType: 'openai' }]);
    await aiProviderModel.batchUpdateAiModels('sdk-b', [{ ...row, sdkType: 'openai-responses' }]);
    expect((await aiProviderModel.getModelListByProviderId('sdk-a'))[0].sdkType).toBe('anthropic');
    expect((await workspaceAiModelModel.getModelListByProviderId('sdk-a'))[0].sdkType).toBe(
      'google',
    );
    expect((await otherUser.getModelListByProviderId('sdk-a'))[0].sdkType).toBe('openai');
    expect((await aiProviderModel.getModelListByProviderId('sdk-b'))[0].sdkType).toBe(
      'openai-responses',
    );
  });

  it('refreshes generated remote model names and provider settings', async () => {
    const modelId = 'deepseek/deepseek-v4-pro';
    await aiProviderModel.create({
      displayName: modelId,
      id: modelId,
      providerId: 'newapi',
      settings: {},
      source: 'remote',
    });

    await aiProviderModel.batchUpdateAiModels('newapi', [
      {
        displayName: 'DeepSeek V4 Pro',
        id: modelId,
        settings: { extendParams: ['deepseekV4GAReasoningEffort'] },
        source: 'remote',
      },
    ] as unknown as AiProviderModelListItem[]);

    const model = await aiProviderModel.findById(modelId);
    expect(model?.displayName).toBe('DeepSeek V4 Pro');

    // Reads migrate a legacy `extendParams` effort key to `reasoningEffort`, so assert the
    // stored row: this case is about what `batchUpdateAiModels` persisted.
    const stored = await serverDB.query.aiModels.findFirst({
      where: eq(aiModels.id, modelId),
    });
    expect(stored?.settings).toEqual({ extendParams: ['deepseekV4GAReasoningEffort'] });
  });
});
