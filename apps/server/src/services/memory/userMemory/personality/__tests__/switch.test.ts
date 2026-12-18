// @vitest-environment node
import type { UserMemorySettings } from '@lobechat/types';
import { afterEach, describe, expect, it, vi } from 'vitest';

import type { LobeChatDatabase } from '@/database/type';

import {
  createRunPersonalityAnalysisGate,
  createUserMemorySettingsReader,
  isPersonalityAnalysisEnabled,
  type UserMemorySettingsReader,
} from '../switch';

const readerFor = (memory: UserMemorySettings | undefined): UserMemorySettingsReader =>
  vi.fn().mockResolvedValue(memory);

afterEach(() => {
  vi.restoreAllMocks();
});

describe('isPersonalityAnalysisEnabled', () => {
  it('allows analysis when the user has no settings row at all', async () => {
    await expect(isPersonalityAnalysisEnabled('user-1', readerFor(undefined))).resolves.toBe(true);
  });

  it('allows analysis when the memory slice carries no switch', async () => {
    await expect(
      isPersonalityAnalysisEnabled('user-1', readerFor({ enabled: true })),
    ).resolves.toBe(true);
  });

  it('allows analysis when the switch is explicitly on', async () => {
    await expect(
      isPersonalityAnalysisEnabled('user-1', readerFor({ personalityAnalysis: true })),
    ).resolves.toBe(true);
  });

  it('turns analysis off only for an explicit false', async () => {
    await expect(
      isPersonalityAnalysisEnabled('user-1', readerFor({ personalityAnalysis: false })),
    ).resolves.toBe(false);
  });

  it('turns analysis off when the parent memory switch is off and no sub-switch is stored', async () => {
    await expect(
      isPersonalityAnalysisEnabled('user-1', readerFor({ enabled: false })),
    ).resolves.toBe(false);
  });

  it('turns analysis off when the parent memory switch is off even with the sub-switch stored on', async () => {
    // The UI renders the sub-switch as off while memory is off but keeps the stored value, so the
    // server cannot consult it: parent off wins over a stored `true`.
    await expect(
      isPersonalityAnalysisEnabled(
        'user-1',
        readerFor({ enabled: false, personalityAnalysis: true }),
      ),
    ).resolves.toBe(false);
  });

  it('still turns analysis off with both switches off', async () => {
    await expect(
      isPersonalityAnalysisEnabled(
        'user-1',
        readerFor({ enabled: false, personalityAnalysis: false }),
      ),
    ).resolves.toBe(false);
  });

  it('keeps the opt-out only for the sub-switch while the parent switch is on', async () => {
    // Criterion: enabled on, sub-switch absent / true -> allowed, explicit false -> off.
    await expect(
      isPersonalityAnalysisEnabled('user-1', readerFor({ enabled: true })),
    ).resolves.toBe(true);
    await expect(
      isPersonalityAnalysisEnabled(
        'user-1',
        readerFor({ enabled: true, personalityAnalysis: true }),
      ),
    ).resolves.toBe(true);
    await expect(
      isPersonalityAnalysisEnabled(
        'user-1',
        readerFor({ enabled: true, personalityAnalysis: false }),
      ),
    ).resolves.toBe(false);
  });

  it('treats a failed settings read as disabled and warns', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
    const readSettings: UserMemorySettingsReader = vi
      .fn()
      .mockRejectedValue(new Error('connection terminated'));

    await expect(isPersonalityAnalysisEnabled('user-1', readSettings)).resolves.toBe(false);
    expect(warn).toHaveBeenCalledWith(
      expect.stringContaining('treating personality analysis as disabled'),
      expect.objectContaining({ userId: 'user-1' }),
    );
  });
});

describe('createUserMemorySettingsReader', () => {
  it('reads the memory slice of the user settings row', async () => {
    const findFirst = vi
      .fn()
      .mockResolvedValue({ id: 'user-1', memory: { personalityAnalysis: false } });
    const db = { query: { userSettings: { findFirst } } } as unknown as LobeChatDatabase;

    await expect(createUserMemorySettingsReader(db)('user-1')).resolves.toEqual({
      personalityAnalysis: false,
    });
    expect(findFirst).toHaveBeenCalledTimes(1);
  });

  it('returns undefined when the user has no settings row', async () => {
    const db = {
      query: { userSettings: { findFirst: vi.fn().mockResolvedValue(undefined) } },
    } as unknown as LobeChatDatabase;

    await expect(createUserMemorySettingsReader(db)('user-1')).resolves.toBeUndefined();
  });
});

describe('createRunPersonalityAnalysisGate', () => {
  it('reads one user once per run and reuses the decision', async () => {
    const getUserSettings = vi.fn().mockResolvedValue({ personalityAnalysis: false });
    const gate = createRunPersonalityAnalysisGate(getUserSettings);

    await expect(gate('user-1')).resolves.toBe(false);
    await expect(gate('user-1')).resolves.toBe(false);

    expect(getUserSettings).toHaveBeenCalledTimes(1);
    expect(getUserSettings).toHaveBeenCalledWith('user-1');
  });

  it('reads each different user once in the same run', async () => {
    const getUserSettings = vi.fn().mockResolvedValue({ personalityAnalysis: true });
    const gate = createRunPersonalityAnalysisGate(getUserSettings);

    await expect(gate('user-1')).resolves.toBe(true);
    await expect(gate('user-2')).resolves.toBe(true);

    expect(getUserSettings.mock.calls).toEqual([['user-1'], ['user-2']]);
  });

  it('re-reads settings in the next run instead of caching across runs', async () => {
    const getUserSettings = vi.fn().mockResolvedValue({ personalityAnalysis: true });
    const firstRun = createRunPersonalityAnalysisGate(getUserSettings);
    const secondRun = createRunPersonalityAnalysisGate(getUserSettings);

    await firstRun('user-1');
    await secondRun('user-1');

    expect(getUserSettings).toHaveBeenCalledTimes(2);
  });

  it('warns once when the memoized read fails and keeps the run disabled', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
    const getUserSettings = vi.fn().mockRejectedValue(new Error('connection terminated'));
    const gate = createRunPersonalityAnalysisGate(getUserSettings);

    await expect(gate('user-1')).resolves.toBe(false);
    await expect(gate('user-1')).resolves.toBe(false);

    expect(getUserSettings).toHaveBeenCalledTimes(1);
    expect(warn).toHaveBeenCalledTimes(1);
  });
});
