import type { UIChatMessage } from '@lobechat/types';
import { afterEach, describe, expect, it, vi } from 'vitest';

import {
  createMessageRefreshCoordinator,
  diffMessageSnapshot,
  getMessageRefreshCoordinator,
} from './messageRefreshCoordinator';

const message = (id: string, value: Partial<UIChatMessage> = {}): UIChatMessage =>
  ({
    content: id,
    createdAt: 1,
    id,
    role: 'assistant',
    updatedAt: 1,
    ...value,
  }) as UIChatMessage;

const deferred = <T>() => {
  let reject!: (reason?: unknown) => void;
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((resolvePromise, rejectPromise) => {
    resolve = resolvePromise;
    reject = rejectPromise;
  });
  return { promise, reject, resolve };
};

const advance = async (ms: number) => {
  await vi.advanceTimersByTimeAsync(ms);
};

afterEach(() => {
  vi.useRealTimers();
});

describe('diffMessageSnapshot', () => {
  it('classifies added messages', () => {
    const next = [message('one'), message('two')];

    expect(diffMessageSnapshot([message('one')], next)).toMatchObject({
      added: ['two'],
      changed: true,
      removed: [],
      updated: [],
    });
  });

  it('classifies edits to an existing message', () => {
    const current = [message('one', { content: 'old' })];
    const next = [message('one', { content: 'new' })];

    expect(diffMessageSnapshot(current, next)).toMatchObject({
      added: [],
      changed: true,
      removed: [],
      updated: ['one'],
    });
  });

  it('classifies a deletion', () => {
    const current = [message('one'), message('two')];

    expect(diffMessageSnapshot(current, [message('one')])).toMatchObject({
      added: [],
      changed: true,
      removed: ['two'],
      updated: [],
    });
  });

  it('classifies a tool status update as an edit without duplicating the row', () => {
    const current = [
      message('tool', {
        pluginState: { status: 'running' },
        role: 'tool',
        tool_call_id: 'call-1',
      }),
    ];
    const next = [
      message('tool', {
        pluginState: { status: 'ended' },
        role: 'tool',
        tool_call_id: 'call-1',
      }),
    ];

    const delta = diffMessageSnapshot(current, next);
    expect(delta.added).toEqual([]);
    expect(delta.removed).toEqual([]);
    expect(delta.updated).toEqual(['tool']);
    expect(delta.unchanged).toBe(0);
  });

  it('detects reordering and treats an identical snapshot as settled', () => {
    expect(
      diffMessageSnapshot([message('one'), message('two')], [message('two'), message('one')]),
    ).toMatchObject({
      changed: true,
      reordered: true,
    });

    expect(
      diffMessageSnapshot([message('one'), message('two')], [message('one'), message('two')]),
    ).toEqual({
      added: [],
      changed: false,
      removed: [],
      reordered: false,
      unchanged: 2,
      updated: [],
    });
  });
});

