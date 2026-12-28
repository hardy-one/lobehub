import { describe, expect, it } from 'vitest';

import { isUpdateChannelDisabled } from './updateChannelAvailability';

describe('isUpdateChannelDisabled', () => {
  it('does not restrict update channels outside macOS', () => {
    expect(isUpdateChannelDisabled('stable', 'HARDY', false)).toBe(false);
    expect(isUpdateChannelDisabled('HARDY', 'stable', false)).toBe(false);
  });

  it('disables HARDY on macOS builds that ship Sparkle', () => {
    expect(isUpdateChannelDisabled('HARDY', 'stable', true)).toBe(true);
    expect(isUpdateChannelDisabled('HARDY', 'beta', true)).toBe(true);
    expect(isUpdateChannelDisabled('stable', 'stable', true)).toBe(false);
    expect(isUpdateChannelDisabled('canary', 'stable', true)).toBe(false);
  });

  it('disables Sparkle channels on macOS builds that ship electron-updater', () => {
    expect(isUpdateChannelDisabled('stable', 'HARDY', true)).toBe(true);
    expect(isUpdateChannelDisabled('canary', 'HARDY', true)).toBe(true);
    expect(isUpdateChannelDisabled('HARDY', 'HARDY', true)).toBe(false);
  });
});
