import type { ModelReasoning } from '@lobechat/types';
import { afterEach, describe, expect, it, vi } from 'vitest';

import type { AgentRuntimeHost } from '../transport';
import {
  isDeepSeekV4ReasoningModel,
  maybeCompressReasoning,
  REASONING_COMPRESSION_MAX_SUMMARY_CHARS,
  REASONING_COMPRESSION_MIN_CHARS,
  REASONING_COMPRESSION_TIMEOUT_MS,
} from './reasoningCompression';

const createHost = ({
  result = { content: 'Condensed plan' },
  target = { model: 'deepseek-v4.1-flash', provider: 'deepseek' } as
    { model: string; provider: string } | undefined,
} = {}) => {
  const llm = { stream: vi.fn().mockResolvedValue(result) };
  const compression = {
    buildPrompt: vi.fn(),
    buildReasoningPrompt: vi.fn(({ maxChars }: { maxChars: number; reasoning: string }) => ({
      messages: [{ content: `budget:${maxChars}`, role: 'user' as const }],
    })),
    createGroup: vi.fn(),
    finalizeGroup: vi.fn(),
    resolveModel: vi.fn().mockResolvedValue(target),
  };
  const host = {
    operation: { operationId: 'operation-1', stepIndex: 0 },
    transports: { compression, llm, messages: {}, stream: {} },
  } as unknown as AgentRuntimeHost;

  return { compression, host, llm };
};

