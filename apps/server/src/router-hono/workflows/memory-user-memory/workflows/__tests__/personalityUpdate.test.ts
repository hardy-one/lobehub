import { beforeEach, describe, expect, it, vi } from 'vitest';

import { createStepRunner } from '@/server/workflows/testing/stepContext';

const mocks = vi.hoisted(() => ({
  checkGuard: vi.fn(),
  collectPersonalityExtractionMaterial: vi.fn(),
  composeWriting: vi.fn(),
  enablePersonalityExtraction: true,
  ensureWorkflowStarted: vi.fn(),
  extractPersonality: vi.fn(),
  getServerDB: vi.fn(),
  isHourlyMemoryExtractionCancellationRequested: vi.fn(),
}));

vi.mock('@/database/server', () => ({
  getServerDB: mocks.getServerDB,
}));

vi.mock('@/server/globalConfig/parseMemoryExtractionConfig', () => ({
  parseMemoryExtractionConfig: () => ({
    featureFlags: {
      enableBenchmarkLoCoMo: false,
      enablePersonalityExtraction: mocks.enablePersonalityExtraction,
    },
  }),
}));

vi.mock('@/server/services/memory/userMemory/persona/service', () => ({
  buildUserPersonaJobInput: vi.fn(),
  UserPersonaService: vi.fn(function () {
    return { composeWriting: mocks.composeWriting };
  }),
}));

vi.mock('@/server/services/memory/userMemory/personality/retrieval', () => ({
  collectPersonalityExtractionMaterial: mocks.collectPersonalityExtractionMaterial,
}));

vi.mock('@/server/services/memory/userMemory/personality/service', () => ({
  resolvePersonalityExtractionRuntime: vi.fn(),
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
    mocks.collectPersonalityExtractionMaterial.mockReset();
    mocks.composeWriting.mockReset();
    mocks.enablePersonalityExtraction = true;
    mocks.ensureWorkflowStarted.mockReset();
    mocks.extractPersonality.mockReset();
    mocks.getServerDB.mockReset();
    mocks.isHourlyMemoryExtractionCancellationRequested.mockReset();
    mocks.ensureWorkflowStarted.mockResolvedValue({ started: true });
    mocks.getServerDB.mockResolvedValue({});
    mocks.isHourlyMemoryExtractionCancellationRequested.mockResolvedValue(false);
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

  it('skips personality extraction without spending a model call when the feature is disabled', async () => {
    mocks.checkGuard.mockResolvedValue({ result: true });
    mocks.enablePersonalityExtraction = false;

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

    expect(mocks.extractPersonality).toHaveBeenCalledWith('user-1', material);
    expect(mocks.composeWriting).not.toHaveBeenCalled();
  });
});
