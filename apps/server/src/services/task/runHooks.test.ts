import { agentHookWebhookSchema } from '@lobechat/types';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import type { LobeChatDatabase } from '@/database/type';

import { createTaskRunHooks } from './runHooks';

const { onTopicComplete } = vi.hoisted(() => ({ onTopicComplete: vi.fn() }));

vi.mock('@/server/services/taskLifecycle', () => ({
  TaskLifecycleService: vi.fn().mockImplementation(function () {
    return { onTopicComplete };
  }),
}));

describe('createTaskRunHooks', () => {
  const db = {} as LobeChatDatabase;

  beforeEach(() => {
    vi.clearAllMocks();
    onTopicComplete.mockResolvedValue(undefined);
  });

  it('settles the run through onTopicComplete when it ends', async () => {
    const [hook] = createTaskRunHooks({
      db,
      taskId: 'task-1',
      taskIdentifier: 'T-1',
      trigger: 'manual',
      userId: 'user-1',
    });

    expect(hook.type).toBe('onComplete');

    await hook.handler?.({
      errorMessage: 'boom',
      lastAssistantContent: 'the answer',
      operationId: 'op-1',
      reason: 'done',
      topicId: 'tpc-1',
    } as any);

    expect(onTopicComplete).toHaveBeenCalledWith({
      errorCategory: undefined,
      errorCode: undefined,
      errorMessage: 'boom',
      lastAssistantContent: 'the answer',
      operationId: 'op-1',
      reason: 'done',
      runTrigger: 'manual',
      taskId: 'task-1',
      taskIdentifier: 'T-1',
      topicId: 'tpc-1',
    });
  });

  it('passes the error category that names a plan-gated model refusal', async () => {
    const [hook] = createTaskRunHooks({ db, taskId: 'task-1', taskIdentifier: 'T-1', userId: 'u' });

    await hook.handler?.({
      errorCategory: 'quota',
      errorType: '403',
      operationId: 'op-1',
      reason: 'error',
    } as any);

    expect(onTopicComplete).toHaveBeenCalledWith(
      expect.objectContaining({ errorCategory: 'quota', errorCode: '403' }),
    );
  });

  it('defaults a run that reported no reason to a clean finish', async () => {
    const [hook] = createTaskRunHooks({
      db,
      taskId: 'task-1',
      taskIdentifier: 'T-1',
      userId: 'user-1',
    });

    await hook.handler?.({ operationId: 'op-1', topicId: 'tpc-1' } as any);

    expect(onTopicComplete).toHaveBeenCalledWith(expect.objectContaining({ reason: 'done' }));
  });

  it('carries the run and its workspace in the static webhook body, so a lost socket still settles it', () => {
    // The production callback rebuilds the lifecycle params server-side from
    // this body — it never sees the in-process handler's closure.
    const [hook] = createTaskRunHooks({
      db,
      taskId: 'task-1',
      taskIdentifier: 'T-1',
      trigger: 'schedule',
      userId: 'user-1',
      workspaceId: 'ws-1',
    });

    expect(hook.webhook).toMatchObject({
      body: {
        runTrigger: 'schedule',
        taskId: 'task-1',
        taskIdentifier: 'T-1',
        userId: 'user-1',
        // The runner may not be the Task's creator, so the callback cannot
        // rebuild the scope from the Task row's creator.
        workspaceId: 'ws-1',
      },
      url: '/api/workflows/task/on-topic-complete',
    });
  });

  it('sets a delivery timeout and retry budget that cover a slow settle without outliving the lease', () => {
    const [hook] = createTaskRunHooks({
      db,
      taskId: 'task-1',
      taskIdentifier: 'T-1',
      userId: 'user-1',
    });

    expect(hook.webhook).toMatchObject({
      delivery: 'qstash',
      fallback: 'none',
      retries: 11,
      timeout: 300,
    });
    // The settle lease is 10 minutes: keep the delivery timeout below it and
    // let the retry budget (11 × 60s Retry-After) span past the lease window.
    expect(hook.webhook!.timeout!).toBeGreaterThanOrEqual(240);
    expect(hook.webhook!.timeout!).toBeLessThan(600);
    expect((hook.webhook!.retries ?? 0) * 60).toBeGreaterThanOrEqual(600);
    expect(agentHookWebhookSchema.safeParse(hook.webhook).success).toBe(true);
  });
});
