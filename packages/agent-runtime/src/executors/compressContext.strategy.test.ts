import type { Mock } from 'vitest';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import type { AgentRuntimeHost } from '../transport';
import type { AgentInstructionCompressContext, AgentState } from '../types';
import { buildDeterministicHistory } from '../utils/compressionHistory';
import { compressContext } from './compressContext';

const shortHistory = [
  { content: 'build the report', id: 'u1', role: 'user' },
  { content: 'reading files', id: 'a1', role: 'assistant' },
  { content: 'now add charts', id: 'u2', role: 'user' },
];

const hugeHistory = Array.from({ length: 10 }, (_, index) => ({
  content: `chunk-${index} ` + 'lorem ipsum '.repeat(4000),
  id: `msg-huge-${index}`,
  role: 'user',
}));

const mediumHistory = hugeHistory.slice(0, 5);

const createState = (overrides?: Partial<AgentState>): AgentState =>
  ({
    cost: {
      calculatedAt: new Date().toISOString(),
      currency: 'USD',
      llm: { byModel: [], currency: 'USD', total: 0 },
      tools: { byTool: [], currency: 'USD', total: 0 },
      total: 0,
    },
    createdAt: new Date().toISOString(),
    lastModified: new Date().toISOString(),
    maxSteps: 100,
    messages: shortHistory,
    modelRuntimeConfig: { model: 'claude-opus', provider: 'anthropic' },
    operationId: 'op-1',
    origin: { agentId: 'agent-1', topicId: 'topic-1' },
    status: 'running',
    stepCount: 3,
    usage: {
      humanInteraction: {
        approvalRequests: 0,
        promptRequests: 0,
        selectRequests: 0,
        totalWaitingTimeMs: 0,
      },
      llm: { apiCalls: 0, processingTimeMs: 0, tokens: { input: 0, output: 0, total: 0 } },
      tools: { byTool: [], totalCalls: 0, totalTimeMs: 0 },
    },
    ...overrides,
  }) as AgentState;

const instruction = (
  messages: any[],
  payload: Partial<AgentInstructionCompressContext['payload']> = {},
): AgentInstructionCompressContext => ({
  payload: {
    currentTokenCount: 150_000,
    messages,
    ...payload,
  },
  type: 'compress_context',
});

const completeEvent = (events: any[]) => events.find((e) => e.type === 'compression_complete');

