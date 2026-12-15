import { beforeEach, describe, expect, it, vi } from 'vitest';

import { createStepRunner } from '@/server/workflows/testing/stepContext';

const mocks = vi.hoisted(() => ({
  checkGuard: vi.fn(),
  collectPersonalityBackfillMaterial: vi.fn(),
  collectPersonalityExtractionMaterial: vi.fn(),
  composeWriting: vi.fn(),
  ensureWorkflowStarted: vi.fn(),
  extractPersonality: vi.fn(),
  getUserSettings: vi.fn(),
  getServerDB: vi.fn(),
  hasUnprocessedPersonalityMessages: vi.fn(),
  isHourlyMemoryExtractionCancellationRequested: vi.fn(),
  resolvePersonalityExtractionRuntime: vi.fn(),
}));

vi.mock('@/database/server', () => ({
  getServerDB: mocks.getServerDB,
}));

vi.mock('@/database/models/user', () => ({
  UserModel: class {
    private readonly userId: string;

    constructor(_db: unknown, userId: string) {
      this.userId = userId;
    }

    getUserSettings = () => mocks.getUserSettings(this.userId);
  },
}));

vi.mock('@/server/services/memory/userMemory/persona/service', () => ({
  buildUserPersonaJobInput: vi.fn(),
  UserPersonaService: vi.fn(function () {
    return { composeWriting: mocks.composeWriting };
  }),
}));

vi.mock('@/server/services/memory/userMemory/personality/retrieval', () => ({
  collectPersonalityBackfillMaterial: mocks.collectPersonalityBackfillMaterial,
  collectPersonalityExtractionMaterial: mocks.collectPersonalityExtractionMaterial,
  hasUnprocessedPersonalityMessages: mocks.hasUnprocessedPersonalityMessages,
}));

vi.mock('@/server/services/memory/userMemory/personality/service', () => ({
  resolvePersonalityExtractionRuntime: mocks.resolvePersonalityExtractionRuntime,
  UserPersonalityExtractionService: vi.fn(function () {
    return { extract: mocks.extractPersonality };
  }),
}));

vi.mock('../runGuard', () => ({
  checkGuard: mocks.checkGuard,
  ensureWorkflowStarted: mocks.ensureWorkflowStarted,
}));

vi.mock('../utils', () => ({
  isHourlyMemoryExtractionCancelled: mocks.isHourlyMemoryExtractionCancellationRequested,
}));

const { personalityUpdateHandler } = await import('../personalityUpdate');

