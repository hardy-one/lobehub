/**
 * @vitest-environment happy-dom
 */
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import MemorySetting from './Memory';

const setSettingsMock = vi.hoisted(() => vi.fn());
const updateLabMock = vi.hoisted(() => vi.fn());
const business = vi.hoisted(() => ({ enabled: false }));
const nightlyReview = vi.hoisted(() => ({ enabled: false }));
const labMock = vi.hoisted(() => ({ value: {} as { enableNightlyReview?: boolean } }));
const memorySettingsMock = vi.hoisted(() => ({
  value: {} as { enabled?: boolean; personalityAnalysis?: boolean },
}));

vi.mock('@/store/serverConfig', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  useServerConfigStore: (selector: (state: any) => unknown) =>
    selector({
      serverConfig: {
        enableBusinessFeatures: business.enabled,
        enableNightlyReview: nightlyReview.enabled,
      },
    }),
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
      preference: { lab: labMock.value },
      setSettings: setSettingsMock,
      settings: { memory: memorySettingsMock.value },
      updateLab: updateLabMock,
    }),
}));

vi.mock('@/components/Editor/AutoSaveHint', () => ({ default: () => null }));
vi.mock('@/const/layoutTokens', () => ({ FORM_STYLE: {} }));
vi.mock('@/features/ModelSwitchPanel/components/ControlsForm/LevelSlider', () => ({
  default: () => null,
}));

describe('MemorySetting', () => {
  afterEach(cleanup);

  beforeEach(() => {
    vi.clearAllMocks();
    memorySettingsMock.value = {};
    labMock.value = {};
    business.enabled = false;
    nightlyReview.enabled = false;
  });

  it('shows memory as enabled when the setting has not been persisted', () => {
    render(<MemorySetting />);

    const [memoryToggle] = screen.getAllByRole('switch');
    expect(memoryToggle.getAttribute('aria-checked')).toBe('true');
  });

  it('persists toggle changes', () => {
    memorySettingsMock.value = { enabled: false };
    render(<MemorySetting />);

    const [memoryToggle] = screen.getAllByRole('switch');
    fireEvent.click(memoryToggle);

    expect(setSettingsMock).toHaveBeenCalledWith({ memory: { enabled: true } });
  });

  it('leaves nightly review out where no nightly job runs', () => {
    render(<MemorySetting />);

    expect(screen.queryByText('memory.nightlyReview.title')).toBeNull();
  });

  it('shows nightly review as on by default and turns it off', () => {
    business.enabled = false;
    nightlyReview.enabled = true;
    render(<MemorySetting />);

    expect(screen.getByText('memory.nightlyReview.selfHostedNote')).toBeTruthy();
    expect(screen.queryByText('memory.nightlyReview.note')).toBeNull();
    const toggle = screen.getAllByRole('switch')[2];
    expect(toggle.getAttribute('aria-checked')).toBe('true');

    fireEvent.click(toggle);

    expect(updateLabMock).toHaveBeenCalledWith({ enableNightlyReview: false });
    expect(setSettingsMock).not.toHaveBeenCalled();
  });

  it('keeps nightly review off for a user who had turned it off in Labs', () => {
    business.enabled = true;
    nightlyReview.enabled = true;
    labMock.value = { enableNightlyReview: false };
    render(<MemorySetting />);

    expect(screen.getAllByRole('switch')[2].getAttribute('aria-checked')).toBe('false');
  });

  it('keeps the paid-plan note in business feature mode', () => {
    business.enabled = true;
    nightlyReview.enabled = true;
    render(<MemorySetting />);

    expect(screen.getByText('memory.nightlyReview.note')).toBeTruthy();
    expect(screen.queryByText('memory.nightlyReview.selfHostedNote')).toBeNull();
  });

  it('allows personality analysis when the setting has not been persisted', () => {
    render(<MemorySetting />);

    const [, personalityToggle] = screen.getAllByRole('switch');
    expect(personalityToggle.getAttribute('aria-checked')).toBe('true');
  });

  it('shows personality analysis as off once the user opted out', () => {
    memorySettingsMock.value = { personalityAnalysis: false };
    render(<MemorySetting />);

    const [, personalityToggle] = screen.getAllByRole('switch');
    expect(personalityToggle.getAttribute('aria-checked')).toBe('false');
  });

  it('persists the personality analysis opt-out', () => {
    render(<MemorySetting />);

    const [, personalityToggle] = screen.getAllByRole('switch');
    fireEvent.click(personalityToggle);

    expect(setSettingsMock).toHaveBeenCalledWith({ memory: { personalityAnalysis: false } });
  });

  it('disables personality analysis while memory is off', () => {
    memorySettingsMock.value = { enabled: false };
    render(<MemorySetting />);

    const [, personalityToggle] = screen.getAllByRole('switch');
    expect(personalityToggle.hasAttribute('disabled')).toBe(true);
  });
  it('renders personality analysis as off while memory is off', () => {
    memorySettingsMock.value = { enabled: false, personalityAnalysis: true };
    render(<MemorySetting />);

    const [, personalityToggle] = screen.getAllByRole('switch');
    expect(personalityToggle.getAttribute('aria-checked')).toBe('false');
  });

  it('restores the stored personality choice once memory is switched back on', () => {
    // Turning memory off must not rewrite the sub-switch: the stored `true` is only masked while
    // memory is off, so re-enabling memory shows the user's own choice again.
    memorySettingsMock.value = { enabled: false, personalityAnalysis: true };
    const { rerender } = render(<MemorySetting />);

    const [memoryToggle, personalityToggle] = screen.getAllByRole('switch');
    expect(personalityToggle.getAttribute('aria-checked')).toBe('false');
    // Re-enabling memory saves only the parent switch; nothing writes `personalityAnalysis: false`.
    fireEvent.click(memoryToggle);
    expect(setSettingsMock).toHaveBeenCalledWith({ memory: { enabled: true } });

    memorySettingsMock.value = { enabled: true, personalityAnalysis: true };
    rerender(<MemorySetting />);

    expect(screen.getAllByRole('switch')[1].getAttribute('aria-checked')).toBe('true');
  });

  it('keeps showing an opted-out personality switch as off when memory is on', () => {
    memorySettingsMock.value = { enabled: true, personalityAnalysis: false };
    render(<MemorySetting />);

    const [memoryToggle, personalityToggle] = screen.getAllByRole('switch');
    expect(memoryToggle.getAttribute('aria-checked')).toBe('true');
    expect(personalityToggle.getAttribute('aria-checked')).toBe('false');
  });
});