describe('compressContext deterministic history strategy', () => {
  let host: AgentRuntimeHost;
  let llmStream: Mock;
  let buildPrompt: Mock;
  let createGroup: Mock;
  let resolveModel: Mock;
  let messagesQuery: Mock;

  beforeEach(() => {
    llmStream = vi.fn().mockResolvedValue({ content: 'cold summary' });
    buildPrompt = vi.fn().mockResolvedValue({
      messages: [{ content: 'rewrite', role: 'user' }],
    });
    messagesQuery = vi.fn().mockResolvedValue(shortHistory);
    createGroup = vi.fn().mockImplementation(async ({ messageIds = [] }) => {
      const rows = await messagesQuery();
      return {
        messageGroupId: 'group-1',
        messagesToSummarize: rows.filter((row: any) => messageIds.includes(row.id)),
      };
    });
    resolveModel = vi.fn().mockResolvedValue({ model: 'gemini-flash', provider: 'google' });

    host = {
      operation: { operationId: 'op-1', stepIndex: 4, topicId: 'topic-1', userId: 'user-1' },
      transports: {
        compression: {
          buildPrompt,
          createGroup,
          finalizeGroup: vi.fn().mockResolvedValue({}),
          resolveModel,
          rollbackGroup: vi.fn().mockResolvedValue({}),
          updateGroup: vi.fn(),
        },
        llm: { stream: llmStream },
        messages: { query: messagesQuery } as any,
        stream: { publishChunk: vi.fn(), publishEvent: vi.fn() } as any,
      },
    };
  });

  it('does not call a summary model when deterministic history fits the cap', async () => {
    const result = await compressContext(host)(instruction(shortHistory), createState());

    expect(llmStream).not.toHaveBeenCalled();
    expect(buildPrompt).not.toHaveBeenCalled();
    expect(host.transports.compression!.finalizeGroup).toHaveBeenCalledWith(
      expect.objectContaining({
        content: '[User]\nbuild the report\n[Assistant]\nreading files',
      }),
    );
    expect(completeEvent(result.events)).toMatchObject({
      strategy: 'deterministic_history',
      type: 'compression_complete',
    });
  });

  it('summarizes deterministic history with a cheaper model over the cap', async () => {
    messagesQuery.mockResolvedValue(hugeHistory);
    const result = await compressContext(host)(
      instruction(hugeHistory),
      createState({ messages: hugeHistory }),
    );

    expect(buildPrompt).toHaveBeenCalledWith({
      existingSummary: undefined,
      hasKeptRecentHistory: true,
      history: expect.stringContaining('chunk-0'),
    });
    expect(llmStream).toHaveBeenCalledTimes(1);
    expect(llmStream.mock.calls[0][0]).toMatchObject({
      messages: [{ content: 'rewrite', role: 'user' }],
      model: 'gemini-flash',
      provider: 'google',
    });
    expect(host.transports.compression!.finalizeGroup).toHaveBeenCalledWith(
      expect.objectContaining({
        content: expect.stringMatching(/^cold summary\n\n\[User\]\nchunk-/),
      }),
    );
    expect(completeEvent(result.events)).toMatchObject({
      model: 'gemini-flash',
      provider: 'google',
      strategy: 'cold_cheap_model',
    });
    expect(completeEvent(result.events).fallbackFrom).toBeUndefined();
  });

  it('keeps the full summary and recent blocks when the summary exceeds the budget', async () => {
    messagesQuery.mockResolvedValue(hugeHistory);
    const oversizedSummary = 'oversized summary '.repeat(20_000).trim();
    llmStream.mockResolvedValue({ content: oversizedSummary });

    await compressContext(host)(instruction(hugeHistory), createState({ messages: hugeHistory }));

    const content = (host.transports.compression!.finalizeGroup as Mock).mock.calls[0][0].content;
    expect(content.startsWith(`${oversizedSummary}\n\n[User]\nchunk-`)).toBe(true);
  });

  it('passes an existing summary to the summary prompt when recompressing over the cap', async () => {
    messagesQuery.mockResolvedValue(hugeHistory);
    createGroup.mockResolvedValue({
      existingSummary: 'Prior summary',
      messageGroupId: 'group-1',
      messagesToSummarize: hugeHistory,
    });

    await compressContext(host)(instruction(hugeHistory), createState({ messages: hugeHistory }));

    expect(buildPrompt).toHaveBeenCalledWith(
      expect.objectContaining({ existingSummary: 'Prior summary' }),
    );
  });

  it('counts an existing summary toward the cap when deciding whether to summarize', async () => {
    const priorSummary = 'prior work '.repeat(60_000).trim();
    createGroup.mockResolvedValue({
      existingSummary: priorSummary,
      messageGroupId: 'group-1',
      messagesToSummarize: shortHistory.slice(0, 2),
    });

    await compressContext(host)(instruction(shortHistory), createState());

    expect(buildPrompt).toHaveBeenCalledWith(
      expect.objectContaining({ existingSummary: priorSummary }),
    );
    expect(llmStream).toHaveBeenCalledTimes(1);
  });

  it('prefers the run’s explicit compression model over the host default', async () => {
    messagesQuery.mockResolvedValue(hugeHistory);
    const state = createState({
      messages: hugeHistory,
      modelRuntimeConfig: {
        compressionModel: { model: 'claude-haiku', provider: 'anthropic' },
        model: 'claude-opus',
        provider: 'anthropic',
      },
    });

    const result = await compressContext(host)(instruction(hugeHistory), state);

    expect(resolveModel).not.toHaveBeenCalled();
    expect(llmStream.mock.calls[0][0]).toMatchObject({
      model: 'claude-haiku',
      provider: 'anthropic',
    });
    expect(completeEvent(result.events).strategy).toBe('cold_cheap_model');
  });

  it('falls back to the run model when the cheaper model fails', async () => {
    messagesQuery.mockResolvedValue(hugeHistory);
    llmStream
      .mockRejectedValueOnce(new Error('model not enabled'))
      .mockResolvedValueOnce({ content: 'main summary' });

    const result = await compressContext(host)(
      instruction(hugeHistory),
      createState({ messages: hugeHistory }),
    );

    expect(llmStream).toHaveBeenCalledTimes(2);
    expect(llmStream.mock.calls[1][0]).toMatchObject({
      model: 'claude-opus',
      provider: 'anthropic',
    });
    expect(completeEvent(result.events)).toMatchObject({
      fallbackFrom: ['cold_cheap_model'],
      model: 'claude-opus',
      strategy: 'cold_main_model',
    });
  });

  it('never summarizes with the run model for an early cold-cache compression', async () => {
    messagesQuery.mockResolvedValue(hugeHistory);
    llmStream.mockRejectedValueOnce(new Error('model not enabled'));
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
    const result = await compressContext(host)(
      instruction(hugeHistory, { cheapModelOnly: true }),
      createState({ messages: hugeHistory }),
    );
    warn.mockRestore();

    expect(llmStream).toHaveBeenCalledTimes(1);
    expect(llmStream.mock.calls[0][0]).toMatchObject({ model: 'gemini-flash' });
    expect(result.nextContext?.payload).toMatchObject({ skipped: true });
    expect(host.transports.compression!.rollbackGroup).toHaveBeenCalled();
  });

  it('skips an early compression when no cheaper model resolves', async () => {
    messagesQuery.mockResolvedValue(hugeHistory);
    resolveModel.mockResolvedValue(undefined);
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
    const result = await compressContext(host)(
      instruction(hugeHistory, { cheapModelOnly: true }),
      createState({ messages: hugeHistory }),
    );
    warn.mockRestore();

    expect(llmStream).not.toHaveBeenCalled();
    expect(result.nextContext?.payload).toMatchObject({ skipped: true });
  });

  it('keeps the run model when the host resolves no cheaper one', async () => {
    messagesQuery.mockResolvedValue(hugeHistory);
    resolveModel.mockResolvedValue(undefined);

    const result = await compressContext(host)(
      instruction(hugeHistory),
      createState({ messages: hugeHistory }),
    );

    expect(llmStream).toHaveBeenCalledTimes(1);
    expect(llmStream.mock.calls[0][0]).toMatchObject({ model: 'claude-opus' });
    expect(completeEvent(result.events).strategy).toBe('cold_main_model');
  });

  it('stops without trying another model once compression is cancelled', async () => {
    messagesQuery.mockResolvedValue(hugeHistory);
    const controller = new AbortController();
    createGroup.mockResolvedValue({
      messageGroupId: 'group-1',
      messagesToSummarize: hugeHistory,
      signal: controller.signal,
    });
    llmStream.mockImplementation(async () => {
      controller.abort();
      throw Object.assign(new Error('aborted'), { name: 'AbortError' });
    });

    const result = await compressContext(host)(
      instruction(hugeHistory),
      createState({ messages: hugeHistory }),
    );

    expect(llmStream).toHaveBeenCalledTimes(1);
    expect(result.events).toEqual([expect.objectContaining({ type: 'compression_error' })]);
    expect(host.transports.compression!.rollbackGroup).toHaveBeenCalled();
  });

  it('treats the deterministic cap as an inclusive boundary', async () => {
    const history = buildDeterministicHistory({ messages: shortHistory.slice(0, 2) as any });

    await compressContext(host)(
      instruction(shortHistory, { maxWindowToken: history.tokens * 2 }),
      createState(),
    );
    expect(llmStream).not.toHaveBeenCalled();

    await compressContext(host)(
      instruction(shortHistory, { maxWindowToken: (history.tokens - 1) * 2 }),
      createState(),
    );
    expect(llmStream).toHaveBeenCalledTimes(1);
  });

  it('scales the deterministic cap to a smaller model window', async () => {
    messagesQuery.mockResolvedValue(mediumHistory);

    await compressContext(host)(
      instruction(mediumHistory, { maxWindowToken: 32_000 }),
      createState({ messages: mediumHistory }),
    );

    expect(buildPrompt).toHaveBeenCalled();
    expect(llmStream).toHaveBeenCalledTimes(1);
  });

  it('keeps deterministic history under the 50k cap for a 128k window', async () => {
    messagesQuery.mockResolvedValue(mediumHistory);

    const result = await compressContext(host)(
      instruction(mediumHistory, { maxWindowToken: 128_000 }),
      createState({ messages: mediumHistory }),
    );

    expect(buildPrompt).not.toHaveBeenCalled();
    expect(llmStream).not.toHaveBeenCalled();
    expect(completeEvent(result.events).strategy).toBe('deterministic_history');
  });

  it('rolls back deterministic compression when the host operation signal is already aborted', async () => {
    const controller = new AbortController();
    controller.abort();
    host.operation.abortSignal = controller.signal;
    createGroup.mockResolvedValue({
      messageGroupId: 'group-1',
      messagesToSummarize: shortHistory.slice(0, 2),
    });

    const result = await compressContext(host)(instruction(shortHistory), createState());

    expect(host.transports.compression!.finalizeGroup).not.toHaveBeenCalled();
    expect(host.transports.compression!.rollbackGroup).toHaveBeenCalled();
    expect(result.events).toEqual([expect.objectContaining({ type: 'compression_error' })]);
  });
});