const longReasoning = (): ModelReasoning => ({
  content: 'r'.repeat(REASONING_COMPRESSION_MIN_CHARS * 2),
  duration: 12,
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe('isDeepSeekV4ReasoningModel', () => {
  it('matches the DeepSeek V4 family and legacy deepseek-flash names', () => {
    expect(isDeepSeekV4ReasoningModel('deepseek-v4.1-flash')).toBe(true);
    expect(isDeepSeekV4ReasoningModel('deepseek/deepseek-v4-flash')).toBe(true);
    expect(isDeepSeekV4ReasoningModel('deepseek-flash')).toBe(true);
    expect(isDeepSeekV4ReasoningModel('deepseek-reasoner')).toBe(false);
    expect(isDeepSeekV4ReasoningModel('gpt-5')).toBe(false);
  });
});

describe('maybeCompressReasoning', () => {
  it('summarizes a long plain-text reasoning trace with the configured compression model', async () => {
    const { compression, host, llm } = createHost();
    const reasoning = longReasoning();

    const result = await maybeCompressReasoning({
      enabled: true,
      host,
      model: 'deepseek-v4.1-flash',
      reasoning,
    });

    expect(result).toEqual({ ...reasoning, content: 'Condensed plan' });
    expect(compression.resolveModel).toHaveBeenCalledOnce();
    expect(compression.buildReasoningPrompt).toHaveBeenCalledWith({
      maxChars: Math.min(
        REASONING_COMPRESSION_MAX_SUMMARY_CHARS,
        Math.floor(reasoning.content!.length * 0.35),
      ),
      reasoning: reasoning.content,
    });
    expect(llm.stream).toHaveBeenCalledWith(
      {
        messages: [{ content: expect.stringMatching(/^budget:/), role: 'user' }],
        model: 'deepseek-v4.1-flash',
        provider: 'deepseek',
        stream: true,
      },
      undefined,
      expect.any(AbortSignal),
    );
  });

  it('skips when the toggle is off, the model is not eligible, or the reasoning is short', async () => {
    const { host, llm } = createHost();

    await expect(
      maybeCompressReasoning({
        enabled: false,
        host,
        model: 'deepseek-v4.1-flash',
        reasoning: longReasoning(),
      }),
    ).resolves.toEqual(longReasoning());

    await expect(
      maybeCompressReasoning({
        enabled: true,
        host,
        model: 'deepseek-reasoner',
        reasoning: longReasoning(),
      }),
    ).resolves.toEqual(longReasoning());

    await expect(
      maybeCompressReasoning({
        enabled: true,
        host,
        model: 'deepseek-v4.1-flash',
        reasoning: { content: 'short' },
      }),
    ).resolves.toEqual({ content: 'short' });

    expect(llm.stream).not.toHaveBeenCalled();
  });

  it('keeps a DeepSeek thinking signature while replacing the trace', async () => {
    const { host } = createHost();
    const reasoning = { ...longReasoning(), signature: 'deepseek-thinking-signature' };

    await expect(
      maybeCompressReasoning({
        enabled: true,
        host,
        model: 'deepseek-v4.1-flash',
        reasoning,
      }),
    ).resolves.toEqual({
      ...reasoning,
      content: 'Condensed plan',
    });
  });

  it('leaves replayable and multimodal reasoning untouched', async () => {
    const { host, llm } = createHost();
    const content = 'r'.repeat(REASONING_COMPRESSION_MIN_CHARS + 1);

    await maybeCompressReasoning({
      enabled: true,
      host,
      model: 'deepseek-v4.1-flash',
      reasoning: {
        content,
        responseItems: [{ id: 'reasoning-1', summary: [], type: 'reasoning' }],
      },
    });
    await maybeCompressReasoning({
      enabled: true,
      host,
      model: 'deepseek-v4.1-flash',
      reasoning: { content, isMultimodal: true },
    });
    await maybeCompressReasoning({
      enabled: true,
      host,
      model: 'deepseek-v4.1-flash',
      reasoning: { content },
      skipped: true,
    });

    expect(llm.stream).not.toHaveBeenCalled();
  });

  it('skips an operation that is already aborted', async () => {
    const { host, llm } = createHost();
    const controller = new AbortController();
    controller.abort();
    host.operation.abortSignal = controller.signal;

    await expect(
      maybeCompressReasoning({
        enabled: true,
        host,
        model: 'deepseek-v4.1-flash',
        reasoning: longReasoning(),
      }),
    ).resolves.toEqual(longReasoning());
    expect(llm.stream).not.toHaveBeenCalled();
  });

  it('keeps the original reasoning when the compression model fails or returns no shorter text', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
    const reasoning = longReasoning();

    const rejected = createHost();
    rejected.llm.stream.mockRejectedValue(new Error('provider failed'));
    await expect(
      maybeCompressReasoning({
        enabled: true,
        host: rejected.host,
        model: 'deepseek-v4.1-flash',
        reasoning,
      }),
    ).resolves.toEqual(reasoning);

    const empty = createHost({ result: { content: '   ' } });
    await expect(
      maybeCompressReasoning({
        enabled: true,
        host: empty.host,
        model: 'deepseek-v4.1-flash',
        reasoning,
      }),
    ).resolves.toEqual(reasoning);

    const notShorter = createHost({ result: { content: 'r'.repeat(reasoning.content!.length) } });
    await expect(
      maybeCompressReasoning({
        enabled: true,
        host: notShorter.host,
        model: 'deepseek-v4.1-flash',
        reasoning,
      }),
    ).resolves.toEqual(reasoning);

    const noModel = createHost({ target: { model: '', provider: '' } });
    await expect(
      maybeCompressReasoning({
        enabled: true,
        host: noModel.host,
        model: 'deepseek-v4.1-flash',
        reasoning,
      }),
    ).resolves.toEqual(reasoning);

    expect(warn).toHaveBeenCalled();
  });

  it('returns the original reasoning when the compression call exceeds the time budget', async () => {
    vi.useFakeTimers();
    vi.spyOn(console, 'warn').mockImplementation(() => {});
    const { host, llm } = createHost();
    llm.stream.mockImplementation(() => new Promise(() => {}));
    const reasoning = longReasoning();

    try {
      const pending = maybeCompressReasoning({
        enabled: true,
        host,
        model: 'deepseek-v4.1-flash',
        reasoning,
      });
      await vi.advanceTimersByTimeAsync(REASONING_COMPRESSION_TIMEOUT_MS);
      await expect(pending).resolves.toEqual(reasoning);
    } finally {
      vi.useRealTimers();
    }
  });
});
