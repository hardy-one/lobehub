// @vitest-environment node
import { MemoryIdentifier } from '@lobechat/builtin-tool-memory';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { runMemoryActionAgent } from '../userMemory';

const { mockCreateOperation } = vi.hoisted(() => ({
  mockCreateOperation: vi.fn().mockResolvedValue(undefined),
}));

vi.mock('@/server/services/agentRuntime/AgentRuntimeService', () => ({
  AgentRuntimeService: vi.fn().mockImplementation(function () {
    return { createOperation: mockCreateOperation };
  }),
}));

vi.mock('@/business/client/model-bank/loadModels', () => ({
  loadModels: vi.fn().mockResolvedValue([]),
}));

vi.mock('@/server/modules/Mecha', () => ({
  createServerAgentToolsEngine: vi.fn().mockReturnValue({
    generateToolsDetailed: vi.fn().mockReturnValue({
      enabledToolIds: [MemoryIdentifier],
      tools: [{ function: { name: 'memory' }, type: 'function' }],
    }),
    getEnabledPluginManifests: vi.fn().mockReturnValue(new Map()),
  }),
}));

const marker = { kind: 'memory', sourceId: 'source-1' } as const;

const createOptions = () => {
  const messageModel = { create: vi.fn().mockResolvedValue({ id: 'msg-seed' }) };
  const threadModel = { create: vi.fn().mockResolvedValue({ id: 'thread-1' }) };
  const topicModel = { create: vi.fn().mockResolvedValue({ id: 'topic-hidden' }) };

  return {
    messageModel,
    options: {
      agentService: {
        getAgentConfig: vi.fn().mockResolvedValue({
          chatConfig: {},
          model: 'glm-5.3-flash',
          provider: 'lobehub',
        }),
      },
      db: {} as never,
      messageModel,
      pluginModel: { query: vi.fn().mockResolvedValue([]) },
      threadModel,
      topicModel,
      userId: 'user-1',
      userModel: { getUserSettings: vi.fn().mockResolvedValue(undefined) },
    } as never,
    threadModel,
    topicModel,
  };
};

describe('runMemoryActionAgent seed prompt', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('persists the writer prompt in the isolation thread so a DB reload keeps it', async () => {
    const { messageModel, options } = createOptions();

    await runMemoryActionAgent(
      {
        agentId: 'agent-1',
        message: 'remember I prefer tabs',
        sourceMessageId: 'msg-assistant',
        topicId: 'topic-1',
      },
      options,
      { marker },
    );

    expect(messageModel.create).toHaveBeenCalledWith(
      expect.objectContaining({
        agentId: 'agent-1',
        role: 'user',
        threadId: 'thread-1',
        topicId: 'topic-1',
      }),
    );

    const params = mockCreateOperation.mock.calls[0][0];
    expect(params.initialMessages).toEqual([
      expect.objectContaining({ id: 'msg-seed', role: 'user' }),
    ]);
    // The first assistant message hangs under the persisted seed.
    expect(params.initialContext.payload.parentMessageId).toBe('msg-seed');
  });

  it('fails without writing the seed when the isolation thread cannot be created for a real topic', async () => {
    const { messageModel, options, threadModel } = createOptions();
    threadModel.create.mockRejectedValue(new Error('thread insert failed'));

    const result = await runMemoryActionAgent(
      {
        agentId: 'agent-1',
        message: 'remember I prefer tabs',
        sourceMessageId: 'msg-assistant',
        topicId: 'topic-1',
      },
      options,
      { marker },
    );

    expect(result).toEqual({
      detail: 'Failed to create the memory isolation thread.',
      status: 'failed',
    });
    expect(messageModel.create).not.toHaveBeenCalled();
    expect(mockCreateOperation).not.toHaveBeenCalled();
  });

  it('fails without writing the seed when the isolation thread returns no id', async () => {
    const { messageModel, options, threadModel } = createOptions();
    threadModel.create.mockResolvedValue(undefined);

    const result = await runMemoryActionAgent(
      {
        agentId: 'agent-1',
        message: 'remember I prefer tabs',
        sourceMessageId: 'msg-assistant',
        topicId: 'topic-1',
      },
      options,
      { marker },
    );

    expect(result).toEqual({
      detail: 'Failed to create the memory isolation thread.',
      status: 'failed',
    });
    expect(messageModel.create).not.toHaveBeenCalled();
    expect(mockCreateOperation).not.toHaveBeenCalled();
  });

  it('uses the requested model config for the actual runtime call', async () => {
    const { options } = createOptions();

    await runMemoryActionAgent(
      {
        agentId: 'agent-1',
        message: 'remember I prefer tabs',
        modelConfig: { model: 'expertise-model', provider: 'expertise-provider' },
      },
      options,
      { marker },
    );

    const params = mockCreateOperation.mock.calls[0][0];
    expect(params.modelRuntimeConfig).toEqual({
      model: 'expertise-model',
      provider: 'expertise-provider',
    });
  });

  it('persists the writer prompt in the hidden ownership topic when no isolation thread exists', async () => {
    const { messageModel, options, topicModel } = createOptions();

    await runMemoryActionAgent({ agentId: 'agent-1', message: 'remember I prefer tabs' }, options, {
      marker,
    });

    expect(topicModel.create).toHaveBeenCalledWith(
      expect.objectContaining({ title: 'Agent Signal Memory', trigger: 'agent_signal' }),
    );
    expect(messageModel.create).toHaveBeenCalledWith(
      expect.objectContaining({ role: 'user', topicId: 'topic-hidden' }),
    );

    const params = mockCreateOperation.mock.calls[0][0];
    expect(params.appContext.topicId).toBe('topic-hidden');
    expect(params.initialMessages).toEqual([
      expect.objectContaining({ id: 'msg-seed', role: 'user' }),
    ]);
    // The first assistant message hangs under the persisted seed.
    expect(params.initialContext.payload.parentMessageId).toBe('msg-seed');
  });
});
