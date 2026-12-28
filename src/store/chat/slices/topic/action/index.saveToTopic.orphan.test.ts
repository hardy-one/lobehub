import { act, renderHook } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { useChatStore } from '../../../store';
import { messageMapKey } from '../../../utils/messageMapKey';

vi.mock('@/services/topic', () => ({
  topicService: {
    createTopic: vi.fn().mockResolvedValue('tpc_saved'),
    getTopics: vi.fn().mockResolvedValue([]),
  },
}));

vi.mock('i18next', () => ({
  t: vi.fn((key: string) => key),
}));

const draftKey = (agentId = 'agent-1') => messageMapKey({ agentId });

const setupDraft = ({
  dbMessages,
  displayMessages,
  agentId = 'agent-1',
}: {
  agentId?: string;
  dbMessages: any[];
  displayMessages: any[];
}) => {
  act(() => {
    useChatStore.setState({
      activeAgentId: agentId,
      activeGroupId: undefined,
      activeThreadId: undefined,
      activeTopicId: undefined,
      creatingTopic: false,
      dbMessagesMap: { [draftKey(agentId)]: dbMessages },
      messagesMap: { [draftKey(agentId)]: displayMessages },
    });
  });
};

describe('saveToTopic orphan draft regression', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('collects folded child message ids from the raw draft bucket', async () => {
    const { topicService } = await import('@/services/topic');
    const { result } = renderHook(() => useChatStore());
    const raw = [
      { id: 'msg_user', role: 'user', content: 'hello' },
      { id: 'msg_assistant', role: 'assistant', content: '' },
      { id: 'msg_tool', role: 'tool', content: 'tool result' },
      { id: 'msg_followup', role: 'assistant', content: 'done' },
    ];
    // The displayed draft folds the assistant/tool/followup chain into one group row.
    const displayed = [
      raw[0],
      {
        id: 'msg_assistant',
        role: 'assistantGroup',
        children: [
          { id: 'msg_assistant', role: 'assistant' },
          { id: 'msg_tool', role: 'tool' },
          { id: 'msg_followup', role: 'assistant' },
        ],
      },
    ];
    setupDraft({ dbMessages: raw, displayMessages: displayed });
    const summarySpy = vi
      .spyOn(result.current, 'summaryTopicTitle')
      .mockResolvedValue(undefined as never);

    const topicId = await result.current.saveToTopic();

    expect(topicId).toBe('tpc_saved');
    expect(topicService.createTopic).toHaveBeenCalledTimes(1);
    expect(topicService.createTopic).toHaveBeenCalledWith(
      expect.objectContaining({
        messages: ['msg_user', 'msg_assistant', 'msg_tool', 'msg_followup'],
      }),
    );
    expect(summarySpy).toHaveBeenCalledWith('tpc_saved', displayed);
    expect(useChatStore.getState().activeTopicId).toBeUndefined();
  });

  it('creates only one topic when saveToTopic is triggered three times concurrently', async () => {
    const { topicService } = await import('@/services/topic');
    const { result } = renderHook(() => useChatStore());
    vi.spyOn(result.current, 'summaryTopicTitle').mockResolvedValue(undefined as never);
    const raw = [{ id: 'msg_user', role: 'user', content: 'hello' }];
    setupDraft({ dbMessages: raw, displayMessages: raw });

    await Promise.all([
      result.current.saveToTopic(),
      result.current.saveToTopic(),
      result.current.saveToTopic(),
    ]);

    expect(topicService.createTopic).toHaveBeenCalledTimes(1);
    expect(useChatStore.getState().creatingTopic).toBe(false);
  });

  it('uses displayed ids including tool result_msg_id when the raw draft bucket is absent', async () => {
    const { topicService } = await import('@/services/topic');
    const { result } = renderHook(() => useChatStore());
    vi.spyOn(result.current, 'summaryTopicTitle').mockResolvedValue(undefined as never);
    const displayed = [
      { id: 'msg_user', role: 'user', content: 'hello' },
      {
        id: 'msg_group',
        role: 'assistantGroup',
        children: [
          {
            id: 'msg_assistant',
            role: 'assistant',
            tools: [
              {
                id: 'tool-1',
                identifier: 'test',
                apiName: 'test',
                arguments: '{}',
                type: 'default',
                result_msg_id: 'msg_tool',
              },
            ],
          },
          { id: 'msg_followup', role: 'assistant' },
        ],
      },
    ];
    setupDraft({ dbMessages: [], displayMessages: displayed });

    await result.current.saveToTopic();

    expect(topicService.createTopic).toHaveBeenCalledWith(
      expect.objectContaining({
        messages: ['msg_user', 'msg_group', 'msg_assistant', 'msg_tool', 'msg_followup'],
      }),
    );
  });
});
