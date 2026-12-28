// @vitest-environment node
import { MemoryIdentifier } from '@lobechat/builtin-tool-memory';
import { RequestTrigger } from '@lobechat/types';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { buildUserMemoryActionAgentSignalMarker, runMemoryActionAgent } from '../userMemory';

const mocks = vi.hoisted(() => ({
  createOperation: vi.fn(),
  executeSync: vi.fn(),
  generateToolsDetailed: vi.fn(),
}));

vi.mock('@/server/services/agentRuntime/AgentRuntimeService', () => ({
  AgentRuntimeService: vi.fn().mockImplementation(function () {
    return {
      createOperation: mocks.createOperation,
      executeSync: mocks.executeSync,
    };
  }),
}));

vi.mock('@/business/client/model-bank/loadModels', () => ({
  loadModels: vi.fn().mockResolvedValue([]),
}));

vi.mock('@/server/modules/Mecha', () => ({
  createServerAgentToolsEngine: vi.fn().mockReturnValue({
    generateToolsDetailed: mocks.generateToolsDetailed,
    getEnabledPluginManifests: vi.fn().mockReturnValue(new Map()),
  }),
}));

const createOptions = () => {
  const topicModel = { create: vi.fn().mockResolvedValue({ id: 'tpc_hidden_memory' }) };
  const messageModel = { create: vi.fn().mockResolvedValue({ id: 'msg_seed' }) };
  const threadModel = { create: vi.fn().mockResolvedValue({ id: 'thd_isolation' }) };

  return {
    messageModel,
    options: {
      agentService: {
        getAgentConfig: vi.fn().mockResolvedValue({
          chatConfig: {},
          model: 'gpt-test',
          provider: 'openai',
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

describe('runMemoryActionAgent orphan ownership', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.generateToolsDetailed.mockReturnValue({
      enabledToolIds: [MemoryIdentifier],
      tools: [{ function: { name: 'memory' }, type: 'function' }],
    });
    mocks.executeSync.mockResolvedValue({
      messages: [
        {
          content:
            'Preference memory "concise" saved with memoryId: "mem_1" and preferenceId: "pref_1"',
          role: 'tool',
          tool_call_id: 'call_1',
        },
        {
          id: 'msg_assistant',
          role: 'assistant',
          tool_calls: [
            {
              function: {
                arguments: JSON.stringify({
                  summary: 'prefer concise answers',
                  title: 'concise',
                }),
                name: 'lobe-user-memory____addPreferenceMemory',
              },
              id: 'call_1',
              type: 'function',
            },
          ],
        },
      ],
      usage: {
        tools: {
          byTool: [{ calls: 1, errors: 0, name: 'lobe-user-memory/addPreferenceMemory' }],
        },
      },
    });
  });

  it('creates one hidden agent_signal topic and owns sync seed/runtime messages under it', async () => {
    const { messageModel, options, threadModel, topicModel } = createOptions();

    const result = await runMemoryActionAgent(
      { agentId: 'agent-1', message: 'remember I prefer tabs' },
      options,
    );

    expect(topicModel.create).toHaveBeenCalledTimes(1);
    expect(topicModel.create).toHaveBeenCalledWith(
      expect.objectContaining({
        agentId: 'agent-1',
        title: 'Agent Signal Memory',
        trigger: RequestTrigger.AgentSignal,
      }),
    );
    expect(threadModel.create).not.toHaveBeenCalled();
    expect(messageModel.create).toHaveBeenCalledTimes(1);
    expect(messageModel.create).toHaveBeenCalledWith(
      expect.objectContaining({ role: 'user', topicId: 'tpc_hidden_memory' }),
    );

    const createParams = mocks.createOperation.mock.calls[0][0];
    expect(createParams.appContext).toMatchObject({
      agentId: 'agent-1',
      threadId: null,
      topicId: 'tpc_hidden_memory',
      trigger: RequestTrigger.AgentSignal,
    });
    expect(createParams.initialContext.payload.parentMessageId).toBe('msg_seed');
    expect(createParams.initialMessages).toEqual([
      expect.objectContaining({ id: 'msg_seed', role: 'user' }),
    ]);
    expect(mocks.executeSync).toHaveBeenCalledTimes(1);
    expect(result).toMatchObject({ status: 'applied' });
    expect(result.target).toMatchObject({
      id: 'pref_1',
      memoryId: 'mem_1',
      title: 'concise',
    });
  });

  it('keeps the isolation thread and marker source topic when input.topicId is present', async () => {
    const { messageModel, options, threadModel, topicModel } = createOptions();

    const marker = buildUserMemoryActionAgentSignalMarker({
      assistantMessageId: 'msg_assistant',
      sourceId: 'source_1:memory:msg_user_1',
      topicId: 'topic_source',
      triggerMessageId: 'msg_user_1',
    });
    const result = await runMemoryActionAgent(
      {
        agentId: 'agent-1',
        message: 'remember I prefer tabs',
        sourceMessageId: 'msg_assistant',
        topicId: 'topic_source',
      },
      options,
      { marker },
    );

    expect(topicModel.create).not.toHaveBeenCalled();
    expect(threadModel.create).toHaveBeenCalledTimes(1);
    expect(messageModel.create).toHaveBeenCalledWith(
      expect.objectContaining({ threadId: 'thd_isolation', topicId: 'topic_source' }),
    );
    const createParams = mocks.createOperation.mock.calls[0][0];
    expect(createParams.appContext).toMatchObject({
      threadId: 'thd_isolation',
      topicId: 'topic_source',
    });
    expect(createParams.appContext.agentSignal).toEqual(marker);
    expect(result.status).toBe('applied');
  });

  it('fails without running when the hidden ownership topic creation returns empty', async () => {
    const { messageModel, options, topicModel } = createOptions();
    topicModel.create.mockResolvedValue(undefined);

    const result = await runMemoryActionAgent(
      { agentId: 'agent-1', message: 'remember I prefer tabs' },
      options,
    );

    expect(topicModel.create).toHaveBeenCalledTimes(1);
    expect(messageModel.create).not.toHaveBeenCalled();
    expect(mocks.createOperation).not.toHaveBeenCalled();
    expect(mocks.executeSync).not.toHaveBeenCalled();
    expect(result).toEqual({
      detail: 'Failed to create hidden ownership topic.',
      status: 'failed',
    });
  });
});
