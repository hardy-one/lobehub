import { describe, expect, it, vi } from 'vitest';

import type { AgentRuntimeHost, LLMAttemptOutput } from '../transport';
import type { AgentState } from '../types';
import {
  compressReasoningOutput,
  compressReasoningText,
  isReasoningCompressionModel,
  REASONING_COMPRESSION_SYSTEM_PROMPT,
  splitReasoningSegments,
} from './reasoningCompression';

const createOutput = (overrides: Partial<LLMAttemptOutput> = {}): LLMAttemptOutput => ({
  answerSalvagedFromReasoning: false,
  content: '',
  contentParts: [],
  grounding: null,
  hasContentImages: false,
  hasReasoningImages: false,
  imageList: [],
  reasoningParts: [],
  thinkingContent: '',
  toolCalls: [],
  toolsCalling: [],
  ...overrides,
});

const createHost = (stream: ReturnType<typeof vi.fn>): AgentRuntimeHost =>
  ({
    operation: { operationId: 'op-1', stepIndex: 0 },
    transports: {
      compression: {
        resolveReasoningModel: vi.fn(async () => ({
          model: 'summary-model',
          provider: 'summary-provider',
        })),
      },
      llm: { stream },
    },
  }) as unknown as AgentRuntimeHost;

const createState = (enableReasoningCompression: boolean): AgentState =>
  ({
    world: { agent: { chatConfig: { enableReasoningCompression } } },
  }) as unknown as AgentState;

describe('splitReasoningSegments', () => {
  it('keeps a short reasoning text in one segment', () => {
    const text = '先确认目标，再检查结果，最后保存。'.repeat(8);
    expect(splitReasoningSegments(text)).toEqual([text]);
  });

  it('chooses the boundary closest to the target instead of the first separator type', () => {
    const text = `${'a'.repeat(249)}\n${'b'.repeat(40)}。${'c'.repeat(400)}`;
    const segments = splitReasoningSegments(text);
    expect(segments[0]).toHaveLength(291);
    expect(segments.join('')).toBe(text);
  });

  it('merges a tail shorter than 200 characters into the previous segment', () => {
    const text = `${'a'.repeat(299)}。${'b'.repeat(100)}`;
    expect(splitReasoningSegments(text)).toEqual([text]);
  });

  it('cuts a long reasoning into bounded segments without losing text', () => {
    const text = `${'a'.repeat(299)}。${'b'.repeat(1099)}。${'c'.repeat(600)}`;
    const segments = splitReasoningSegments(text);
    expect(segments.length).toBeGreaterThan(1);
    expect(segments.every((segment) => segment.length <= 1500)).toBe(true);
    expect(segments.join('')).toBe(text);
  });
});

describe('compressReasoningText', () => {
  it('compresses each segment with the selected model and joins them with newlines', async () => {
    const stream = vi.fn(async (payload: any) => {
      const segment = payload.messages[1].content.split('\n\n')[1] ?? '';
      return { content: `summary:${segment.length}`, usage: undefined };
    });
    const text = `${'a'.repeat(299)}。${'b'.repeat(1099)}。${'c'.repeat(300)}`;
    const segments = splitReasoningSegments(text);

    const result = await compressReasoningText(text, {
      model: { model: 'summary-model', provider: 'summary-provider' },
      stream: stream as any,
    });

    expect(stream).toHaveBeenCalledTimes(segments.length);
    expect(stream.mock.calls[0][0]).toMatchObject({
      disableThinking: true,
      messages: [
        { content: REASONING_COMPRESSION_SYSTEM_PROMPT, role: 'system' },
        expect.objectContaining({ role: 'user' }),
      ],
      model: 'summary-model',
      provider: 'summary-provider',
      stream: true,
    });
    expect(stream.mock.calls[0][0].max_tokens).toBeGreaterThanOrEqual(80);
    expect(result).toBe(segments.map((segment) => `summary:${segment.length}`).join('\n'));
  });

  it('falls back to the original segment when a compression call fails', async () => {
    const stream = vi.fn(async () => {
      throw new Error('summary failed');
    });
    const text = `${'a'.repeat(299)}。${'b'.repeat(500)}`;
    await expect(
      compressReasoningText(text, {
        model: { model: 'summary-model', provider: 'summary-provider' },
        stream: stream as any,
      }),
    ).resolves.toBe(text);
  });

  it('falls back to the original segment when a compression call times out', async () => {
    vi.useFakeTimers();
    try {
      const stream = vi.fn(() => new Promise(() => {}));
      const text = '未完成的思考'.repeat(50);
      const promise = compressReasoningText(text, {
        model: { model: 'summary-model', provider: 'summary-provider' },
        stream: stream as any,
      });
      await vi.advanceTimersByTimeAsync(20_000);
      await expect(promise).resolves.toBe(text);
    } finally {
      vi.useRealTimers();
    }
  });
});