describe('personalityUpdateHandler', () => {
  beforeEach(() => {
    mocks.checkGuard.mockReset();
    mocks.collectPersonalityBackfillMaterial.mockReset();
    mocks.collectPersonalityExtractionMaterial.mockReset();
    mocks.collectPersonalityBackfillMaterial.mockResolvedValue(null);
    mocks.composeWriting.mockReset();
    mocks.ensureWorkflowStarted.mockReset();
    mocks.extractPersonality.mockReset();
    mocks.getUserSettings.mockReset();
    mocks.getServerDB.mockReset();
    mocks.isHourlyMemoryExtractionCancellationRequested.mockReset();
    mocks.hasUnprocessedPersonalityMessages.mockReset();
    mocks.resolvePersonalityExtractionRuntime.mockReset();
    mocks.ensureWorkflowStarted.mockResolvedValue({ started: true });
    mocks.getUserSettings.mockResolvedValue({ memory: {} });
    mocks.getServerDB.mockResolvedValue({});
    mocks.isHourlyMemoryExtractionCancellationRequested.mockResolvedValue(false);
    mocks.hasUnprocessedPersonalityMessages.mockResolvedValue(true);
  });

  it('starts the workflow before checking the run guard or parsing payload', async () => {
    mocks.checkGuard.mockResolvedValue({
      block: {
        matchedKey: 'workflow:run-guard:global',
        reason: 'maintenance',
        scope: 'global',
      },
      response: {
        message: 'Memory workflow disabled by run guard (maintenance); skipping.',
        processedUsers: 0,
        skipped: true,
      },
      result: false,
    });

    const context = {
      requestPayload: { userIds: ['user-1'] },
      run: createStepRunner(),
      workflowRunId: 'wfr_personality',
    };

    await expect(personalityUpdateHandler(context as never)).resolves.toEqual({
      message: 'Memory workflow disabled by run guard (maintenance); skipping.',
      processedUsers: 0,
      skipped: true,
    });

    expect(context.run).not.toHaveBeenCalled();
    expect(mocks.ensureWorkflowStarted).toHaveBeenCalledWith(
      context,
      'api/workflows/memory-user-memory/pipelines/personality/update',
    );
    expect(mocks.checkGuard).toHaveBeenCalledWith(
      context,
      'api/workflows/memory-user-memory/pipelines/personality/update',
      { response: { processedUsers: 0 } },
    );
  });

  it('skips personality extraction when the hourly task is cancelled', async () => {
    mocks.checkGuard.mockResolvedValue({ result: true });
    mocks.isHourlyMemoryExtractionCancellationRequested.mockResolvedValue(true);

    const context = {
      requestPayload: {
        hourlyTaskId: '00000000-0000-4000-8000-000000000001',
        userIds: ['user-1'],
      },
      run: createStepRunner(),
      workflowRunId: 'wfr_personality',
    };

    await expect(personalityUpdateHandler(context as never)).resolves.toEqual({
      message: 'User personality processed via workflow.',
      processedUsers: 0,
    });

    expect(mocks.isHourlyMemoryExtractionCancellationRequested).toHaveBeenCalledWith(
      '00000000-0000-4000-8000-000000000001',
    );
    expect(mocks.collectPersonalityExtractionMaterial).not.toHaveBeenCalled();
  });

  it('skips personality extraction without spending a model call when there is no material', async () => {
    mocks.checkGuard.mockResolvedValue({ result: true });
    mocks.collectPersonalityExtractionMaterial.mockResolvedValue(null);

    const context = {
      requestPayload: { userIds: ['user-1'] },
      run: createStepRunner(),
      workflowRunId: 'wfr_personality',
    };

    await expect(personalityUpdateHandler(context as never)).resolves.toEqual({
      message: 'User personality processed via workflow.',
      processedUsers: 1,
    });

    expect(mocks.collectPersonalityExtractionMaterial).toHaveBeenCalledWith({}, 'user-1');
    expect(mocks.extractPersonality).not.toHaveBeenCalled();
  });

  it('hands the collected material to the extraction service without composing persona writing', async () => {
    const material = {
      messageIds: ['message-1'],
      recentMessages: '<recent_messages count="1"></recent_messages>',
      retrievedContexts: ['<user_memories />'],
      sourceIds: ['topic-1'],
    };
    mocks.checkGuard.mockResolvedValue({ result: true });
    mocks.collectPersonalityExtractionMaterial.mockResolvedValue(material);
    mocks.extractPersonality.mockResolvedValue({
      previousVersion: null,
      status: 'persisted',
      version: 1,
    });

    const context = {
      requestPayload: { userIds: ['user-1'] },
      run: createStepRunner(),
      workflowRunId: 'wfr_personality',
    };

    await expect(personalityUpdateHandler(context as never)).resolves.toEqual({
      message: 'User personality processed via workflow.',
      processedUsers: 1,
    });

    expect(mocks.extractPersonality).toHaveBeenCalledWith('user-1', material, null);
    expect(mocks.composeWriting).not.toHaveBeenCalled();
  });

  it('hands a backfill-only round to the extraction service when forward material is empty', async () => {
    const backfill = {
      cursor: {
        cursorAt: '2026-01-15T08:00:00.000Z',
        cursorId: 'message-old',
        exhausted: true,
      },
      input: {
        messageIds: ['message-old'],
        recentMessages: '<recent_messages count="1"></recent_messages>',
        sourceIds: ['topic-1'],
        userMessageCount: 1,
      },
    };
    mocks.checkGuard.mockResolvedValue({ result: true });
    mocks.collectPersonalityExtractionMaterial.mockResolvedValue(null);
    mocks.collectPersonalityBackfillMaterial.mockResolvedValue(backfill);
    mocks.extractPersonality.mockResolvedValue({
      previousVersion: 3,
      sources: ['topic-1'],
      status: 'persisted',
      version: 4,
    });

    const context = {
      requestPayload: { userIds: ['user-1'] },
      run: createStepRunner(),
      workflowRunId: 'wfr_personality',
    };

    await expect(personalityUpdateHandler(context as never)).resolves.toEqual({
      message: 'User personality processed via workflow.',
      processedUsers: 1,
    });

    expect(mocks.extractPersonality).toHaveBeenCalledWith('user-1', null, backfill);
  });

  it('reads the switch before collecting material and skips an opted-out user', async () => {
    mocks.checkGuard.mockResolvedValue({ result: true });
    mocks.getUserSettings.mockResolvedValue({ memory: { personalityAnalysis: false } });

    const context = {
      requestPayload: { userIds: ['user-1'] },
      run: createStepRunner(),
      workflowRunId: 'wfr_personality',
    };

    await expect(personalityUpdateHandler(context as never)).resolves.toEqual({
      message: 'User personality processed via workflow.',
      processedUsers: 1,
    });

    expect(mocks.getUserSettings).toHaveBeenCalledWith('user-1');
    expect(mocks.collectPersonalityExtractionMaterial).not.toHaveBeenCalled();
    expect(mocks.extractPersonality).not.toHaveBeenCalled();
  });

  it('skips material and model calls when the parent memory switch is off', async () => {
    mocks.checkGuard.mockResolvedValue({ result: true });
    mocks.getUserSettings.mockResolvedValue({
      memory: { enabled: false, personalityAnalysis: true },
    });

    const context = {
      requestPayload: { userIds: ['user-1'] },
      run: createStepRunner(),
      workflowRunId: 'wfr_personality',
    };

    await expect(personalityUpdateHandler(context as never)).resolves.toEqual({
      message: 'User personality processed via workflow.',
      processedUsers: 1,
    });

    expect(mocks.collectPersonalityExtractionMaterial).not.toHaveBeenCalled();
    expect(mocks.extractPersonality).not.toHaveBeenCalled();
  });

  it('skips a user with no unprocessed message before collecting any material', async () => {
    mocks.checkGuard.mockResolvedValue({ result: true });
    mocks.hasUnprocessedPersonalityMessages.mockResolvedValue(false);

    const context = {
      requestPayload: { userIds: ['user-1'] },
      run: createStepRunner(),
      workflowRunId: 'wfr_personality',
    };

    await expect(personalityUpdateHandler(context as never)).resolves.toEqual({
      message: 'User personality processed via workflow.',
      processedUsers: 1,
    });

    expect(mocks.hasUnprocessedPersonalityMessages).toHaveBeenCalledWith({}, 'user-1');
    // Nothing is read and no runtime is resolved: the round is skipped on one existence query.
    expect(mocks.collectPersonalityExtractionMaterial).not.toHaveBeenCalled();
    expect(mocks.resolvePersonalityExtractionRuntime).not.toHaveBeenCalled();
    expect(mocks.extractPersonality).not.toHaveBeenCalled();
  });

  it('passes a no_change round through without pruning histories', async () => {
    mocks.checkGuard.mockResolvedValue({ result: true });
    mocks.collectPersonalityExtractionMaterial.mockResolvedValue({
      messageIds: ['message-1'],
      recentMessages: '<recent_messages count="1"></recent_messages>',
      sourceIds: ['topic-1'],
      userMessageCount: 5,
    });
    mocks.extractPersonality.mockResolvedValue({ reason: 'no_change', status: 'skipped' });
    const info = vi.spyOn(console, 'info').mockImplementation(() => {});

    const context = {
      requestPayload: { userIds: ['user-1'] },
      run: createStepRunner(),
      workflowRunId: 'wfr_personality',
    };

    await expect(personalityUpdateHandler(context as never)).resolves.toEqual({
      message: 'User personality processed via workflow.',
      processedUsers: 1,
    });

    expect(mocks.extractPersonality).toHaveBeenCalledTimes(1);
    expect(info).toHaveBeenCalledWith(
      '[personality-update] no revision written',
      expect.objectContaining({ reason: 'no_change', userId: 'user-1' }),
    );
    info.mockRestore();
  });

  it('reads settings once for a user repeated in the payload', async () => {
    mocks.checkGuard.mockResolvedValue({ result: true });
    mocks.collectPersonalityExtractionMaterial.mockResolvedValue(null);

    const context = {
      requestPayload: { userIds: ['user-1', 'user-1'] },
      run: createStepRunner(),
      workflowRunId: 'wfr_personality',
    };

    await expect(personalityUpdateHandler(context as never)).resolves.toEqual({
      message: 'User personality processed via workflow.',
      processedUsers: 1,
    });

    expect(mocks.getUserSettings).toHaveBeenCalledTimes(1);
    expect(mocks.getUserSettings).toHaveBeenCalledWith('user-1');
  });

  it('reads settings once for each different user in the same run', async () => {
    mocks.checkGuard.mockResolvedValue({ result: true });
    mocks.collectPersonalityExtractionMaterial.mockResolvedValue(null);

    const context = {
      requestPayload: { userIds: ['user-1', 'user-2'] },
      run: createStepRunner(),
      workflowRunId: 'wfr_personality',
    };

    await expect(personalityUpdateHandler(context as never)).resolves.toEqual({
      message: 'User personality processed via workflow.',
      processedUsers: 2,
    });

    expect(mocks.getUserSettings.mock.calls).toEqual([['user-1'], ['user-2']]);
  });
});
