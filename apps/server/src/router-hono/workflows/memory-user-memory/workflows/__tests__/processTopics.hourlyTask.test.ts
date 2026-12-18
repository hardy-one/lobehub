import { LayersEnum, MemorySourceType } from '@lobechat/types';
import { WorkflowAbort } from '@upstash/workflow';
import debug from 'debug';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { createStepRunner } from '@/server/workflows/testing/stepContext';

import { processTopicsHandler } from '../processTopics';

const mocks = vi.hoisted(() => ({
  appendUserMemoryWorkflowRunIds: vi.fn(),
  checkGuard: vi.fn(),
  isHourlyMemoryExtractionCancellationRequested: vi.fn(),
  triggerPersonaUpdate: vi.fn(),
  triggerPersonalityUpdate: vi.fn(),
  triggerProcessTopic: vi.fn(),
}));

vi.mock('@lobechat/observability-otel/modules/upstash-workflow', () => ({
  buildUpstashWorkflowMetricAttributes: vi.fn(function () {
    return {};
  }),
  tracer: {
    startActiveSpan: vi.fn(function (_name: string, callback: (span: unknown) => unknown) {
      return callback({
        end: vi.fn(),
        recordException: vi.fn(),
        setAttributes: vi.fn(),
        setStatus: vi.fn(),
      });
    }),
  },
}));

vi.mock('@/server/globalConfig/parseMemoryExtractionConfig', () => ({
  parseMemoryExtractionConfig: () => ({
    upstashWorkflowExtraHeaders: {},
  }),
}));

vi.mock('@/server/services/memory/userMemory/extract', () => ({
  buildWorkflowPayloadInput: (payload: unknown) => payload,
  MemoryExtractionWorkflowService: {
    triggerPersonaUpdate: mocks.triggerPersonaUpdate,
    triggerPersonalityUpdate: mocks.triggerPersonalityUpdate,
    triggerProcessTopic: mocks.triggerProcessTopic,
  },
  normalizeMemoryExtractionPayload: (payload: Record<string, unknown>) => ({
    ...payload,
    forceAll: payload.forceAll ?? false,
    forceTopics: payload.forceTopics ?? false,
    layers: payload.layers ?? [],
    mode: payload.mode ?? 'workflow',
    sources: payload.sources ?? [],
    topicFanoutCount: payload.topicFanoutCount ?? 0,
    topicIds: payload.topicIds ?? [],
    userIds: payload.userIds ?? [],
  }),
}));

vi.mock('@/database/models/asyncTask', () => ({
  AsyncTaskModel: vi.fn(function () {
    return {
      appendUserMemoryWorkflowRunIds: mocks.appendUserMemoryWorkflowRunIds,
      isHourlyMemoryExtractionCancellationRequested:
        mocks.isHourlyMemoryExtractionCancellationRequested,
    };
  }),
}));

vi.mock('@/database/server', () => ({
  getServerDB: vi.fn(async () => ({
    query: {
      asyncTasks: {
        findFirst: vi.fn(async () => ({ userId: 'hourly-task-user', workspaceId: null })),
      },
    },
  })),
}));

vi.mock('../runGuard', () => ({
  checkGuard: mocks.checkGuard,
  ensureWorkflowStarted: vi.fn().mockResolvedValue({ started: true }),
}));

const createContext = (requestPayload: Record<string, unknown>) => ({
  requestPayload,
  run: createStepRunner(),
});

const PERSONA_STEP_NAME = 'memory:user-memory:users:u1';
const PERSONALITY_STEP_NAME = 'memory:user-memory:users:u1:personality';

const blockedGuardResult = (scope: string) => ({
  block: { matchedKey: 'guard:key', scope },
  response: {
    message: 'Memory workflow disabled by run guard',
    processedTopics: 0,
    processedUsers: 0,
    skipped: true,
  },
  result: false as const,
});