describe('isReasoningCompressionModel', () => {
  it('matches DeepSeek, Hunyuan and Qwen model families', () => {
    expect(isReasoningCompressionModel('deepseek-v4.1-flash', 'magpie')).toBe(true);
    expect(isReasoningCompressionModel('auto/hy4flash-free', 'magpie')).toBe(true);
    expect(isReasoningCompressionModel('hy3', 'hunyuan')).toBe(true);
    expect(isReasoningCompressionModel('Qwen/Qwen3.6-35B-A3B', 'siliconcloud')).toBe(true);
  });

  it('skips other model families', () => {
    expect(isReasoningCompressionModel('gpt-6-luna', 'openai')).toBe(false);
    expect(isReasoningCompressionModel('claude-sonnet-5-6', 'anthropic')).toBe(false);
    expect(isReasoningCompressionModel('gemini-4-neon', 'google')).toBe(false);
    expect(isReasoningCompressionModel('glm-5.3-flash', 'magpie')).toBe(false);
  });
});

describe('compressReasoningOutput', () => {
  const model = 'deepseek-v4.1-flash';
  const provider = 'magpie';

  it('does nothing when the setting is off', async () => {
    const stream = vi.fn();
    const output = createOutput({ thinkingContent: 'reasoning' });
    const result = await compressReasoningOutput({
      host: createHost(stream),
      model,
      output,
      provider,
      state: createState(false),
    });
    expect(result).toBe(output);
    expect(stream).not.toHaveBeenCalled();
  });

  it('skips model families outside the supported set', async () => {
    const stream = vi.fn();
    const output = createOutput({ thinkingContent: 'reasoning' });
    const result = await compressReasoningOutput({
      host: createHost(stream),
      model: 'gpt-6-luna',
      output,
      provider: 'openai',
      state: createState(true),
    });
    expect(result).toBe(output);
    expect(stream).not.toHaveBeenCalled();
  });

  it('replaces both reasoning fields before persistence', async () => {
    const stream = vi.fn(async () => ({ content: '压缩后的思考' }));
    const output = createOutput({
      reasoning: { content: 'original reasoning', duration: 120 },
      thinkingContent: 'original reasoning',
    });

    const result = await compressReasoningOutput({
      host: createHost(stream),
      model,
      output,
      provider,
      state: createState(true),
    });

    expect(result.thinkingContent).toBe('压缩后的思考');
    expect(result.reasoning).toEqual({ content: '压缩后的思考', duration: 120 });
    expect(stream).toHaveBeenCalledTimes(1);
  });

  it('skips signed and multimodal reasoning', async () => {
    const stream = vi.fn();
    const signed = createOutput({
      reasoning: { content: 'signed reasoning', signature: 'sig-1' },
      thinkingContent: 'signed reasoning',
    });
    expect(
      await compressReasoningOutput({
        host: createHost(stream),
        model,
        output: signed,
        provider,
        state: createState(true),
      }),
    ).toBe(signed);
    expect(stream).not.toHaveBeenCalled();

    const multimodal = createOutput({
      hasReasoningImages: true,
      thinkingContent: 'multimodal reasoning',
    });
    expect(
      await compressReasoningOutput({
        host: createHost(stream),
        model,
        output: multimodal,
        provider,
        state: createState(true),
      }),
    ).toBe(multimodal);
    expect(stream).not.toHaveBeenCalled();
  });
});
