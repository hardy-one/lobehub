import { ModelRuntime } from '@lobechat/model-runtime';
import { ModelProvider } from 'model-bank';
import { describe, expect, it, vi } from 'vitest';

const getAiProviderById = vi.hoisted(() => vi.fn());
const getModelListByProviderId = vi.hoisted(() => vi.fn());

vi.mock('@/server/globalConfig', () => ({
  getServerAiProviderConfig: vi.fn(),
}));
vi.mock('@/envs/llm', () => ({
  getLLMConfig: vi.fn(() => ({})),
}));
vi.mock('@/database/models/aiProvider', () => ({
  AiProviderModel: class {
    getAiProviderById = getAiProviderById;
  },
}));
vi.mock('@/database/models/aiModel', () => ({
  AiModelModel: class {
    getModelListByProviderId = getModelListByProviderId;
  },
}));

const { initModelRuntimeFromDB, resolveProviderResponseApiMode } = await import('./index');

describe('provider config sharing in ModelRuntime', () => {
  it('resolves the response api mode from the shared provider config without a database read', async () => {
    getAiProviderById.mockReset();

    await expect(
      resolveProviderResponseApiMode({} as never, 'user-1', 'openai', undefined, async () => ({
        config: { enableResponseApi: true },
      })),
    ).resolves.toBe('responses');
    expect(getAiProviderById).not.toHaveBeenCalled();
  });

  it('never fails response api mode resolution when the shared read throws', async () => {
    const consoleError = vi.spyOn(console, 'error').mockImplementation(() => {});

    await expect(
      resolveProviderResponseApiMode({} as never, 'user-1', 'openai', undefined, async () => {
        throw new Error('db down');
      }),
    ).resolves.toBeUndefined();
    expect(consoleError).toHaveBeenCalled();
    consoleError.mockRestore();
  });

  it('throws when the shared provider config read fails before runtime initialization', async () => {
    const error = new Error('db down');

    await expect(
      initModelRuntimeFromDB({} as never, 'user-1', 'openai', undefined, async () => {
        throw error;
      }),
    ).rejects.toBe(error);
  });
});

describe('OpenCode sdk routing in initModelRuntimeFromDB', () => {
  const rows = [
    { config: { sdkType: 'google' }, id: 'opencode-gemini', settings: { sdkType: 'anthropic' } },
    { config: null, id: 'opencode-claude', settings: { sdkType: 'anthropic' } },
    { config: { sdkType: 'openai-responses' }, id: 'opencode-gpt', settings: {} },
  ];

  it.each([ModelProvider.OpenCodeCodingPlan, ModelProvider.OpenCodeZen])(
    'forwards the user model sdk type and override mappings for %s',
    async (provider) => {
      getAiProviderById.mockReset();
      getModelListByProviderId.mockReset();
      getAiProviderById.mockResolvedValue({ keyVaults: { apiKey: 'opencode-key' }, settings: {} });
      getModelListByProviderId.mockResolvedValue(rows);

      const createProviderRuntime = vi
        .spyOn(ModelRuntime, 'createProviderRuntime')
        .mockReturnValue({ chat: vi.fn() } as never);

      await initModelRuntimeFromDB({} as never, 'user-1', provider);

      expect(getModelListByProviderId).toHaveBeenCalledWith(provider);
      expect(createProviderRuntime).toHaveBeenCalledWith(
        provider,
        expect.objectContaining({
          modelSdkOverrides: {
            'opencode-gemini': 'google',
            'opencode-gpt': 'openai-responses',
          },
          modelSdkTypes: {
            'opencode-claude': 'anthropic',
            'opencode-gemini': 'anthropic',
          },
          userId: 'user-1',
        }),
      );
      createProviderRuntime.mockRestore();
    },
  );

  it('does not read model sdk mappings for providers outside OpenCode', async () => {
    getAiProviderById.mockReset();
    getModelListByProviderId.mockReset();
    getAiProviderById.mockResolvedValue({ keyVaults: { apiKey: 'openai-key' }, settings: {} });

    const createProviderRuntime = vi
      .spyOn(ModelRuntime, 'createProviderRuntime')
      .mockReturnValue({ chat: vi.fn() } as never);

    await initModelRuntimeFromDB({} as never, 'user-1', ModelProvider.OpenAI);

    expect(getModelListByProviderId).not.toHaveBeenCalled();
    const options = createProviderRuntime.mock.calls[0][1] as Record<string, unknown>;
    expect(options).not.toHaveProperty('modelSdkTypes');
    expect(options).not.toHaveProperty('modelSdkOverrides');
    createProviderRuntime.mockRestore();
  });
});
