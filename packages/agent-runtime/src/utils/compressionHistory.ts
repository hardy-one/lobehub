import { countContextTokens } from '@lobechat/context-engine';
import type { ChatToolPayload, UIChatMessage } from '@lobechat/types';

import { getCompressionThreshold } from './tokenCounter';

export const DETERMINISTIC_HISTORY_MAX_TOKENS = 50_000;
export const DETERMINISTIC_HISTORY_RECENT_TOKENS = 20_000;
const DETERMINISTIC_HISTORY_RECENT_RATIO = 0.4;

const MAX_ARG_VALUE_CHARS = 120;
const MAX_RESULT_CHARS = 300;
const MAX_ERROR_CHARS = 600;

const OMITTED_ARG_KEYS = new Set([
  'base64',
  'code',
  'content',
  'data',
  'fileContent',
  'image',
  'images',
  'messages',
  'new_string',
  'old_string',
  'script',
]);

const PREFERRED_ARG_KEYS = [
  'path',
  'file_path',
  'filePath',
  'cwd',
  'workdir',
  'command',
  'cmd',
  'query',
  'pattern',
  'url',
  'urls',
  'loc',
  'startLine',
  'endLine',
  'language',
  'topicId',
  'target',
  'name',
];

export interface DeterministicHistoryBlock {
  text: string;
  tokens: number;
}

export interface DeterministicHistory {
  blocks: DeterministicHistoryBlock[];
  text: string;
  tokens: number;
}

const truncate = (value: string, max: number) => {
  const normalized = value.replaceAll(/\s+/g, ' ').trim();
  if (normalized.length <= max) return normalized;
  return `${normalized.slice(0, max)}…`;
};

const formatValue = (value: unknown): { quoted: boolean; text: string } | undefined => {
  if (typeof value === 'string') return { quoted: true, text: truncate(value, MAX_ARG_VALUE_CHARS) };
  if (typeof value === 'number' || typeof value === 'boolean') {
    return { quoted: false, text: String(value) };
  }
  if (Array.isArray(value)) {
    const items = value
      .filter((item) => typeof item === 'string' || typeof item === 'number')
      .slice(0, 4)
      .map((item) => truncate(String(item), 60));
    return items.length > 0
      ? { quoted: false, text: truncate(`[${items.join(', ')}]`, MAX_ARG_VALUE_CHARS) }
      : undefined;
  }
  return undefined;
};

const formatToolArgs = (raw?: string) => {
  if (!raw?.trim()) return '';

  try {
    const parsed = JSON.parse(raw);
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return `(${truncate(raw, 160)})`;
    }

    const entries = Object.entries(parsed as Record<string, unknown>).filter(
      ([key, value]) => !OMITTED_ARG_KEYS.has(key) && value !== undefined && value !== null,
    );
    entries.sort(([a], [b]) => {
      const ai = PREFERRED_ARG_KEYS.indexOf(a);
      const bi = PREFERRED_ARG_KEYS.indexOf(b);
      return (ai === -1 ? 99 : ai) - (bi === -1 ? 99 : bi);
    });

    const pairs = entries
      .slice(0, 6)
      .map(([key, value]) => {
        const formatted = formatValue(value);
        if (!formatted) return undefined;
        return `${key}=${formatted.quoted ? JSON.stringify(formatted.text) : formatted.text}`;
      })
      .filter(Boolean);

    return pairs.length > 0 ? `(${pairs.join(', ')})` : '';
  } catch {
    return `(${truncate(raw, 160)})`;
  }
};

const toolName = (tool: { apiName?: string; identifier?: string }) =>
  [tool.identifier, tool.apiName].filter(Boolean).join('.') || 'unknown';

const formatCall = (tool: ChatToolPayload) =>
  `${toolName(tool)}${formatToolArgs(tool.arguments)}`;

const errorText = (message: UIChatMessage) => {
  const error = message.pluginError ?? (message.pluginState as { error?: unknown } | undefined)?.error;
  if (!error) return undefined;
  if (typeof error === 'string') return error;
  if (typeof error === 'object') {
    const value = error as { message?: unknown; body?: { message?: unknown } };
    if (typeof value.message === 'string') return value.message;
    if (typeof value.body?.message === 'string') return value.body.message;
    try {
      return JSON.stringify(error);
    } catch {
      return String(error);
    }
  }
  return String(error);
};

