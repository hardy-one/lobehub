import type { UserPersonalityDocument } from '@lobechat/types';
import { afterEach, describe, expect, it, vi } from 'vitest';

import type { LobeChatDatabase } from '@/database/type';

import {
  isPersonalityInjectionEnabled,
  loadPersonalityInjectionSnapshot,
  PERSONALITY_INJECTION_FEATURE_FLAG,
} from '../injection';

const citation = {
  capturedAt: new Date('2026-11-20T10:00:00.000Z'),
  messageIds: ['msg-1'],
  quote: 'I plan first.',
  rationale: 'User says I plan first.',
  sourceIds: ['source-1'],
  traitRef: 'mbti.cognitiveFunctions.Ni',
  weight: 0.9,
};

const document: UserPersonalityDocument = {
  // v3 keeps evidence on the trait it supports and the gate reads the facets only.
  bigFive: {
    domains: [],
    facets: [{ confidence: 0.8, evidence: [citation], facet: 'C2', score: 85 }],
  },
  conclusion: 'A supported conclusion.',
  mbti: {
    cognitiveFunctions: [
      { confidence: 0.9, evidence: [citation], function: 'Ni', position: 1, strength: 4.5 },
    ],
    type: 'INTJ',
  },
};

const profile = {
  capturedAt: new Date('2026-11-21T08:30:00.000Z'),
  document,
  metadata: null,
  state: 'persistent',
  updatedAt: new Date('2026-11-21T08:30:00.000Z'),
  userId: 'user-1',
  version: 7,
};

const db = {} as LobeChatDatabase;

afterEach(() => {
  delete process.env[PERSONALITY_INJECTION_FEATURE_FLAG];
});

describe('loadPersonalityInjectionSnapshot', () => {
  it('performs zero profile reads when the flag is unset', async () => {
    const reader = { getProfile: vi.fn() };

    await expect(
      loadPersonalityInjectionSnapshot(db, 'user-1', { reader }),
    ).resolves.toBeUndefined();
    expect(reader.getProfile).not.toHaveBeenCalled();
  });

  it('performs zero profile reads when the flag is false', async () => {
    process.env[PERSONALITY_INJECTION_FEATURE_FLAG] = 'false';
    const reader = { getProfile: vi.fn() };

    await expect(
      loadPersonalityInjectionSnapshot(db, 'user-1', { reader }),
    ).resolves.toBeUndefined();
    expect(reader.getProfile).not.toHaveBeenCalled();
  });

  it('returns the snapshot when the flag is on and a facet carries evidence', async () => {
    process.env[PERSONALITY_INJECTION_FEATURE_FLAG] = 'true';
    const reader = { getProfile: vi.fn().mockResolvedValue(profile) };

    await expect(loadPersonalityInjectionSnapshot(db, 'user-1', { reader })).resolves.toEqual({
      capturedAt: profile.capturedAt,
      document,
      userId: 'user-1',
      version: 7,
    });
    expect(reader.getProfile).toHaveBeenCalledTimes(1);
  });

  it('falls back to the requested user when the profile row has no userId', async () => {
    process.env[PERSONALITY_INJECTION_FEATURE_FLAG] = 'true';
    const reader = { getProfile: vi.fn().mockResolvedValue({ ...profile, userId: null }) };

    await expect(loadPersonalityInjectionSnapshot(db, 'user-1', { reader })).resolves.toMatchObject(
      { userId: 'user-1' },
    );
  });

  it('returns undefined when the profile is missing', async () => {
    process.env[PERSONALITY_INJECTION_FEATURE_FLAG] = 'true';
    const reader = { getProfile: vi.fn().mockResolvedValue(undefined) };

    await expect(
      loadPersonalityInjectionSnapshot(db, 'user-1', { reader }),
    ).resolves.toBeUndefined();
    expect(reader.getProfile).toHaveBeenCalledTimes(1);
  });

  it('returns undefined when no facet carries evidence', async () => {
    process.env[PERSONALITY_INJECTION_FEATURE_FLAG] = 'true';
    const reader = {
      getProfile: vi.fn().mockResolvedValue({
        ...profile,
        document: {
          ...document,
          bigFive: {
            ...document.bigFive,
            facets: document.bigFive.facets.map((item) => ({ ...item, evidence: [] })),
          },
        },
      }),
    };

    await expect(
      loadPersonalityInjectionSnapshot(db, 'user-1', { reader }),
    ).resolves.toBeUndefined();
    expect(reader.getProfile).toHaveBeenCalledTimes(1);
  });

  it('reads the independent flag from the environment', () => {
    expect(isPersonalityInjectionEnabled({})).toBe(false);
    expect(isPersonalityInjectionEnabled({ [PERSONALITY_INJECTION_FEATURE_FLAG]: 'false' })).toBe(
      false,
    );
    expect(isPersonalityInjectionEnabled({ [PERSONALITY_INJECTION_FEATURE_FLAG]: 'true' })).toBe(
      true,
    );
  });
});
