import { describe, expect, it } from 'vitest';

import type { TopicListItem } from '@/services/topic';
import type { HomeStore } from '@/store/home/store';

import { HOME_INBOX_KEY } from './projection';
import { homeInboxSelectors } from './selectors';

const stateWithTopics = (rows?: TopicListItem[]) =>
  ({ homeInboxTopicsMap: rows ? { [HOME_INBOX_KEY]: rows } : {} }) as HomeStore;

const topic = (id: string, trigger: TopicListItem['trigger']) => ({ id, trigger }) as TopicListItem;

describe('homeInboxSelectors.inboxTopics', () => {
  it('excludes verify topics and preserves chat, task and untagged topics without changing the replica', () => {
    const rows = [
      topic('verify-check', 'verify'),
      topic('conversation', 'chat'),
      topic('task-run', 'task'),
      topic('untagged', null),
    ];
    const state = stateWithTopics(rows);

    expect(homeInboxSelectors.inboxTopics(state)).toEqual(rows.slice(1));
    expect(state.homeInboxTopicsMap[HOME_INBOX_KEY]).toBe(rows);
    expect(rows).toHaveLength(4);
  });

  it('returns undefined until initialized', () => {
    expect(homeInboxSelectors.inboxTopics(stateWithTopics())).toBeUndefined();
  });

  it('preserves an initialized empty inbox', () => {
    expect(homeInboxSelectors.inboxTopics(stateWithTopics([]))).toEqual([]);
  });
});
