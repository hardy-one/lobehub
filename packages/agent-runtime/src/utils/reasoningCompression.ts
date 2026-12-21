import type { ModelReasoning } from '@lobechat/types';

import type { AgentRuntimeHost } from '../transport';

/** Only reasoning longer than this is worth the extra compression model call. */
export const REASONING_COMPRESSION_MIN_CHARS = 500;
export const REASONING_COMPRESSION_MAX_SUMMARY_CHARS = 1200;
export const REASONING_COMPRESSION_TIMEOUT_MS = 8000;

/**
 * DeepSeek V4 family detection for reasoning compression. These models echo
 * plain-text `reasoning_content` back in tool-call turns, and it counts toward
 * the model context only there. Other families are excluded because their
 * reasoning may be signed or protocol-bound (Anthropic thinking blocks,
 * OpenAI Responses reasoning items). A DeepSeek thinking signature is kept on
 * the compressed value: its Anthropic-compatible endpoint requires the thinking
 * block to carry one, while the input signature is not validated.
 */
export const isDeepSeekV4ReasoningModel = (model: string | undefined): boolean => {
  if (!model) return false;
  const normalized = model.toLowerCase();
  return normalized.includes('deepseek-v4') || normalized.split('/').at(-1) === 'deepseek-flash';
};

const isPlainTextReasoning = (
  reasoning: ModelReasoning | undefined,
): reasoning is ModelReasoning & { content: string } => {
  if (!reasoning || reasoning.isMultimodal) return false;
  if (reasoning.responseItems?.length) return false;
  return typeof reasoning.content === 'string' && reasoning.content.trim().length > 0;
};

const summaryBudget = (length: number) =>
  Math.min(REASONING_COMPRESSION_MAX_SUMMARY_CHARS, Math.max(200, Math.floor(length * 0.35)));

const runWithTimeout = async <T>(
  task: (signal: AbortSignal) => Promise<T>,
  timeoutMs: number,
  operationSignal?: AbortSignal,
): Promise<T | undefined> => {
  const controller = new AbortController();
  let removeOperationAbort: (() => void) | undefined;
  let timer: ReturnType<typeof setTimeout> | undefined;

  const operationAborted = operationSignal
    ? new Promise<undefined>((resolve) => {
        const onAbort = () => {
          controller.abort();
          resolve(undefined);
        };

        if (operationSignal.aborted) {
          onAbort();
          return;
        }

        operationSignal.addEventListener('abort', onAbort, { once: true });
        removeOperationAbort = () => operationSignal.removeEventListener('abort', onAbort);
      })
    : undefined;

  const timeout = new Promise<undefined>((resolve) => {
    timer = setTimeout(() => {
      controller.abort();
      resolve(undefined);
    }, timeoutMs);
  });

  try {
    return await Promise.race([
      task(controller.signal),
      timeout,
      ...(operationAborted ? [operationAborted] : []),
    ]);
  } finally {
    if (timer) clearTimeout(timer);
    removeOperationAbort?.();
  }
};

export interface MaybeCompressReasoningInput {
  enabled: boolean;
  host: AgentRuntimeHost;
  model?: string;
  reasoning?: ModelReasoning;
  /** Skip on aborted or otherwise interrupted responses. */
  skipped?: boolean;
}

/**
 * Replaces a long plain-text reasoning trace with a compressed summary before
 * the finalizer persists and publishes it. Any failure keeps the original trace.
 */
export const maybeCompressReasoning = async ({
  enabled,
  host,
  model,
  reasoning,
  skipped,
}: MaybeCompressReasoningInput): Promise<ModelReasoning | undefined> => {
  if (
    !enabled ||
    skipped ||
    host.operation.abortSignal?.aborted ||
    !isDeepSeekV4ReasoningModel(model) ||
    !isPlainTextReasoning(reasoning)
  ) {
    return reasoning;
  }

  const { compression, llm } = host.transports;
  const content = reasoning.content;
  if (content.length < REASONING_COMPRESSION_MIN_CHARS) return reasoning;
  if (!compression?.buildReasoningPrompt || !compression.resolveModel || !llm) return reasoning;

  try {
    const target = await compression.resolveModel();
    if (!target?.model || !target.provider) return reasoning;

    const prompt = compression.buildReasoningPrompt({
      maxChars: summaryBudget(content.length),
      reasoning: content,
    });
    const result = await runWithTimeout(
      (signal) =>
        llm.stream(
          {
            messages: prompt.messages,
            model: target.model,
            provider: target.provider,
            stream: true,
          },
          undefined,
          signal,
        ),
      REASONING_COMPRESSION_TIMEOUT_MS,
      host.operation.abortSignal,
    );
    const summary = result?.content.trim();
    if (!summary || summary.length >= content.length) return reasoning;

    return { ...reasoning, content: summary };
  } catch (error) {
    console.warn('[reasoning_compression] Failed to compress reasoning:', error);
    return reasoning;
  }
};
