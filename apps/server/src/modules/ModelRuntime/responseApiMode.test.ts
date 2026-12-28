// @vitest-environment node
import { ModelRuntime } from '@lobechat/model-runtime';
import { describe, expect, it, vi } from 'vitest';

import { initModelRuntimeFromDB, resolveProviderResponseApiMode } from './index';

const providerRows = vi.hoisted(() => new Map<string, any>());

vi.mock('@/database/models/aiProvider', () => ({
  AiProviderModel: class {
    async getAiProviderById(id: string) {
      return providerRows.get(id);
    }
  },
}));

vi.mock('@/server/globalConfig', () => ({
  getServerAiProviderConfig: async () => undefined,
}));

vi.mock('@/envs/llm', () => ({ getLLMConfig: () => ({}) }));

vi.mock('@/business/server/model-runtime', () => ({
  getBusinessModelRuntimeHooks: () => undefined,
}));

vi.mock('@/server/services/llmGenerationTracing/hook', () => ({
  createLLMGenerationTracingHook: () => undefined,
}));

const db = {} as any;

// The server runtime builds through `createProviderRuntime`; `initializeWithProvider` is only
// the convenience wrapper around it.
const initSpy = () => vi.spyOn(ModelRuntime, 'createProviderRuntime');

describe('initModelRuntimeFromDB and the provider Responses switch', () => {
  it('should hand the switch to the runtime so structured output follows it', async () => {
    providerRows.set('magpie', {
      config: { enableResponseApi: true },
      keyVaults: { apiKey: 'k' },
    });
    const spy = initSpy();

    await initModelRuntimeFromDB(db, 'user-1', 'magpie');

    expect(spy).toHaveBeenCalledWith(
      'magpie',
      expect.objectContaining({ responseApiMode: 'responses' }),
    );
  });

  it('should hand an explicit off switch through as well', async () => {
    providerRows.set('magpie', {
      config: { enableResponseApi: false },
      keyVaults: { apiKey: 'k' },
    });
    const spy = initSpy();

    await initModelRuntimeFromDB(db, 'user-1', 'magpie');

    expect(spy).toHaveBeenCalledWith(
      'magpie',
      expect.objectContaining({ responseApiMode: 'chatCompletion' }),
    );
  });

  it('should leave the mode unset when the row never expressed a preference', async () => {
    providerRows.set('magpie', { keyVaults: { apiKey: 'k' } });
    const spy = initSpy();

    await initModelRuntimeFromDB(db, 'user-1', 'magpie');

    const options = spy.mock.calls[0][1] as Record<string, unknown>;
    expect(options.responseApiMode).toBeUndefined();
  });

  it('should hand the switch to a custom OpenAI-compatible provider', async () => {
    providerRows.set('my-gateway', {
      config: { enableResponseApi: true },
      keyVaults: { apiKey: 'k' },
      settings: { sdkType: 'openai' },
    });
    const spy = initSpy();

    await initModelRuntimeFromDB(db, 'user-1', 'my-gateway');

    expect(spy).toHaveBeenCalledWith(
      'openai',
      expect.objectContaining({ responseApiMode: 'responses' }),
    );
  });

  it('should keep a custom provider on chat completions when its sdk type does not speak responses', async () => {
    providerRows.set('my-anthropic-gateway', {
      config: { enableResponseApi: true },
      keyVaults: { apiKey: 'k' },
      settings: { sdkType: 'anthropic' },
    });
    const spy = initSpy();

    await initModelRuntimeFromDB(db, 'user-1', 'my-anthropic-gateway');

    expect(spy).toHaveBeenCalledWith(
      'anthropic',
      expect.objectContaining({ responseApiMode: 'chatCompletion' }),
    );
  });
});

describe('resolveProviderResponseApiMode', () => {
  it('should read the provider row', async () => {
    providerRows.set('magpie', { config: { enableResponseApi: true } });
    providerRows.set('openai', { config: { enableResponseApi: false } });

    await expect(resolveProviderResponseApiMode(db, 'user-1', 'magpie')).resolves.toBe('responses');
    await expect(resolveProviderResponseApiMode(db, 'user-1', 'openai')).resolves.toBe(
      'chatCompletion',
    );
  });

  it('should fall back to chat completions when the provider card does not serve responses', async () => {
    providerRows.set('deepseek', { config: { enableResponseApi: true } });

    await expect(resolveProviderResponseApiMode(db, 'user-1', 'deepseek')).resolves.toBe(
      'chatCompletion',
    );
  });

  it('should answer undefined when the row has no switch', async () => {
    providerRows.set('magpie', { config: {} });

    await expect(resolveProviderResponseApiMode(db, 'user-1', 'magpie')).resolves.toBeUndefined();
  });

  it.each(['openai', 'router'])(
    'should allow a custom provider whose sdk type is %s',
    async (sdkType) => {
      providerRows.set('my-gateway', {
        config: { enableResponseApi: true },
        settings: { sdkType },
      });

      await expect(resolveProviderResponseApiMode(db, 'user-1', 'my-gateway')).resolves.toBe(
        'responses',
      );
    },
  );

  it('should allow a provider row that declares responses support itself', async () => {
    providerRows.set('my-gateway', {
      config: { enableResponseApi: true },
      settings: { supportResponsesApi: true },
    });

    await expect(resolveProviderResponseApiMode(db, 'user-1', 'my-gateway')).resolves.toBe(
      'responses',
    );
  });

  it('should keep a custom provider on chat completions for unsupported sdk types', async () => {
    providerRows.set('my-anthropic-gateway', {
      config: { enableResponseApi: true },
      settings: { sdkType: 'anthropic' },
    });

    await expect(
      resolveProviderResponseApiMode(db, 'user-1', 'my-anthropic-gateway'),
    ).resolves.toBe('chatCompletion');
  });

  it('should not enable responses in a custom provider without the switch', async () => {
    providerRows.set('my-gateway', {
      config: { enableResponseApi: false },
      settings: { sdkType: 'openai' },
    });
    providerRows.set('my-gateway-unset', { settings: { sdkType: 'openai' } });

    await expect(resolveProviderResponseApiMode(db, 'user-1', 'my-gateway')).resolves.toBe(
      'chatCompletion',
    );
    await expect(resolveProviderResponseApiMode(db, 'user-1', 'my-gateway-unset')).resolves.toBe(
      undefined,
    );
  });
});