const summarizeResult = (message: UIChatMessage) => {
  const raw = message.content?.trim() ?? '';
  const error = errorText(message);
  const isError =
    Boolean(error) ||
    /^\s*(assertionerror|error|exception|failed|panic|traceback|exit code [1-9])/i.test(raw);

  if (isError) {
    const lines = (error || raw)
      .split('\n')
      .map((line) => line.trim())
      .filter(Boolean);
    const keyLines = lines.filter((line) =>
      /error|exception|failed|traceback|exit code|not found|denied/i.test(line),
    );
    return `[error] ${truncate((keyLines.length > 0 ? keyLines : lines).join(' | ') || raw, MAX_ERROR_CHARS)}`;
  }

  if (!raw) return '[ok]';
  if (raw.length <= MAX_RESULT_CHARS) return `[ok] ${truncate(raw, MAX_RESULT_CHARS)}`;
  return `[ok] ${raw.slice(0, 200).replaceAll(/\s+/g, ' ')} … ${raw.slice(-100).replaceAll(/\s+/g, ' ')} [${raw.length} chars]`;
};

/**
 * Deterministic history uses raw token counts as a coarse local cap rather
 * than the drift-adjusted context-trigger accounting.
 */
export const estimateHistoryTokens = (text: string) =>
  countContextTokens({
    messages: [{ content: text, role: 'user' } as UIChatMessage],
    options: { driftMultiplier: 1 },
  }).rawTotal;

/**
 * Resolve the deterministic-history budget for the active model window.
 * The fixed constants are upper bounds; smaller context windows must not
 * compress into content that would still exceed their window.
 */
export const getDeterministicHistoryBudget = ({
  maxWindowToken,
}: {
  maxWindowToken?: number;
} = {}) => {
  const threshold = getCompressionThreshold({ maxWindowToken });
  const maxTokens = Math.min(DETERMINISTIC_HISTORY_MAX_TOKENS, threshold);
  const recentTokens = Math.min(
    DETERMINISTIC_HISTORY_RECENT_TOKENS,
    Math.floor(maxTokens * DETERMINISTIC_HISTORY_RECENT_RATIO),
  );
  return { maxTokens, recentTokens };
};

const makeBlock = (text: string): DeterministicHistoryBlock => ({
  text,
  tokens: estimateHistoryTokens(text),
});

export const joinHistoryBlocks = (blocks: DeterministicHistoryBlock[]) =>
  blocks.map((block) => block.text).join('\n');

export const keepRecentHistoryBlocks = (
  blocks: DeterministicHistoryBlock[],
  recentBudget: number,
) => {
  let recentTokens = 0;
  let start = blocks.length;

  for (let index = blocks.length - 1; index >= 0; index--) {
    const blockTokens = blocks[index].tokens;
    if (recentTokens + blockTokens > recentBudget) break;
    recentTokens += blockTokens;
    start = index;
  }

  return blocks.slice(start);
};

/**
 * Keep whole message blocks from the newest end up to the recent budget.
 * If even the newest block does not fit, everything goes to the summary.
 */
export const splitDeterministicHistory = (
  history: DeterministicHistory,
  recentBudget = DETERMINISTIC_HISTORY_RECENT_TOKENS,
) => {
  const recent = keepRecentHistoryBlocks(history.blocks, recentBudget);
  return {
    older: history.blocks.slice(0, history.blocks.length - recent.length),
    recent,
  };
};

export interface CompressionSummaryPlan {
  deterministicContent?: string;
  existingSummary?: string;
  hasContent: boolean;
  needsSummary: boolean;
  olderHistoryText: string;
  recentHistoryText: string;
}

/**
 * Resolve what the summary step should hand back for a compression:
 * deterministic history alone, or an LLM summary of older history followed by
 * the recent deterministic blocks.
 */
