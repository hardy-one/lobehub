import type { UIChatMessage } from '@lobechat/types';

import { messageMapKey } from '../../utils/messageMapKey';

export interface DraftMessageContext {
  activeAgentId?: string;
  activeGroupId?: string | null;
  activeThreadId?: string | null;
  activeTopicId?: string | null;
  dbMessagesMap: Record<string, UIChatMessage[]>;
  messagesMap: Record<string, UIChatMessage[]>;
}

export interface SaveToTopicDraft {
  readonly messageIds: string[];
  readonly messages: UIChatMessage[];
}

const collectDisplayedIds = (messages: UIChatMessage[]): string[] => {
  const ids: string[] = [];
  for (const message of messages) {
    if (message.id) ids.push(message.id);
    if (message.children?.length) {
      for (const child of message.children) {
        if (child.id) ids.push(child.id);
      }
    }
    if (message.columns?.length) {
      for (const column of message.columns) {
        ids.push(...collectDisplayedIds(column));
      }
    }
    if (message.compressedMessages?.length) {
      ids.push(...collectDisplayedIds(message.compressedMessages));
    }
  }
  return ids;
};

export const resolveSaveToTopicDraft = (state: DraftMessageContext): SaveToTopicDraft => {
  if (!state.activeAgentId) return { messageIds: [], messages: [] };
  const bucket = messageMapKey({
    agentId: state.activeAgentId,
    groupId: state.activeGroupId ?? undefined,
    threadId: state.activeThreadId ?? undefined,
    topicId: state.activeTopicId ?? undefined,
  });
  const messages = state.messagesMap[bucket] ?? [];
  if (!messages.length) return { messageIds: [], messages: [] };
  const rawMessages = state.dbMessagesMap[bucket];
  const messageIds = rawMessages?.length
    ? rawMessages.map((m) => m.id).filter(Boolean)
    : collectDisplayedIds(messages);
  return { messageIds: [...new Set(messageIds)], messages };
};
