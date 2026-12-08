import type { UserPersonalityDocument } from '@lobechat/types';
import { afterEach, describe, expect, it, vi } from 'vitest';

import type { LobeChatDatabase } from '@/database/type';

import { loadPersonalityInjectionSnapshot } from '../injection';
import type { UserMemorySettingsReader } from '../switch';

// Tracks construction of the production profile reader, so "the gate runs before the model" is an
// assertion rather than a claim: the tests that pass a `reader` seam never construct it.
const personalityModelSpy = vi.hoisted(() => vi.fn());

vi.mock('@/database/models/userMemory/personality', () => ({
  UserPersonalityModel: class {
    getProfile = vi.fn();

    constructor(...args: unknown[]) {
      personalityModelSpy(...args);
    }
  },
}));

const citation = {
  capturedAt: new Date('2026-11-20T10:00:00.000Z'),
  messageIds: ['msg-1'],
  quote: 'I plan first.',
  rationale: 'User says I plan first.',
  sourceIds: ['source-1'],
  traitRef: 'bigFive.facets.C2',
  weight: 0.9,
};

const dimensionCitation = {
  ...citation,
  traitRef: 'mbti.dimensions.EI',
};

const document: UserPersonalityDocument = {
  // v3 keeps evidence on the trait it supports and the gate reads the facets only.
  bigFive: {
    domains: [],
    facets: [{ confidence: 0.8, evidence: [citation], facet: 'C2', score: 85 }],
  },
  conclusion: 'A supported conclusion.',
  mbti: {
    dimensions: (
      [
        ['EI', 'I'],
        ['SN', 'N'],
        ['TF', 'T'],
        ['JP', 'J'],
      ] as const
    ).map(([dimension, lean]) => ({
      clarity: 'clear',
      dimension,
      evidence: dimension === 'EI' ? [dimensionCitation] : [],
      lean,
    })),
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

/** The user has no switch stored, which the opt-out contract reads as "allowed". */
const allowedSettings: UserMemorySettingsReader = vi.fn().mockResolvedValue({});

const switchedOffSettings: UserMemorySettingsReader = vi
  .fn()
  .mockResolvedValue({ personalityAnalysis: false });

afterEach(() => {
  vi.clearAllMocks();
  vi.restoreAllMocks();
});

describe('loadPersonalityInjectionSnapshot', () => {
  it('reads nothing and injects nothing when the run may not read memory', async () => {
    // `memoryEnabled: false` is the share gate (`allowReadMemory: false` via `resolveRunSettings`)
    // as well as a parent switch that is off: the profile belongs to the creator, so neither the
    // settings row, nor the model, nor the profile may be touched.
    const readSettings = vi.fn(allowedSettings);
    const reader = { getProfile: vi.fn().mockResolvedValue(profile) };

    await expect(
      loadPersonalityInjectionSnapshot(db, 'user-1', {
        memoryEnabled: false,
        reader,
        readUserMemorySettings: readSettings,
      }),
    ).resolves.toBeUndefined();
    expect(readSettings).not.toHaveBeenCalled();
    expect(reader.getProfile).not.toHaveBeenCalled();
    expect(personalityModelSpy).not.toHaveBeenCalled();
  });

  it('constructs the user-scoped model only when the run may read memory', async () => {
    await expect(
      loadPersonalityInjectionSnapshot(db, 'user-1', {
        memoryEnabled: true,
        readUserMemorySettings: allowedSettings,
      }),
    ).resolves.toBeUndefined();

    expect(personalityModelSpy).toHaveBeenCalledTimes(1);
    expect(personalityModelSpy).toHaveBeenCalledWith(db, 'user-1');
  });

  it('performs zero profile reads when the user switched the analysis off', async () => {
    const readSettings = vi.fn(switchedOffSettings);
    const reader = { getProfile: vi.fn() };

    await expect(
      loadPersonalityInjectionSnapshot(db, 'user-1', {
        memoryEnabled: true,
        reader,
        readUserMemorySettings: readSettings,
      }),
    ).resolves.toBeUndefined();
    expect(readSettings).toHaveBeenCalledWith('user-1');
    expect(reader.getProfile).not.toHaveBeenCalled();
  });

  it("returns the snapshot when the user's switch allows analysis and a facet carries evidence", async () => {
    const reader = { getProfile: vi.fn().mockResolvedValue(profile) };

    await expect(
      loadPersonalityInjectionSnapshot(db, 'user-1', {
        memoryEnabled: true,
        reader,
        readUserMemorySettings: allowedSettings,
      }),
    ).resolves.toEqual({
      capturedAt: profile.capturedAt,
      document,
      userId: 'user-1',
      version: 7,
    });
    expect(reader.getProfile).toHaveBeenCalledTimes(1);
  });

  it('returns the snapshot when the switch is explicitly on', async () => {
    const reader = { getProfile: vi.fn().mockResolvedValue(profile) };

    await expect(
      loadPersonalityInjectionSnapshot(db, 'user-1', {
        memoryEnabled: true,
        reader,
        readUserMemorySettings: vi.fn().mockResolvedValue({ personalityAnalysis: true }),
      }),
    ).resolves.toMatchObject({ version: 7 });
    expect(reader.getProfile).toHaveBeenCalledTimes(1);
  });

  it('treats a failed settings read as allowed and warns', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
    const reader = { getProfile: vi.fn().mockResolvedValue(profile) };

    await expect(
      loadPersonalityInjectionSnapshot(db, 'user-1', {
        memoryEnabled: true,
        reader,
        readUserMemorySettings: vi.fn().mockRejectedValue(new Error('connection terminated')),
      }),
    ).resolves.toMatchObject({ version: 7 });
    expect(reader.getProfile).toHaveBeenCalledTimes(1);
    expect(warn).toHaveBeenCalledWith(
      expect.stringContaining('treating personality analysis as allowed'),
      expect.objectContaining({ userId: 'user-1' }),
    );
  });

  it('falls back to the requested user when the profile row has no userId', async () => {
    const reader = { getProfile: vi.fn().mockResolvedValue({ ...profile, userId: null }) };

    await expect(
      loadPersonalityInjectionSnapshot(db, 'user-1', {
        memoryEnabled: true,
        reader,
        readUserMemorySettings: allowedSettings,
      }),
    ).resolves.toMatchObject({ userId: 'user-1' });
  });

  it('returns undefined when the profile is missing', async () => {
    const reader = { getProfile: vi.fn().mockResolvedValue(undefined) };

    await expect(
      loadPersonalityInjectionSnapshot(db, 'user-1', {
        memoryEnabled: true,
        reader,
        readUserMemorySettings: allowedSettings,
      }),
    ).resolves.toBeUndefined();
    expect(reader.getProfile).toHaveBeenCalledTimes(1);
  });

  it('returns undefined when no facet carries evidence', async () => {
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
      loadPersonalityInjectionSnapshot(db, 'user-1', {
        memoryEnabled: true,
        reader,
        readUserMemorySettings: allowedSettings,
      }),
    ).resolves.toBeUndefined();
    expect(reader.getProfile).toHaveBeenCalledTimes(1);
  });

  it('reads the user switch before it touches the profile', async () => {
    const calls: string[] = [];
    const readSettings = vi.fn(async () => {
      calls.push('settings');

      return {};
    });
    const reader = {
      getProfile: vi.fn(async () => {
        calls.push('profile');

        return profile;
      }),
    };

    await expect(
      loadPersonalityInjectionSnapshot(db, 'user-1', {
        memoryEnabled: true,
        reader,
        readUserMemorySettings: readSettings,
      }),
    ).resolves.toMatchObject({ version: 7 });
    expect(calls).toEqual(['settings', 'profile']);
  });
});