export const planCompressionSummary = ({
  existingSummary,
  maxWindowToken,
  messages,
}: {
  existingSummary?: string;
  maxWindowToken?: number;
  messages: UIChatMessage[];
}): CompressionSummaryPlan => {
  const deterministicHistory = buildDeterministicHistory({ messages });
  const normalizedExistingSummary = existingSummary?.trim() || undefined;
  const hasContent = Boolean(deterministicHistory.text.trim() || normalizedExistingSummary);
  const { maxTokens, recentTokens } = getDeterministicHistoryBudget({ maxWindowToken });
  const totalTokens =
    deterministicHistory.tokens +
    (normalizedExistingSummary ? estimateHistoryTokens(normalizedExistingSummary) : 0);

  if (totalTokens <= maxTokens) {
    return {
      deterministicContent: [normalizedExistingSummary, deterministicHistory.text]
        .filter(Boolean)
        .join('\n'),
      existingSummary: normalizedExistingSummary,
      hasContent,
      needsSummary: false,
      olderHistoryText: '',
      recentHistoryText: '',
    };
  }

  const { older, recent } = splitDeterministicHistory(deterministicHistory, recentTokens);
  return {
    existingSummary: normalizedExistingSummary,
    hasContent,
    needsSummary: true,
    olderHistoryText: joinHistoryBlocks(older),
    recentHistoryText: joinHistoryBlocks(recent),
  };
};

export const composeCompressionSummary = (summaryText: string, recentHistoryText: string) =>
  [summaryText.trim(), recentHistoryText].filter(Boolean).join('\n\n');

export const buildDeterministicHistory = ({
  messages,
}: {
  messages: UIChatMessage[];
}): DeterministicHistory => {
  const blocks: DeterministicHistoryBlock[] = [];
  const pendingByCallId = new Map<string, number>();
  const pendingByName = new Map<string, number[]>();
  const pendingByIndex = new Map<number, { callId: string; name: string }>();
  const consumedCallIds = new Set<string>();

  const clearPending = (index: number) => {
    const pending = pendingByIndex.get(index);
    if (!pending) return;
    if (pendingByCallId.get(pending.callId) === index) {
      pendingByCallId.delete(pending.callId);
    }
    consumedCallIds.add(pending.callId);
    const list = pendingByName.get(pending.name);
    if (list) {
      const position = list.indexOf(index);
      if (position >= 0) list.splice(position, 1);
      if (list.length === 0) pendingByName.delete(pending.name);
    }
    pendingByIndex.delete(index);
  };

  for (const message of messages) {
    if (message.role === 'system') continue;

    if (message.role === 'user') {
      if (message.content) blocks.push(makeBlock(`[User]\n${message.content}`));
      continue;
    }

    if (message.role === 'compressedGroup') {
      if (message.content) blocks.push(makeBlock(`[Summary]\n${message.content}`));
      continue;
    }

    if (message.role === 'assistant') {
      if (message.content) blocks.push(makeBlock(`[Assistant]\n${message.content}`));

      for (const tool of message.tools ?? []) {
        const index =
          blocks.push(makeBlock(`[Tool] ${formatCall(tool)} → [pending]`)) - 1;
        const name = tool.apiName ?? '';
        // A provider may reuse a call id in a later turn; the new call owns it.
        consumedCallIds.delete(tool.id);
        pendingByCallId.set(tool.id, index);
        pendingByIndex.set(index, { callId: tool.id, name });
        const list = pendingByName.get(name) ?? [];
        list.push(index);
        pendingByName.set(name, list);
      }
      continue;
    }

    if (message.role === 'tool') {
      const name = message.plugin ? toolName(message.plugin) : 'unknown';
      const toolNameKey = message.plugin?.apiName ?? '';
      const callId = message.tool_call_id || undefined;
      let index = callId ? pendingByCallId.get(callId) : undefined;

      if (index === undefined) {
        // A result whose call id was already consumed must not fall back to
        // another same-name call.
        const alreadyConsumed = Boolean(callId && consumedCallIds.has(callId));
        if (!alreadyConsumed) {
          const list = pendingByName.get(toolNameKey);
          if (list && list.length > 0) index = list[0];
        }
      }

      if (index === undefined) {
        blocks.push(makeBlock(`[Tool] ${name} → ${summarizeResult(message)}`));
      } else {
        const action = blocks[index].text.replace(/ → \[pending\]$/, '');
        blocks[index] = makeBlock(`${action} → ${summarizeResult(message)}`);
        clearPending(index);
      }
      continue;
    }

    if (message.content) {
      blocks.push(makeBlock(`[Role: ${message.role}]\n${message.content}`));
    }
  }

  const text = joinHistoryBlocks(blocks);
  return { blocks, text, tokens: estimateHistoryTokens(text) };
};
