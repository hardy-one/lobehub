import { DEFAULT_MINI_PROVIDER } from '@lobechat/business-const';
import { DEFAULT_MINI_MODEL } from '@lobechat/const';
import { afterEach, describe, expect, it } from 'vitest';

import { parseMemoryExtractionConfig } from './parseMemoryExtractionConfig';

const WORKFLOW_PARALLELISM_ENV = 'MEMORY_USER_MEMORY_WORKFLOW_PROCESS_USER_TOPICS_PARALLELISM';

const originalWorkflowParallelism = process.env[WORKFLOW_PARALLELISM_ENV];

describe('parseMemoryExtractionConfig', () => {
  afterEach(() => {
    if (originalWorkflowParallelism === undefined) {
      delete process.env[WORKFLOW_PARALLELISM_ENV];
      return;
    }

    process.env[WORKFLOW_PARALLELISM_ENV] = originalWorkflowParallelism;
  });

  it('defaults process-user-topics workflow parallelism to 25', () => {
    delete process.env[WORKFLOW_PARALLELISM_ENV];

    expect(parseMemoryExtractionConfig().workflow?.processUserTopicsParallelism).toBe(25);
  });

  it('parses process-user-topics workflow parallelism from env', () => {
    process.env[WORKFLOW_PARALLELISM_ENV] = '17';

    expect(parseMemoryExtractionConfig().workflow?.processUserTopicsParallelism).toBe(17);
  });

  it('falls back to 25 when process-user-topics workflow parallelism env is invalid', () => {
    process.env[WORKFLOW_PARALLELISM_ENV] = '0';

    expect(parseMemoryExtractionConfig().workflow?.processUserTopicsParallelism).toBe(25);

    process.env[WORKFLOW_PARALLELISM_ENV] = 'abc';

    expect(parseMemoryExtractionConfig().workflow?.processUserTopicsParallelism).toBe(25);
  });
});

const PERSONA_WRITER_ENV_KEYS = [
  'MEMORY_USER_MEMORY_GATEKEEPER_MODEL',
  'MEMORY_USER_MEMORY_PERSONA_WRITER_BASE_URL',
  'MEMORY_USER_MEMORY_PERSONA_WRITER_MODEL',
  'MEMORY_USER_MEMORY_PERSONA_WRITER_PROVIDER',
] as const;

const originalPersonaWriterEnv = Object.fromEntries(
  PERSONA_WRITER_ENV_KEYS.map((key) => [key, process.env[key]]),
);

const restorePersonaWriterEnv = () => {
  for (const key of PERSONA_WRITER_ENV_KEYS) {
    const value = originalPersonaWriterEnv[key];
    if (value === undefined) {
      delete process.env[key];
      continue;
    }
    process.env[key] = value;
  }
};

describe('parseMemoryExtractionConfig persona writer model', () => {
  afterEach(restorePersonaWriterEnv);

  it('falls back to the default mini model when nothing is configured', () => {
    for (const key of PERSONA_WRITER_ENV_KEYS) delete process.env[key];

    expect(parseMemoryExtractionConfig().agentPersonaWriter).toMatchObject({
      model: DEFAULT_MINI_MODEL,
      provider: DEFAULT_MINI_PROVIDER,
    });
  });

  it('reads the writer model, provider and base URL from env', () => {
    delete process.env.MEMORY_USER_MEMORY_GATEKEEPER_MODEL;
    process.env.MEMORY_USER_MEMORY_PERSONA_WRITER_MODEL = 'writer-env-model';
    process.env.MEMORY_USER_MEMORY_PERSONA_WRITER_PROVIDER = 'writer-env-provider';
    process.env.MEMORY_USER_MEMORY_PERSONA_WRITER_BASE_URL = 'https://writer.example.com/v1';

    expect(parseMemoryExtractionConfig().agentPersonaWriter).toMatchObject({
      baseURL: 'https://writer.example.com/v1',
      model: 'writer-env-model',
      provider: 'writer-env-provider',
    });
  });
});
