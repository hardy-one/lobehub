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
  const ids = new Set<string>();
  const collect = (items: UIChatMessage[]) => {
    for (const message of items) {
      if (message.id) ids.add(message.id);
      if (message.children?.length) {
        for (const child of message.children) {
          if (child.id) ids.add(child.id);
          if (child.tools?.length) {
            for (const tool of child.tools) {
              if (tool.result_msg_id) ids.add(tool.result_msg_id);
            }
          }
        }
      }
      if (message.columns?.length) {
        for (const column of message.columns) collect(column);
      }
      if (message.compressedMessages?.length) {
        collect(message.compressedMessages);
      }
    }
  };
  collect(messages);
  return [...ids];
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
