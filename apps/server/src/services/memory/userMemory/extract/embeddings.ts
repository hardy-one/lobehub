import { DEFAULT_USER_MEMORY_EMBEDDING_DIMENSIONS } from '@lobechat/const';
import type { Embeddings, ModelRuntime, OpenAIChatMessage } from '@lobechat/model-runtime';
import { SpanStatusCode } from '@lobechat/observability-otel/api';
import {
  ATTR_GEN_AI_OPERATION_NAME,
  ATTR_GEN_AI_REQUEST_MODEL,
} from '@lobechat/observability-otel/gen-ai';
import { tracer } from '@lobechat/observability-otel/modules/memory-user-memory';
import { attributesCommon } from '@lobechat/observability-otel/node';
import { RequestTrigger } from '@lobechat/types';

import { trimBasedOnBatchProbe } from '@/utils/chunkers';
import { encodeAsync } from '@/utils/tokenizer';
import { trimEmbeddingInput } from '@/utils/tokenizer/embedding';

import type { MemoryExtractionExecutorContext } from './context';

export async function countTokens(text: string) {
  const normalized = text.trim();
  if (!normalized) return 0;

  return await encodeAsync(normalized);
}

export async function trimTextToTokenLimit(text: string, tokenLimit?: number) {
  return trimBasedOnBatchProbe(text, tokenLimit);
}

/**
 * Sentence terminators and line breaks. Deliberately narrower than `\p{Punctuation}`: hyphens,
 * commas and colons are not sentence ends, and cutting after them would leave a half word or a
 * dangling clause in the material.
 */
const SENTENCE_BOUNDARY_SPLIT_REGEXP = /(?<=[.!?。！？…]|\n)\s*/gu;

/**
 * Tail-trims `text` to `tokenLimit`, starting the kept tail right after a sentence terminator or a
 * line break. Used where the prompt quotes the text as evidence (personality material): a raw
 * token cut there would open the quote mid-sentence.
 *
 * The newest end of the message is always preserved. If not even the last sentence fits, the
 * shared hard truncation is the last resort, so the newest message is never dropped outright.
 */
export async function trimTextToTokenLimitAtSentenceBoundary(text: string, tokenLimit?: number) {
  if (!tokenLimit || tokenLimit <= 0) return text;

  const boundaries = [0];
  for (const match of text.matchAll(SENTENCE_BOUNDARY_SPLIT_REGEXP)) {
    const boundary = (match.index ?? 0) + match[0].length;
    if (boundary > boundaries.at(-1)!) boundaries.push(boundary);
  }
  boundaries.push(text.length);

  let start = boundaries.length - 1;
  let tokenCount = 0;
  for (let index = boundaries.length - 2; index >= 0; index -= 1) {
    const nextTokenCount =
      tokenCount + (await countTokens(text.slice(boundaries[index], boundaries[index + 1])));
    if (nextTokenCount > tokenLimit) break;

    tokenCount = nextTokenCount;
    start = index;
  }

  if (start < boundaries.length - 1) {
    return text.slice(boundaries[start]).trim();
  }

  return trimBasedOnBatchProbe(text, { tokenLimit, tryChunkingByPunctuation: false });
}

export interface TrimConversationsToTokenLimitOptions {
  /**
   * Cut the straddling message on a sentence or line boundary instead of a raw token cut. Off by
   * default: the five-layer extractor keeps its shipped trimming behavior.
   */
  sentenceBoundary?: boolean;
}

export async function trimConversationsToTokenLimit<T extends OpenAIChatMessage>(
  /**
   * Only the two token helpers are read here, so callers outside the topic-extraction executor
   * (personality extraction) pass those two functions instead of a whole fake context.
   */
  ctx: Pick<MemoryExtractionExecutorContext, 'countTokens' | 'trimTextToTokenLimit'>,
  conversations: (T & { createdAt: Date })[],
  tokenLimit?: number,
  options?: TrimConversationsToTokenLimitOptions,
) {
  if (!tokenLimit || tokenLimit <= 0) return conversations;

  let remaining = tokenLimit;
  const trimmed: (T & { createdAt: Date })[] = [];

  for (let i = conversations.length - 1; i >= 0 && remaining > 0; i -= 1) {
    const conversation = conversations[i];
    // TODO: we might need to think about how to deal with non-string contents
    // as multi-modal models become more prevalent
    const content =
      typeof conversation.content === 'string'
        ? conversation.content
        : JSON.stringify(conversation.content);

    const tokenCount = await ctx.countTokens(content);
    if (tokenCount <= remaining) {
      trimmed.push(conversation);
      remaining -= tokenCount;
      continue;
    }

    const trimmedContent =
      typeof conversation.content === 'string'
        ? options?.sentenceBoundary
          ? await trimTextToTokenLimitAtSentenceBoundary(conversation.content, remaining)
          : await ctx.trimTextToTokenLimit(conversation.content, remaining)
        : conversation.content;

    if (trimmedContent && remaining > 0) {
      trimmed.push({ ...conversation, content: trimmedContent });
    }

    break;
  }

  return trimmed.reverse();
}

export async function generateEmbeddings(
  runtimes: ModelRuntime,
  model: string,
  texts: Array<string | undefined | null>,
  userId: string,
  tokenLimit?: number,
) {
  const attributes = {
    [ATTR_GEN_AI_OPERATION_NAME]: 'embed',
    [ATTR_GEN_AI_REQUEST_MODEL]: model,
    memory_embedding_token_limit: tokenLimit ?? undefined,
    ...attributesCommon(),
  };

  return tracer.startActiveSpan('gen_ai.embed', { attributes }, async (span) => {
    const requests: { index: number; text: string }[] = [];
    for (const [index, text] of texts.entries()) {
      if (typeof text !== 'string') continue;

      const trimmed = await trimEmbeddingInput(text, model, tokenLimit);
      if (!trimmed.trim()) continue;

      requests.push({ index, text: trimmed });
    }

    span.setAttribute('memory.embedding.text_count', texts.length);
    span.setAttribute('memory.embedding.request_count', requests.length);

    if (requests.length === 0) {
      span.setStatus({ code: SpanStatusCode.OK, message: 'empty_requests' });
      span.end();
      return texts.map(() => null);
    }

    try {
      const response = await runtimes.embeddings(
        {
          dimensions: DEFAULT_USER_MEMORY_EMBEDDING_DIMENSIONS,
          input: requests.map((item) => item.text),
          model,
        },
        { metadata: { trigger: RequestTrigger.Memory }, user: userId },
      );

      const vectors = texts.map<Embeddings | null>(() => null);
      response?.forEach((embedding, idx) => {
        const request = requests[idx];
        if (request) {
          vectors[request.index] = embedding;
        }
      });

      span.setAttribute('memory.embedding.response_count', response?.length ?? 0);
      span.setStatus({ code: SpanStatusCode.OK });

      return vectors;
    } catch (error) {
      span.setStatus({
        code: SpanStatusCode.ERROR,
        message: error instanceof Error ? error.message : 'Failed to generate embeddings',
      });
      span.recordException(error as Error);
      console.error('[memory-extraction] failed to generate embeddings', error, 'model:', model);

      return texts.map(() => null);
    } finally {
      span.end();
    }
  });
}
