import { StructuredOutputError } from '@lobechat/model-runtime';
import { ZodError } from 'zod';

import { isTransientModelError } from '../utils/transientRetry';

/**
 * How a failed conclusion call (C) is retried in place.
 *
 * Call C reads the derived observation, not the conversation, and is cheap next to calls A and B —
 * call A judges every message window and can take minutes. A single flaky answer must therefore not
 * escape the extractor: the retry asks for the conclusion again while reusing the in-memory
 * measurement results, instead of letting the workflow step retry the whole round.
 * `retries: 0` (or `enabled: false`) turns it off.
 */
export const PERSONALITY_CONCLUSION_RECOVERY = {
  delaysMs: [1000, 3000],
  enabled: true,
  retries: 2,
} as const;

export interface PersonalityConclusionRecoveryConfig {
  delaysMs?: number[];
  enabled?: boolean;
  retries?: number;
}

export interface ConclusionRecovery {
  delaysMs: number[];
  enabled: boolean;
  retries: number;
}

export const resolveConclusionRecovery = (
  config?: PersonalityConclusionRecoveryConfig,
): ConclusionRecovery => ({
  delaysMs: [...(config?.delaysMs ?? PERSONALITY_CONCLUSION_RECOVERY.delaysMs)],
  enabled: config?.enabled ?? PERSONALITY_CONCLUSION_RECOVERY.enabled,
  retries: Math.max(0, Math.floor(config?.retries ?? PERSONALITY_CONCLUSION_RECOVERY.retries)),
});

/** Raised when a conclusion parses but is empty after trimming; retried like a parse failure. */
export class EmptyConclusionError extends Error {
  constructor() {
    super('Personality conclusion was empty.');
    this.name = 'EmptyConclusionError';
  }
}

/**
 * A conclusion call failed without usable output: no tool call, malformed JSON/schema, an empty
 * conclusion, or a briefly unavailable provider. All of these are cheap to retry in place while the
 * completed A/B measurements stay in memory.
 */
const isRetryableConclusionError = (error: unknown): boolean =>
  error instanceof StructuredOutputError ||
  error instanceof ZodError ||
  error instanceof EmptyConclusionError ||
  isTransientModelError(error);

const sleep = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));

export const withConclusionRecovery = async <T>(
  call: () => Promise<T>,
  recovery: ConclusionRecovery,
  onRetry: (attempt: number, error: unknown) => void,
): Promise<T> => {
  for (let attempt = 0; ; attempt += 1) {
    try {
      return await call();
    } catch (error) {
      if (!recovery.enabled || attempt >= recovery.retries || !isRetryableConclusionError(error)) {
        throw error;
      }

      onRetry(attempt + 1, error);
      const delay = recovery.delaysMs[attempt] ?? recovery.delaysMs.at(-1) ?? 0;
      if (delay > 0) await sleep(delay);
    }
  }
};