describe('processTopicsHandler hourly task behavior', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.appendUserMemoryWorkflowRunIds.mockResolvedValue(undefined);
    mocks.checkGuard.mockResolvedValue({ result: true });
    mocks.isHourlyMemoryExtractionCancellationRequested.mockResolvedValue(false);
    mocks.triggerPersonaUpdate.mockResolvedValue({ workflowRunId: 'persona-update-run' });
    mocks.triggerPersonalityUpdate.mockResolvedValue({ workflowRunId: 'personality-update-run' });
    mocks.triggerProcessTopic.mockResolvedValue({ workflowRunId: 'process-topic-run' });
  });

  it('rethrows workflow step aborts without warning by default and logs them in debug mode', async () => {
    const namespace = 'lobe-server:workflows:memory-user-memory:process-topics';
    const previousDebug = debug.disable();
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
    const output = vi.spyOn(debug, 'log').mockImplementation(() => {});
    const abort = new WorkflowAbort('test-step');
    const context = createContext({
      sources: [MemorySourceType.ChatTopic],
      topicIds: ['t1'],
      userIds: ['u1'],
    });
    context.run = vi.fn().mockRejectedValue(abort);

    try {
      await expect(processTopicsHandler(context as never)).rejects.toBe(abort);
      expect(warn).not.toHaveBeenCalled();
      expect(output).not.toHaveBeenCalled();

      debug.enable(namespace);
      await expect(processTopicsHandler(context as never)).rejects.toBe(abort);
      expect(output).toHaveBeenCalledWith(
        expect.stringContaining('workflow aborted:'),
        abort.message,
      );
    } finally {
      debug.disable();
      if (previousDebug) debug.enable(previousDebug);
      warn.mockRestore();
      output.mockRestore();
    }
  });

  it('propagates hourlyTaskId and records process-topic plus persona workflow run ids', async () => {
    /**
     * @example
     * await processTopicsHandler(contextWithHourlyTask);
     */
    const context = createContext({
      baseUrl: 'https://app.example.com',
      hourlyTaskId: '00000000-0000-4000-8000-000000000001',
      sources: [MemorySourceType.ChatTopic],
      topicIds: ['t1'],
      userIds: ['u1'],
    });

    await expect(processTopicsHandler(context as never)).resolves.toMatchObject({
      processedTopics: 1,
      processedUsers: 1,
    });

    expect(mocks.triggerProcessTopic).toHaveBeenCalledWith(
      'u1',
      expect.objectContaining({
        hourlyTaskId: '00000000-0000-4000-8000-000000000001',
        topicIds: ['t1'],
      }),
      { extraHeaders: {} },
    );
    expect(mocks.appendUserMemoryWorkflowRunIds).toHaveBeenCalledWith(
      '00000000-0000-4000-8000-000000000001',
      ['process-topic-run'],
    );
    expect(mocks.triggerPersonaUpdate).toHaveBeenCalledWith('u1', 'https://app.example.com', {
      extraHeaders: {},
      hourlyTaskId: '00000000-0000-4000-8000-000000000001',
    });
    expect(mocks.appendUserMemoryWorkflowRunIds).toHaveBeenCalledWith(
      '00000000-0000-4000-8000-000000000001',
      ['persona-update-run'],
    );
    expect(mocks.triggerPersonalityUpdate).toHaveBeenCalledWith('u1', 'https://app.example.com', {
      extraHeaders: {},
      hourlyTaskId: '00000000-0000-4000-8000-000000000001',
    });
    expect(mocks.appendUserMemoryWorkflowRunIds).toHaveBeenCalledWith(
      '00000000-0000-4000-8000-000000000001',
      ['personality-update-run'],
    );
  });

  it('fans out without the retired experience layer', async () => {
    /**
     * @example
     * The default layer set handed to process-topic no longer contains LayersEnum.Experience.
     */
    const context = createContext({
      baseUrl: 'https://app.example.com',
      sources: [MemorySourceType.ChatTopic],
      topicIds: ['t1'],
      userIds: ['u1'],
    });

    await processTopicsHandler(context as never);

    const [, payload] = mocks.triggerProcessTopic.mock.calls[0];
    expect(payload.layers).toEqual([
      LayersEnum.Context,
      LayersEnum.Preference,
      LayersEnum.Activity,
      LayersEnum.Identity,
    ]);
  });

  it('does not fan out a request that names only the retired experience layer', async () => {
    /**
     * @example
     * Nothing is left to extract, so no process-topic run is triggered for the topic.
     */
    const context = createContext({
      baseUrl: 'https://app.example.com',
      layers: [LayersEnum.Experience],
      sources: [MemorySourceType.ChatTopic],
      topicIds: ['t1'],
      userIds: ['u1'],
    });

    await expect(processTopicsHandler(context as never)).resolves.toMatchObject({ skipped: true });

    expect(mocks.triggerProcessTopic).not.toHaveBeenCalled();
  });

  it('skips topic fan-out and persona update when the hourly task is cancelled', async () => {
    /**
     * @example
     * await expect(processTopicsHandler(context)).resolves.toMatchObject({ skipped: true });
     */
    mocks.isHourlyMemoryExtractionCancellationRequested.mockResolvedValue(true);

    const context = createContext({
      baseUrl: 'https://app.example.com',
      hourlyTaskId: '00000000-0000-4000-8000-000000000001',
      sources: [MemorySourceType.ChatTopic],
      topicIds: ['t1'],
      userIds: ['u1'],
    });

    await expect(processTopicsHandler(context as never)).resolves.toEqual({
      message: 'Hourly memory extraction task cancellation requested, skip topic batch.',
      processedTopics: 0,
      processedUsers: 0,
      skipped: true,
    });
    expect(mocks.triggerProcessTopic).not.toHaveBeenCalled();
    expect(mocks.triggerPersonaUpdate).not.toHaveBeenCalled();
    expect(mocks.triggerPersonalityUpdate).not.toHaveBeenCalled();
  });

  it('keeps both sibling triggers independent when one enqueue fails', async () => {
    mocks.triggerPersonaUpdate.mockRejectedValue(new Error('persona queue unavailable'));

    const context = createContext({
      baseUrl: 'https://app.example.com',
      hourlyTaskId: '00000000-0000-4000-8000-000000000001',
      sources: [MemorySourceType.ChatTopic],
      topicIds: ['t1'],
      userIds: ['u1'],
    });

    await expect(processTopicsHandler(context as never)).resolves.toMatchObject({
      processedTopics: 1,
      processedUsers: 1,
    });

    expect(mocks.triggerPersonalityUpdate).toHaveBeenCalledWith('u1', 'https://app.example.com', {
      extraHeaders: {},
      hourlyTaskId: '00000000-0000-4000-8000-000000000001',
    });
    expect(mocks.appendUserMemoryWorkflowRunIds).toHaveBeenCalledWith(
      '00000000-0000-4000-8000-000000000001',
      ['personality-update-run'],
    );
    expect(mocks.appendUserMemoryWorkflowRunIds).not.toHaveBeenCalledWith(
      '00000000-0000-4000-8000-000000000001',
      ['persona-update-run'],
    );
  });

  it('still triggers personality and logs the failure when persona throws a normal error', async () => {
    const personaError = new Error('persona queue unavailable');
    mocks.triggerPersonaUpdate.mockRejectedValue(personaError);
    const debugLog = captureProcessTopicsDebugLog();

    try {
      const context = createContext({
        baseUrl: 'https://app.example.com',
        hourlyTaskId: '00000000-0000-4000-8000-000000000001',
        sources: [MemorySourceType.ChatTopic],
        topicIds: ['t1'],
        userIds: ['u1'],
      });

      await expect(processTopicsHandler(context as never)).resolves.toMatchObject({
        processedTopics: 1,
        processedUsers: 1,
      });

      expect(mocks.triggerPersonalityUpdate).toHaveBeenCalledTimes(1);
      const logged = debugLogText(debugLog);
      expect(logged).toContain('persona update trigger failed');
      expect(logged).toContain(personaError.message);
      expect(mocks.appendUserMemoryWorkflowRunIds).toHaveBeenCalledWith(
        '00000000-0000-4000-8000-000000000001',
        ['personality-update-run'],
      );
    } finally {
      restoreProcessTopicsDebugLog(debugLog);
    }
  });

  it('still triggers persona when personality throws a normal error', async () => {
    const personalityError = new Error('personality queue unavailable');
    mocks.triggerPersonalityUpdate.mockRejectedValue(personalityError);
    const debugLog = captureProcessTopicsDebugLog();

    try {
      const context = createContext({
        baseUrl: 'https://app.example.com',
        hourlyTaskId: '00000000-0000-4000-8000-000000000001',
        sources: [MemorySourceType.ChatTopic],
        topicIds: ['t1'],
        userIds: ['u1'],
      });

      await expect(processTopicsHandler(context as never)).resolves.toMatchObject({
        processedTopics: 1,
        processedUsers: 1,
      });

      expect(mocks.triggerPersonaUpdate).toHaveBeenCalledTimes(1);
      const logged = debugLogText(debugLog);
      expect(logged).toContain('personality update trigger failed');
      expect(logged).toContain(personalityError.message);
      expect(mocks.appendUserMemoryWorkflowRunIds).toHaveBeenCalledWith(
        '00000000-0000-4000-8000-000000000001',
        ['persona-update-run'],
      );
    } finally {
      restoreProcessTopicsDebugLog(debugLog);
    }
  });

  it('rethrows a WorkflowAbort raised by the persona trigger', async () => {
    const abort = new WorkflowAbort('persona-trigger-from-test');
    mocks.triggerPersonaUpdate.mockRejectedValue(abort);

    const context = createContext({
      baseUrl: 'https://app.example.com',
      hourlyTaskId: '00000000-0000-4000-8000-000000000001',
      sources: [MemorySourceType.ChatTopic],
      topicIds: ['t1'],
      userIds: ['u1'],
    });

    await expect(processTopicsHandler(context as never)).rejects.toBe(abort);
    expect(mocks.triggerPersonalityUpdate).not.toHaveBeenCalled();
  });

  it('rethrows a WorkflowAbort raised by the personality trigger', async () => {
    const abort = new WorkflowAbort('personality-trigger-from-test');
    mocks.triggerPersonalityUpdate.mockRejectedValue(abort);

    const context = createContext({
      baseUrl: 'https://app.example.com',
      hourlyTaskId: '00000000-0000-4000-8000-000000000001',
      sources: [MemorySourceType.ChatTopic],
      topicIds: ['t1'],
      userIds: ['u1'],
    });

    await expect(processTopicsHandler(context as never)).rejects.toBe(abort);
    expect(mocks.triggerPersonaUpdate).toHaveBeenCalledTimes(1);
  });

  it('still triggers persona when the personality guard blocks only personality', async () => {
    mocks.checkGuard.mockImplementation(async (_context, _workflowPath, options) =>
      options?.stepName === PERSONALITY_STEP_NAME
        ? blockedGuardResult('personality')
        : { result: true },
    );

    const context = createContext({
      baseUrl: 'https://app.example.com',
      hourlyTaskId: '00000000-0000-4000-8000-000000000001',
      sources: [MemorySourceType.ChatTopic],
      topicIds: ['t1'],
      userIds: ['u1'],
    });

    await expect(processTopicsHandler(context as never)).resolves.toEqual({
      processedTopics: 1,
      processedUsers: 1,
    });

    expect(mocks.triggerPersonaUpdate).toHaveBeenCalledTimes(1);
    expect(mocks.triggerPersonalityUpdate).not.toHaveBeenCalled();
    expect(mocks.appendUserMemoryWorkflowRunIds).toHaveBeenCalledWith(
      '00000000-0000-4000-8000-000000000001',
      ['persona-update-run'],
    );
  });

  it('still triggers personality and keeps the counts when the persona guard blocks only persona', async () => {
    mocks.checkGuard.mockImplementation(async (_context, _workflowPath, options) =>
      options?.stepName === PERSONA_STEP_NAME ? blockedGuardResult('persona') : { result: true },
    );

    const context = createContext({
      baseUrl: 'https://app.example.com',
      hourlyTaskId: '00000000-0000-4000-8000-000000000001',
      sources: [MemorySourceType.ChatTopic],
      topicIds: ['t1'],
      userIds: ['u1'],
    });

    await expect(processTopicsHandler(context as never)).resolves.toEqual({
      processedTopics: 1,
      processedUsers: 1,
    });

    expect(mocks.triggerPersonaUpdate).not.toHaveBeenCalled();
    expect(mocks.triggerPersonalityUpdate).toHaveBeenCalledTimes(1);
    expect(mocks.appendUserMemoryWorkflowRunIds).toHaveBeenCalledWith(
      '00000000-0000-4000-8000-000000000001',
      ['personality-update-run'],
    );
  });

  it('keeps the non-zero counts when both sibling guards block', async () => {
    mocks.checkGuard.mockImplementation(async (_context, _workflowPath, options) =>
      options?.stepName === PERSONA_STEP_NAME
        ? blockedGuardResult('persona')
        : options?.stepName === PERSONALITY_STEP_NAME
          ? blockedGuardResult('personality')
          : { result: true },
    );

    const context = createContext({
      baseUrl: 'https://app.example.com',
      hourlyTaskId: '00000000-0000-4000-8000-000000000001',
      sources: [MemorySourceType.ChatTopic],
      topicIds: ['t1'],
      userIds: ['u1'],
    });

    await expect(processTopicsHandler(context as never)).resolves.toEqual({
      processedTopics: 1,
      processedUsers: 1,
    });

    expect(mocks.triggerPersonaUpdate).not.toHaveBeenCalled();
    expect(mocks.triggerPersonalityUpdate).not.toHaveBeenCalled();
  });
});

const PROCESS_TOPICS_DEBUG_NAMESPACE = 'lobe-server:workflows:memory-user-memory:process-topics';

let previousDebugNamespaces: string | undefined;

const captureProcessTopicsDebugLog = () => {
  previousDebugNamespaces = debug.disable();
  const output = vi.spyOn(debug, 'log').mockImplementation(() => {});
  debug.enable(PROCESS_TOPICS_DEBUG_NAMESPACE);
  return output;
};

const restoreProcessTopicsDebugLog = (output: { mockRestore: () => void }) => {
  debug.disable();
  if (previousDebugNamespaces) debug.enable(previousDebugNamespaces);
  output.mockRestore();
};

const debugLogText = (output: { mock: { calls: unknown[][] } }) =>
  output.mock.calls.map((args) => args.map(String).join(' ')).join('\n');
