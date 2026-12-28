// @vitest-environment node
import type { AiProviderModelListItem } from 'model-bank';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';

import { getTestDB } from '../../core/getTestDB';
import { aiModels, users } from '../../schemas';
import type { LobeChatDatabase } from '../../type';
import { AiModelModel } from '../aiModel';

const serverDB: LobeChatDatabase = await getTestDB();

const userId = 'ai-model-manual-abilities-test-user-id';
const aiProviderModel = new AiModelModel(serverDB, userId);

beforeEach(async () => {
  await serverDB.delete(users);
  await serverDB.insert(users).values({ id: userId });
});

afterEach(async () => {
  await serverDB.delete(users);
  await serverDB.delete(aiModels);
});

describe('AiModelModel manual abilities', () => {
  it('should store the manual ability marker only when the caller sends one', async () => {
    const { id } = await aiProviderModel.create({ id: 'claude-x', providerId: 'anthropic' });

    // A plain abilities write (a refresh carrying gateway values) must not claim the
    // values as the user's choice.
    await aiProviderModel.update(id, 'anthropic', { abilities: { functionCall: true } });
    expect((await aiProviderModel.findById(id))?.settings?.manualAbilities).toBeUndefined();

    await aiProviderModel.update(id, 'anthropic', {
      abilities: { functionCall: true, vision: false },
      settings: { manualAbilities: { vision: false } },
    });
    const updated = await aiProviderModel.findById(id);
    expect(updated?.abilities).toEqual({ functionCall: true, vision: false });
    expect(updated?.settings?.manualAbilities).toEqual({ vision: false });

    // Replacing unrelated settings must carry the existing manual choices forward.
    await aiProviderModel.update(id, 'anthropic', { settings: {} });
    expect((await aiProviderModel.findById(id))?.settings?.manualAbilities).toEqual({
      vision: false,
    });
  });

  it('should merge manual abilities key by key across updates', async () => {
    const { id } = await aiProviderModel.create({ id: 'claude-y', providerId: 'anthropic' });

    await aiProviderModel.update(id, 'anthropic', {
      abilities: { functionCall: true, vision: true },
      settings: { manualAbilities: { vision: false } },
    });

    await aiProviderModel.update(id, 'anthropic', {
      abilities: { functionCall: true, vision: false },
      settings: { manualAbilities: { functionCall: false } },
    });

    expect((await aiProviderModel.findById(id))?.settings?.manualAbilities).toEqual({
      functionCall: false,
      vision: false,
    });

    // An empty object (what a refreshed remote row carries) must not clear saved choices.
    await aiProviderModel.update(id, 'anthropic', { settings: { manualAbilities: {} } });
    expect((await aiProviderModel.findById(id))?.settings?.manualAbilities).toEqual({
      functionCall: false,
      vision: false,
    });

    // A key sent by a later update overrides the stored one.
    await aiProviderModel.update(id, 'anthropic', {
      settings: { manualAbilities: { vision: true } },
    });
    expect((await aiProviderModel.findById(id))?.settings?.manualAbilities).toEqual({
      functionCall: false,
      vision: true,
    });
    expect((await aiProviderModel.findById(id))?.abilities).toEqual({
      functionCall: false,
      vision: true,
    });
  });

  it('should preserve manual abilities while refreshing unmarked abilities', async () => {
    await aiProviderModel.create({
      abilities: { functionCall: true, vision: true },
      id: 'manual-model',
      providerId: 'openai',
      settings: { manualAbilities: { vision: false } },
    });

    await aiProviderModel.batchUpdateAiModels('openai', [
      {
        abilities: { functionCall: false, reasoning: false, vision: true },
        id: 'manual-model',
        type: 'chat',
      },
    ] as AiProviderModelListItem[]);

    const updated = await aiProviderModel.findById('manual-model');
    expect(updated?.abilities).toEqual({
      functionCall: false,
      reasoning: false,
      vision: false,
    });
    expect(updated?.settings?.manualAbilities).toEqual({ vision: false });
  });

  it('should preserve an all-false abilities object from a remote refresh', async () => {
    await aiProviderModel.batchUpdateAiModels('openai', [
      {
        abilities: { functionCall: false, vision: false },
        id: 'all-false-model',
        type: 'chat',
      },
    ] as AiProviderModelListItem[]);

    const updated = await aiProviderModel.findById('all-false-model');
    expect(updated?.abilities).toEqual({ functionCall: false, vision: false });
  });
});
