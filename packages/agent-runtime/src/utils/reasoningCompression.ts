import type { OpenAIChatMessage } from '@lobechat/types';
import pMap from 'p-map';

import type {
  AgentRuntimeHost,
  CompressionModelConfig,
  LLMAttemptOutput,
  LLMStreamPayload,
  LLMStreamResult,
  LLMTransport,
} from '../transport';
import type { AgentState } from '../types';

const FIRST_SEGMENT_MIN = 220;
const FIRST_SEGMENT_TARGET = 300;
const FIRST_SEGMENT_MAX = 500;
const SEGMENT_MIN = 750;
const SEGMENT_TARGET = 1100;
const SEGMENT_MAX = 1500;
const TAIL_MERGE_CHARS = 200;
const DEFAULT_CONCURRENCY = 3;
const MAX_COMPRESSED_SEGMENTS = 64;
const COMPRESSOR_TIMEOUT_MS = 20_000;

const SEPARATORS = ['\n\n', '\n', '。', '！', '？', '；', '!', '?', ';'];

export const REASONING_COMPRESSION_SYSTEM_PROMPT = `You compress a segment of an AI model's reasoning into compact notes that the model can keep using.
Rules:
1. Keep only the goal, constraints, confirmed facts, key decisions and their reasons, open questions, next steps, and necessary calculation conclusions.
2. Remove repetition, self-confirmation, trial and error, settled intermediate derivation, and exploratory dead ends.
3. Copy numbers, formulas, units, code identifiers, file paths, commands, errors, proper nouns, and conclusions verbatim. Never recompute, convert, or rewrite them.
4. Add nothing that is not in the source, do not answer the question, do not finish the reasoning, and do not prefix the result with "summary".
5. Use short sentences or bullet points, at most 4 bullets, and keep the total characters within 30% of the source. If the source is shorter than 200 characters, write 1-2 short bullets and no more than 50 characters. Keep every sentence complete; do not cut off mid-sentence.
6. Write in the same language as the source text.`;

const isHighSurrogate = (code: number) => code >= 0xd800 && code <= 0xdbff;

const chooseCut = (buffer: string, target: number, min: number, max: number) => {
  const end = Math.min(buffer.length, max);
  let best = 0;
  for (const separator of SEPARATORS) {
    const index = buffer.lastIndexOf(separator, Math.max(0, end - separator.length));
    if (index < 0) continue;
    const cut = index + separator.length;
    if (cut >= min && cut <= end && cut > best) best = cut;
  }
  if (best > 0) return best;
  if (buffer.length >= target) return Math.min(buffer.length, target);
  return 0;
};

/**
 * Split reasoning using the same boundaries as the Magpie reasoning
 * compression implementation: a short first segment, larger later segments,
 * and a small final tail merged into the previous segment.
 */
export const splitReasoningSegments = (text: string): string[] => {
  if (!text) return [];

  let buffer = text;
  const segments: string[] = [];
  let emitted = 0;

  while (true) {
    const first = emitted === 0;
    const min = first ? FIRST_SEGMENT_MIN : SEGMENT_MIN;
    const target = first ? FIRST_SEGMENT_TARGET : SEGMENT_TARGET;
    const max = first ? FIRST_SEGMENT_MAX : SEGMENT_MAX;
    if (buffer.length < target) break;
    const cut = chooseCut(buffer, target, min, max);
    if (cut <= 0) break;
    let end = cut;
    if (isHighSurrogate(buffer.charCodeAt(end - 1)) && end < buffer.length) end += 1;
    segments.push(buffer.slice(0, end));
    buffer = buffer.slice(end);
    emitted += 1;
  }

  if (buffer) {
    const last = segments.at(-1);
    if (last && buffer.length < TAIL_MERGE_CHARS) {
      segments[segments.length - 1] = last + buffer;
    } else {
      segments.push(buffer);
    }
  }

  return segments;
};

export const buildReasoningCompressionMessages = (segment: string): OpenAIChatMessage[] => [
  { content: REASONING_COMPRESSION_SYSTEM_PROMPT, role: 'system' },
  { content: `Compress this reasoning segment:\n\n${segment}`, role: 'user' },
];

export interface CompressReasoningTextOptions {
  concurrency?: number;
  model: CompressionModelConfig;
  signal?: AbortSignal;
  stream: LLMTransport['stream'];
}

