/**
 * @vitest-environment happy-dom
 */
import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { useGlobalSystemRole } from './useGlobalSystemRole';

const setSettingsMock = vi.hoisted(() => vi.fn());
const generalSettingsMock = vi.hoisted(() => ({
  value: {} as { globalSystemRoleAppend?: string; globalSystemRolePrepend?: string },
}));

vi.mock('@/hooks/useSaveState', () => ({
  useSaveState: () => ({
    lastSavedAt: undefined,
    retry: vi.fn(),
    save: (callback: () => void) => callback(),
    status: 'idle',
  }),
}));

vi.mock('@/store/user', () => ({
  useUserStore: (selector: (state: Record<string, unknown>) => unknown) =>
    selector({
      defaultSettings: {},
      isUserStateInit: true,
      setSettings: setSettingsMock,
      settings: { general: generalSettingsMock.value },
    }),
}));

describe('useGlobalSystemRole', () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  beforeEach(() => {
    vi.clearAllMocks();
    generalSettingsMock.value = {};
  });

  it('reads the stored prepend and append instructions', () => {
    generalSettingsMock.value = {
      globalSystemRoleAppend: 'Always answer in English.',
      globalSystemRolePrepend: 'You are a careful reviewer.',
    };
    const { result } = renderHook(() => useGlobalSystemRole());

    expect(result.current.prepend).toBe('You are a careful reviewer.');
    expect(result.current.append).toBe('Always answer in English.');
  });

  it('persists a changed prepend instruction on blur', () => {
    const { result } = renderHook(() => useGlobalSystemRole());

    act(() => result.current.handlePrependChange('Be concise.'));
    act(() => result.current.handlePrependBlur());

    expect(setSettingsMock).toHaveBeenCalledWith({
      general: { globalSystemRolePrepend: 'Be concise.' },
    });
  });

  it('persists a changed append instruction on blur', () => {
    const { result } = renderHook(() => useGlobalSystemRole());

    act(() => result.current.handleAppendChange('Cite sources.'));
    act(() => result.current.handleAppendBlur());

    expect(setSettingsMock).toHaveBeenCalledWith({
      general: { globalSystemRoleAppend: 'Cite sources.' },
    });
  });

  it('autosaves a changed instruction after the debounce delay', () => {
    vi.useFakeTimers();
    const { result } = renderHook(() => useGlobalSystemRole());

    act(() => result.current.handleAppendChange('Stay brief.'));
    expect(setSettingsMock).not.toHaveBeenCalled();

    act(() => {
      vi.advanceTimersByTime(600);
    });

    expect(setSettingsMock).toHaveBeenCalledWith({
      general: { globalSystemRoleAppend: 'Stay brief.' },
    });
  });

  it('clears the stored instruction when the input is only whitespace', () => {
    generalSettingsMock.value = { globalSystemRolePrepend: 'Old instruction' };
    const { result } = renderHook(() => useGlobalSystemRole());

    act(() => result.current.handlePrependChange('   \n  '));
    act(() => result.current.handlePrependBlur());

    expect(setSettingsMock).toHaveBeenCalledWith({ general: { globalSystemRolePrepend: '' } });
  });

  it('preserves the original Markdown when a non-empty instruction is saved', () => {
    const rawMarkdown = '  # Heading  \n\nKeep **raw** formatting.  \n';
    const { result } = renderHook(() => useGlobalSystemRole());

    act(() => result.current.handlePrependChange(rawMarkdown));
    act(() => result.current.handlePrependBlur());

    expect(setSettingsMock).toHaveBeenCalledWith({
      general: { globalSystemRolePrepend: rawMarkdown },
    });
  });

  it('does not write when the instruction is unchanged', () => {
    generalSettingsMock.value = { globalSystemRoleAppend: 'Same text' };
    const { result } = renderHook(() => useGlobalSystemRole());

    act(() => result.current.handleAppendBlur());

    expect(setSettingsMock).not.toHaveBeenCalled();
  });

  it('flushes pending debounced instructions when unmounted', () => {
    vi.useFakeTimers();
    const { result, unmount } = renderHook(() => useGlobalSystemRole());

    act(() => result.current.handlePrependChange('Flush before leaving.'));
    expect(setSettingsMock).not.toHaveBeenCalled();

    unmount();

    expect(setSettingsMock).toHaveBeenCalledWith({
      general: { globalSystemRolePrepend: 'Flush before leaving.' },
    });
  });
});
