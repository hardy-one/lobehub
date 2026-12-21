import type { ModelReasoning } from '@lobechat/types';
import { describe, expect, it, vi } from 'vitest';

import { AgentRuntime } from '../core/runtime';
import type {
  AgentRuntimeHost,
  LLMAttemptOutput,
  MessageTransport,
  StreamSink,
} from '../transport';
import type { AgentState } from '../types';
import { finalizeCallLlmTurn } from './callLlmFinalizer';

const createHost = () => {
  const messages: MessageTransport = {
    createAssistantMessage: vi.fn(),
    createToolMessage: vi.fn(),
    deleteMessage: vi.fn(),
    findById: vi.fn(),
    findToolMessageIdByToolCallId: vi.fn(),
    getToolMessage: vi.fn(),
    query: vi.fn(),
    update: vi.fn().mockResolvedValue(undefined),
    updatePluginState: vi.fn(),
    updateToolIntervention: vi.fn(),
    updateToolMessage: vi.fn(),
  };
  const stream: StreamSink = {
    publishChunk: vi.fn(),
    publishError: vi.fn(),
    publishEvent: vi.fn().mockResolvedValue(undefined),
  };
  const compression = {
    buildPrompt: vi.fn(),
    buildReasoningPrompt: vi.fn().mockReturnValue({
      messages: [{ content: 'condense this reasoning', role: 'user' }],
    }),
    createGroup: vi.fn(),
    finalizeGroup: vi.fn(),
    resolveModel: vi
      .fn()
      .mockResolvedValue({ model: 'compression-flash', provider: 'compression-provider' }),
  };
  const llm = { stream: vi.fn().mockResolvedValue({ content: 'Short reasoning' }) };
  const host = {
    operation: { operationId: 'operation-1', stepIndex: 0 },
    transports: { compression, llm, messages, stream },
  } as unknown as AgentRuntimeHost;

  return { compression, host, llm, messages, stream };
};

const createOutput = (thinkingContent: string): LLMAttemptOutput => ({
  answerSalvagedFromReasoning: false,
  content: 'Answer',
  contentParts: [],
  grounding: null,
  hasContentImages: false,
  hasReasoningImages: false,
  imageList: [],
  reasoningParts: [],
  thinkingContent,
  toolCalls: [],
  toolsCalling: [],
});

const createState = (enableReasoningCompression: boolean): AgentState => {
  const state = AgentRuntime.createInitialState({ operationId: 'operation-1' });
  state.world = { agent: { chatConfig: { enableReasoningCompression } } };
  return state;
};

describe('callLlmFinalizer reasoning compression', () => {
  it('uses the compressed reasoning for persistence, events and replay state', async () => {
    const { compression, host, llm, messages, stream } = createHost();
    const rawReasoning = `reasoning ${'x'.repeat(600)}`;

    const result = await finalizeCallLlmTurn({
      assistantMessageId: 'assistant-1',
      events: [],
      host,
      model: 'deepseek-v4.1-flash',
      output: createOutput(rawReasoning),
      provider: 'deepseek',
      shouldReplayAssistantReasoning: true,
      state: createState(true),
    });

    const expectedReasoning: ModelReasoning = { content: 'Short reasoning' };
    expect(compression.resolveModel).toHaveBeenCalledOnce();
    expect(llm.stream).toHaveBeenCalledTimes(1);
    expect(messages.update).toHaveBeenCalledWith(
      'assistant-1',
      expect.objectContaining({ reasoning: expectedReasoning }),
    );
    expect(result.newState.messages.at(-1)?.reasoning).toEqual(expectedReasoning);

    const llmResult = result.events.find((event) => event.type === 'llm_result') as
      { result?: { reasoning?: string }; type: string } | undefined;
    expect(llmResult?.result?.reasoning).toBe('Short reasoning');

    const streamEnd = vi
      .mocked(stream.publishEvent)
      .mock.calls.map(([event]) => event)
      .find((event) => event.type === 'stream_end') as
      { data?: { reasoning?: string }; type: string } | undefined;
    expect(streamEnd?.data?.reasoning).toBe('Short reasoning');
  });

  it('leaves reasoning untouched when the agent switch is off', async () => {
    const { compression, host, llm, messages } = createHost();
    const rawReasoning = `reasoning ${'x'.repeat(600)}`;

    await finalizeCallLlmTurn({
      assistantMessageId: 'assistant-1',
      events: [],
      host,
      model: 'deepseek-v4.1-flash',
      output: createOutput(rawReasoning),
      provider: 'deepseek',
      shouldReplayAssistantReasoning: true,
      state: createState(false),
    });

    expect(compression.buildReasoningPrompt).not.toHaveBeenCalled();
    expect(llm.stream).not.toHaveBeenCalled();
    expect(messages.update).toHaveBeenCalledWith(
      'assistant-1',
      expect.objectContaining({ reasoning: { content: rawReasoning } }),
    );
  });
});
