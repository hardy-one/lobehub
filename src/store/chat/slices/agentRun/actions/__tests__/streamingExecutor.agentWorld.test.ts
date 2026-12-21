import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { useAgentStore } from '@/store/agent';
import { useAiInfraStore } from '@/store/aiInfra';

import { useChatStore } from '../../../../store';
import { TEST_IDS } from './fixtures';
import { resetTestEnvironment, setupMockSelectors, spyOnMessageService } from './helpers';

vi.mock('@/utils/localStorage', () => {
  class AsyncLocalStorage<State> {
    getFromLocalStorageSync(): State {
      return {} as State;
    }

    async getFromLocalStorage(): Promise<State> {
      return {} as State;
    }

    async saveToLocalStorage(): Promise<void> {
      return undefined;
    }
  }

  return { AsyncLocalStorage };
});

const params = {
  agentId: TEST_IDS.SESSION_ID,
  messages: [],
  parentMessageId: TEST_IDS.USER_MESSAGE_ID,
  topicId: TEST_IDS.TOPIC_ID,
};

beforeEach(() => {
  resetTestEnvironment();
  setupMockSelectors();
  spyOnMessageService();
  act(() => {
    useAgentStore.setState({ availableAgents: [] });
    useAiInfraStore.setState({ isInitAiProviderRuntimeState: true });
  });
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe('internal_createAgentState world snapshot', () => {
  it('snapshots the resolved agent config on a client run', () => {
    const { result } = renderHook(() => useChatStore());
    const { state } = result.current.internal_createAgentState(params);

    expect(state.world?.agent?.chatConfig?.enableReasoningCompression).toBe(false);
  });

  it('keeps the world snapshot when a run is resumed', () => {
    const { result } = renderHook(() => useChatStore());
    const { state } = result.current.internal_createAgentState(params);
    const resumed = result.current.internal_createAgentState({
      ...params,
      initialState: state,
      parentMessageId: TEST_IDS.ASSISTANT_MESSAGE_ID,
    });

    expect(resumed.state.world).toBe(state.world);
  });
});
