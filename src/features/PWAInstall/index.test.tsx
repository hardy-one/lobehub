import { act, render, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { PWA_INSTALL_ID } from '@/const/layoutTokens';

import PWAInstall from './index';

const mocks = vi.hoisted(() => ({
  hidePWAInstaller: false,
  isShowPWAGuide: true,
  listener: undefined as ((canInstall: boolean) => void) | undefined,
  promptEvent: { outcome: 'accepted' },
  updateSystemStatus: vi.fn(),
}));

vi.mock('@/libs/next/dynamic', () => ({
  default: () => () => null,
}));

vi.mock('@/hooks/usePlatform', () => ({
  usePlatform: () => ({ isPWA: false, isSupportInstallPWA: true }),
}));

vi.mock('@/store/user', () => ({
  useUserStore: (selector: (state: { isShowPWAGuide: boolean }) => unknown) =>
    selector({ isShowPWAGuide: mocks.isShowPWAGuide }),
}));

vi.mock('@/store/global', () => ({
  useGlobalStore: (selector: (state: any) => unknown) =>
    selector({
      status: { hidePWAInstaller: mocks.hidePWAInstaller },
      updateSystemStatus: mocks.updateSystemStatus,
    }),
}));

vi.mock('pwa-install-handler', () => ({
  pwaInstallHandler: {
    addListener: vi.fn((listener: (canInstall: boolean) => void) => {
      mocks.listener = listener;
    }),
    getEvent: vi.fn(() => mocks.promptEvent),
    removeListener: vi.fn(),
  },
}));

const mountPWAInstallElement = () => {
  const element = document.createElement('pwa-install');
  element.id = PWA_INSTALL_ID;
  const showDialog = vi.fn();
  (element as any).showDialog = showDialog;
  document.body.append(element);
  return { element, showDialog };
};

describe('PWAInstall', () => {
  beforeEach(() => {
    mocks.updateSystemStatus.mockReset();
    mocks.isShowPWAGuide = true;
    mocks.hidePWAInstaller = false;
    mocks.listener = undefined;
    document.body.innerHTML = '';
    sessionStorage.clear();
  });

  afterEach(() => {
    document.body.innerHTML = '';
  });

  it('binds the dismiss listener when the lazy element mounts after the component', async () => {
    render(<PWAInstall />);

    const addEventListener = vi.spyOn(Element.prototype, 'addEventListener');
    const { element } = mountPWAInstallElement();

    await waitFor(() => {
      expect(addEventListener).toHaveBeenCalledWith(
        'pwa-user-choice-result-event',
        expect.any(Function),
      );
    });

    element.dispatchEvent(
      new CustomEvent('pwa-user-choice-result-event', { detail: { message: 'dismissed' } }),
    );

    expect(mocks.updateSystemStatus).toHaveBeenCalledWith({ hidePWAInstaller: true });

    addEventListener.mockRestore();
  });

  it('triggers the install dialog once the element is ready when beforeinstallprompt arrived early', async () => {
    render(<PWAInstall />);

    act(() => {
      mocks.listener?.(true);
    });

    // The prompt is available but the lazy element is not in the DOM yet.
    expect(document.querySelector(`#${PWA_INSTALL_ID}`)).toBeNull();

    const { element, showDialog } = mountPWAInstallElement();

    await waitFor(() => {
      expect(showDialog).toHaveBeenCalledWith(true);
    });
    expect((element as any).externalPromptEvent).toBe(mocks.promptEvent);
  });

  it('does not try to show the dialog before the element is mounted', () => {
    render(<PWAInstall />);

    act(() => {
      mocks.listener?.(true);
    });

    expect(document.querySelector(`#${PWA_INSTALL_ID}`)).toBeNull();
    expect(mocks.updateSystemStatus).not.toHaveBeenCalled();
  });
});