describe('createMessageRefreshCoordinator', () => {
  it('coalesces a short burst into one full-topic read', async () => {
    vi.useFakeTimers();
    const messages = [message('one')];
    const read = vi.fn().mockResolvedValue(messages);
    const replaceMessages = vi.fn();
    const coordinator = createMessageRefreshCoordinator({
      coalesceMs: 10,
      context: { agentId: 'agent-1', scope: 'main', topicId: 'topic-1' },
      getCurrentMessages: () => [],
      read,
      replaceMessages,
    });

    const first = coordinator.refresh({ reason: 'tool_end', skipWorks: true });
    const second = coordinator.refresh({ reason: 'execution_complete', skipWorks: true });
    const third = coordinator.refresh({ reason: 'intervention_response', skipWorks: true });

    await advance(10);

    await expect(Promise.all([first, second, third])).resolves.toEqual([
      messages,
      messages,
      messages,
    ]);
    expect(read).toHaveBeenCalledTimes(1);
    expect(read).toHaveBeenCalledWith({ skipWorks: true });
    expect(replaceMessages).toHaveBeenCalledTimes(1);
    expect(coordinator.stats()).toMatchObject({
      batches: 1,
      coalesced: 2,
      reads: 1,
      requested: 3,
    });
  });

  it('keeps the coordinator cache bounded by dropping idle conversations', () => {
    const get = () => ({ dbMessagesMap: {} }) as never;
    const first = getMessageRefreshCoordinator(get, {
      agentId: 'agent-1',
      scope: 'main',
      topicId: 'topic-0',
    });

    for (let index = 1; index <= 40; index += 1) {
      getMessageRefreshCoordinator(get, {
        agentId: 'agent-1',
        scope: 'main',
        topicId: `topic-${index}`,
      });
    }

    // `topic-0` was idle, so it was the first entry evicted; asking for it again builds a fresh one.
    expect(
      getMessageRefreshCoordinator(get, { agentId: 'agent-1', scope: 'main', topicId: 'topic-0' }),
    ).not.toBe(first);
  });

  it('runs one trailing read for requests that arrive during an in-flight read', async () => {
    vi.useFakeTimers();
    const firstRead = deferred<UIChatMessage[]>();
    const trailingRead = deferred<UIChatMessage[]>();
    const read = vi
      .fn()
      .mockImplementationOnce(() => firstRead.promise)
      .mockImplementationOnce(() => trailingRead.promise);
    const coordinator = createMessageRefreshCoordinator({
      coalesceMs: 10,
      context: { agentId: 'agent-1', scope: 'main', topicId: 'topic-1' },
      getCurrentMessages: () => [],
      read,
      replaceMessages: vi.fn(),
    });

    const first = coordinator.refresh({ reason: 'tool_end', skipWorks: true });
    await advance(10);
    expect(read).toHaveBeenCalledTimes(1);

    const second = coordinator.refresh({ reason: 'execution_complete', skipWorks: true });
    const third = coordinator.refresh({ reason: 'notify_update' });
    firstRead.resolve([message('first')]);
    await expect(first).resolves.toEqual([message('first')]);

    await vi.waitFor(() => expect(read).toHaveBeenCalledTimes(2));
    trailingRead.resolve([message('trailing')]);
    await expect(Promise.all([second, third])).resolves.toEqual([
      [message('trailing')],
      [message('trailing')],
    ]);

    // The trailing batch needs the Work summaries because notify_update omitted skipWorks.
    expect(read).toHaveBeenLastCalledWith({ skipWorks: false });
    expect(coordinator.stats()).toMatchObject({ batches: 2, coalesced: 1, reads: 2 });
  });

  it('drops an in-flight read after a pushed snapshot becomes newer', async () => {
    vi.useFakeTimers();
    const read = deferred<UIChatMessage[]>();
    const replaceMessages = vi.fn();
    const coordinator = createMessageRefreshCoordinator({
      coalesceMs: 10,
      context: { agentId: 'agent-1', scope: 'main', topicId: 'topic-1' },
      getCurrentMessages: () => [],
      read: vi.fn(() => read.promise),
      replaceMessages,
    });

    const refresh = coordinator.refresh({ reason: 'tool_end', skipWorks: true });
    await advance(10);
    coordinator.notePushedSnapshot();
    read.resolve([message('stale')]);

    await expect(refresh).resolves.toBeUndefined();
    expect(replaceMessages).not.toHaveBeenCalled();
  });

  it('drops a terminal read once a newer operation owns the conversation', async () => {
    vi.useFakeTimers();
    let superseded = false;
    const coordinator = createMessageRefreshCoordinator({
      coalesceMs: 10,
      context: { agentId: 'agent-1', scope: 'main', topicId: 'topic-1' },
      getCurrentMessages: () => [],
      read: vi.fn().mockResolvedValue([message('stale')]),
      replaceMessages: vi.fn(),
    });

    const refresh = coordinator.refresh({
      immediate: true,
      isSuperseded: () => superseded,
      reason: 'agent_runtime_end',
    });
    superseded = true;

    await expect(refresh).resolves.toBeUndefined();
  });

  it('rejects a failed batch and still runs the next pending request', async () => {
    vi.useFakeTimers();
    const retry = deferred<UIChatMessage[]>();
    const read = vi
      .fn()
      .mockRejectedValueOnce(new Error('offline'))
      .mockImplementationOnce(() => retry.promise);
    const coordinator = createMessageRefreshCoordinator({
      coalesceMs: 10,
      context: { agentId: 'agent-1', scope: 'main', topicId: 'topic-1' },
      getCurrentMessages: () => [],
      read,
      replaceMessages: vi.fn(),
    });

    const failed = coordinator.refresh({ reason: 'tool_end', skipWorks: true });
    const failedExpectation = expect(failed).rejects.toThrow('offline');
    await advance(10);
    await failedExpectation;

    const retryResult = coordinator.refresh({ reason: 'notify_update' });
    await advance(10);
    retry.resolve([message('retry')]);
    await expect(retryResult).resolves.toEqual([message('retry')]);
  });
});