export const compressReasoningText = async (
  text: string,
  options: CompressReasoningTextOptions,
): Promise<string> => {
  const allSegments = splitReasoningSegments(text);
  if (allSegments.length === 0) return text;
  if (options.signal?.aborted) return text;

  const segments = allSegments.slice(0, MAX_COMPRESSED_SEGMENTS);
  const passthrough = allSegments.slice(MAX_COMPRESSED_SEGMENTS);
  let changed = false;
  const summaries = await pMap(
    segments,
    async (segment) => {
      const controller = new AbortController();
      const abort = (reason: unknown) => {
        if (!controller.signal.aborted) controller.abort(reason);
      };
      const onParentAbort = () => abort(options.signal?.reason ?? new Error('aborted'));
      if (options.signal?.aborted) {
        abort(options.signal.reason ?? new Error('aborted'));
      } else {
        options.signal?.addEventListener('abort', onParentAbort, { once: true });
      }
      const timer = setTimeout(
        () => abort(new Error('reasoning compression timeout')),
        COMPRESSOR_TIMEOUT_MS,
      );

      try {
        const result: LLMStreamResult = await new Promise((resolve, reject) => {
          const onAbort = () => reject(controller.signal.reason ?? new Error('aborted'));
          if (controller.signal.aborted) {
            onAbort();
            return;
          }
          controller.signal.addEventListener('abort', onAbort, { once: true });
          options
            .stream(
              {
                disableThinking: true,
                max_tokens: Math.max(80, Math.min(700, Math.ceil(segment.length * 0.35))),
                messages: buildReasoningCompressionMessages(segment),
                model: options.model.model,
                provider: options.model.provider,
                stream: true,
              } satisfies LLMStreamPayload,
              undefined,
              controller.signal,
            )
            .then(resolve, reject);
        });
        const summary = result.content?.trim();
        if (summary) {
          changed = true;
          return summary;
        }
        return segment;
      } catch (error) {
        console.warn('[reasoning-compression] Failed to compress a reasoning segment:', error);
        return segment;
      } finally {
        clearTimeout(timer);
        options.signal?.removeEventListener('abort', onParentAbort);
      }
    },
    { concurrency: options.concurrency ?? DEFAULT_CONCURRENCY },
  );

  if (!changed) return text;
  return [...summaries, ...passthrough].join('\n');
};

export interface CompressReasoningOutputInput {
  host: AgentRuntimeHost;
  model: string;
  output: LLMAttemptOutput;
  provider: string;
  state: AgentState;
}

const getReasoningText = (output: LLMAttemptOutput) =>
  output.thinkingContent || output.reasoning?.content || '';

/**
 * Reasoning compression is only enabled for model families whose reasoning
 * format benefits from post-processing; other providers keep native reasoning.
 */
export const isReasoningCompressionModel = (
  model: string | undefined,
  provider?: string,
): boolean => {
  const candidate = `${model ?? ''} ${provider ?? ''}`;
  return /(deepseek|qwen|qwq|qvq|hunyuan|\bhy(?=[\d._-]))/i.test(candidate);
};

/**
 * Compress the assistant turn's reasoning before it is persisted/replayed.
 * Signed or multimodal reasoning is left untouched because rewriting it would
 * break provider replay or the stored reasoning structure.
 */
export const compressReasoningOutput = async ({
  host,
  model: runModel,
  output,
  provider: runProvider,
  state,
}: CompressReasoningOutputInput): Promise<LLMAttemptOutput> => {
  if (!state.world?.agent?.chatConfig?.enableReasoningCompression) return output;
  if (!isReasoningCompressionModel(runModel, runProvider)) return output;
  if (host.operation.abortSignal?.aborted) return output;
  if (output.hasReasoningImages || output.reasoning?.isMultimodal) return output;
  if (output.reasoning?.signature || output.reasoning?.responseItems?.length) return output;

  const original = getReasoningText(output);
  if (!original.trim()) return output;

  const llm = host.transports.llm;
  const compression = host.transports.compression;
  if (!llm?.stream || !compression?.resolveReasoningModel) return output;

  let model: CompressionModelConfig | undefined;
  try {
    model = await compression.resolveReasoningModel();
  } catch (error) {
    console.warn('[reasoning-compression] Failed to resolve the compression model:', error);
    return output;
  }
  if (!model?.model || !model.provider) return output;

  const compressed = await compressReasoningText(original, {
    model,
    signal: host.operation.abortSignal,
    stream: llm.stream.bind(llm),
  });
  if (!compressed || compressed === original) return output;

  return {
    ...output,
    reasoning: output.reasoning ? { ...output.reasoning, content: compressed } : output.reasoning,
    thinkingContent: compressed,
  };
};
