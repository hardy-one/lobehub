import { describe, expect, it, vi } from 'vitest';

import {
  REALTIME_ASR_AUDIO,
  REALTIME_ASR_LIMITS,
  REALTIME_ASR_PROTOCOL_VERSION,
  type RealtimeAsrSessionResponse,
  RealtimeDictationError,
} from './contract';
import { probeRealtimeAdmission, shouldFallbackToOneshot, takeProbedSession } from './useDictation';

describe('shouldFallbackToOneshot', () => {
  // One-shot goes through the tRPC `asr.transcribe` endpoint, so anything meaning "the
  // realtime transport is unusable" can still be served by one-shot.
  it.each([
    'INTERNAL_ERROR',
    'NETWORK_DISCONNECTED',
    'PROTOCOL_ERROR',
    'PROVIDER_CAPACITY',
    'PROVIDER_DISCONNECTED',
    'PROVIDER_NOT_CONFIGURED',
    'PROVIDER_REGION_UNAVAILABLE',
    'PROVIDER_TIMEOUT',
    'PROVIDER_UNAVAILABLE',
    'SESSION_EXPIRED',
    'SESSION_CREATE_FAILED',
    'WORKER_RESTART',
  ] as const)('falls back for %s', (code) => {
    expect(shouldFallbackToOneshot(new RealtimeDictationError(code, false))).toBe(true);
  });

  // These reflect account-level conditions that would fail one-shot just as well.
  it.each(['AUTH_FAILED', 'PROVIDER_BILLING_BLOCKED', 'SESSION_LIMIT_EXCEEDED'] as const)(
    'keeps realtime for %s',
    (code) => {
      expect(shouldFallbackToOneshot(new RealtimeDictationError(code, false))).toBe(false);
    },
  );

  it('ignores values that are not dictation errors', () => {
    expect(shouldFallbackToOneshot(new Error('boom'))).toBe(false);
    expect(shouldFallbackToOneshot(undefined)).toBe(false);
  });
});

describe('probeRealtimeAdmission', () => {
  it('reuses the session it created', async () => {
    const session: RealtimeAsrSessionResponse = {
      audio: REALTIME_ASR_AUDIO,
      expiresAt: '2026-01-01T00:00:00.000Z',
      limits: REALTIME_ASR_LIMITS,
      protocolVersion: REALTIME_ASR_PROTOCOL_VERSION,
      sessionId: 's',
      token: 't',
      websocketUrl: 'wss://example.test/ws',
    };

    await expect(
      probeRealtimeAdmission(async () => session, new AbortController().signal),
    ).resolves.toEqual({ fallback: false, probed: true, session });
  });

  it('requests a fallback when the endpoint is missing', async () => {
    const createSession = vi
      .fn()
      .mockRejectedValue(new RealtimeDictationError('PROVIDER_NOT_CONFIGURED', false));

    await expect(
      probeRealtimeAdmission(createSession, new AbortController().signal),
    ).resolves.toEqual({ fallback: true, probed: true });
  });

  it('keeps realtime when the failure is account-level', async () => {
    const createSession = vi
      .fn()
      .mockRejectedValue(new RealtimeDictationError('AUTH_FAILED', false));

    await expect(
      probeRealtimeAdmission(createSession, new AbortController().signal),
    ).resolves.toEqual({ fallback: false, probed: true });
  });
});

describe('takeProbedSession', () => {
  it('hands the probed session out once', () => {
    const session: RealtimeAsrSessionResponse = {
      audio: REALTIME_ASR_AUDIO,
      expiresAt: '2026-01-01T00:00:00.000Z',
      limits: REALTIME_ASR_LIMITS,
      protocolVersion: REALTIME_ASR_PROTOCOL_VERSION,
      sessionId: 's',
      token: 't',
      websocketUrl: 'wss://example.test/ws',
    };
    const probe: { session?: typeof session } = { session };

    expect(takeProbedSession(probe)).toBe(session);
    expect(takeProbedSession(probe)).toBeUndefined();
  });

  it('answers undefined when there was nothing to take', () => {
    expect(takeProbedSession(undefined)).toBeUndefined();
    expect(takeProbedSession({})).toBeUndefined();
  });
});
