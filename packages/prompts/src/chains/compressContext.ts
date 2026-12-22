import type { ChatStreamPayload } from '@lobechat/types';

import {
  buildCompressContextUserPrompt,
  compressContextSystemPrompt,
} from '../prompts';

export interface CompressContextChainOptions {
  /** Recent messages stay verbatim after the summary, outside the history. */
  hasKeptRecentHistory?: boolean;
}

/**
 * Chain for compressing conversation context into a summary
 * Used when the deterministic history exceeds the model-scaled cap
 *
 * @param history - Pre-serialized deterministic history to summarize.
 * @param existingSummary - Content of the summaries this one supersedes; several
 *   are joined oldest first. When present, the model updates them instead of
 *   writing a summary from scratch.
 */
export const chainCompressContext = (
  history: string,
  existingSummary?: string,
  { hasKeptRecentHistory }: CompressContextChainOptions = {},
): Partial<ChatStreamPayload> => {
  const hasExistingSummary = Boolean(existingSummary?.trim());

  return {
    messages: [
      {
        content: compressContextSystemPrompt,
        role: 'system',
      },
      {
        content: [
          hasExistingSummary && `<existing_summary>\n${existingSummary}\n</existing_summary>`,
          `<chat_history>\n${history}\n</chat_history>`,
          buildCompressContextUserPrompt({ hasExistingSummary, hasKeptRecentHistory }),
        ]
          .filter(Boolean)
          .join('\n\n'),
        role: 'user',
      },
    ],
  };
};
