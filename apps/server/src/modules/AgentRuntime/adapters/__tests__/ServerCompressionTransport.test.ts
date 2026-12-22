// @vitest-environment node
import { DEFAULT_MINI_SYSTEM_AGENT_ITEM } from '@lobechat/const';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { ServerCompressionTransport } from '../ServerCompressionTransport';

const getUserSettingsMock = vi.hoisted(() => vi.fn());
const appEnvMock = vi.hoisted(() => ({ SYSTEM_AGENT: '' as string | undefined }));

vi.mock('@/envs/app', () => ({ appEnv: appEnvMock }));

vi.mock('@/database/models/user', () => ({
  UserModel: class {
    getUserSettings = getUserSettingsMock;
  },
}));

describe('ServerCompressionTransport', () => {
  beforeEach(() => {
    getUserSettingsMock.mockReset();
    appEnvMock.SYSTEM_AGENT = '';
  });

  const createTransport = () => new ServerCompressionTransport({} as any, 'user-1');

  it('passes pre-serialized deterministic history into the prompt', async () => {
    const transport = createTransport();

    const result = await transport.buildPrompt({
      history: '[User]\nRename the CLI flag to --dry',
    });

    expect(result.messages[0].content).toContain('arguments and outputs may be cut short');
    expect(result.messages[1].content).toContain(
      '<chat_history>\n[User]\nRename the CLI flag to --dry\n</chat_history>',
    );
  });

  it('compresses a cold cache with the user’s Flash service model', async () => {
    getUserSettingsMock.mockResolvedValue({
      systemAgent: { tiers: { flash: { model: 'deepseek-chat', provider: 'deepseek' } } },
    });

    await expect(createTransport().resolveModel()).resolves.toEqual({
      model: 'deepseek-chat',
      provider: 'deepseek',
    });
  });

  it('compresses with the user’s context compression pick over their Flash tier', async () => {
    getUserSettingsMock.mockResolvedValue({
      systemAgent: {
        contextCompression: { model: 'gpt-5-mini', provider: 'openai' },
        tiers: { flash: { model: 'deepseek-chat', provider: 'deepseek' } },
      },
    });

    await expect(createTransport().resolveModel()).resolves.toEqual({
      model: 'gpt-5-mini',
      provider: 'openai',
    });
  });

  it('uses the deployment’s SYSTEM_AGENT context compression model when the user picked none', async () => {
    appEnvMock.SYSTEM_AGENT = 'contextCompression=google/gemini-flash-lite';
    getUserSettingsMock.mockResolvedValue({ systemAgent: {} });

    await expect(createTransport().resolveModel()).resolves.toEqual({
      model: 'gemini-flash-lite',
      provider: 'google',
    });
  });

  it('falls back to the deployment’s mini model when the user never picked a Flash model', async () => {
    getUserSettingsMock.mockResolvedValue({ systemAgent: {} });

    await expect(createTransport().resolveModel()).resolves.toEqual({
      model: DEFAULT_MINI_SYSTEM_AGENT_ITEM.model,
      provider: DEFAULT_MINI_SYSTEM_AGENT_ITEM.provider,
    });
  });

  it('uses the reasoning compression pick, else the Flash tier for reasoning compression', async () => {
    getUserSettingsMock.mockResolvedValue({
      systemAgent: {
        reasoningCompression: { model: 'reasoning-pick', provider: 'anthropic' },
        tiers: { flash: { model: 'flash-pick', provider: 'google' } },
      },
    });
    await expect(createTransport().resolveReasoningModel()).resolves.toEqual({
      model: 'reasoning-pick',
      provider: 'anthropic',
    });

    getUserSettingsMock.mockResolvedValue({
      systemAgent: { tiers: { flash: { model: 'flash-pick', provider: 'google' } } },
    });
    await expect(createTransport().resolveReasoningModel()).resolves.toEqual({
      model: 'flash-pick',
      provider: 'google',
    });

    getUserSettingsMock.mockResolvedValue({ systemAgent: {} });
    await expect(createTransport().resolveReasoningModel()).resolves.toEqual({
      model: DEFAULT_MINI_SYSTEM_AGENT_ITEM.model,
      provider: DEFAULT_MINI_SYSTEM_AGENT_ITEM.provider,
    });
  });


});
