import { pwaInstallHandler } from 'pwa-install-handler';
import { useCallback, useEffect, useState } from 'react';

import { PWA_INSTALL_ID } from '@/const/layoutTokens';
import { isOnServerSide } from '@/utils/env';

import { usePlatform } from './usePlatform';

const getPWAInstallElement = (): Element | null => {
  if (typeof document === 'undefined') return null;
  return document.querySelector(`#${PWA_INSTALL_ID}`);
};

/**
 * `<pwa-install>` is loaded lazily, so it can mount after the components that
 * talk to it. Track the element node so callers re-render once it is ready.
 */
export const usePWAInstallElement = () => {
  const [element, setElement] = useState<Element | null>(() => getPWAInstallElement());

  useEffect(() => {
    if (isOnServerSide) return;

    const sync = () => {
      const next = getPWAInstallElement();
      setElement((prev) => (prev === next ? prev : next));
    };

    sync();

    const observer = new MutationObserver(sync);
    observer.observe(document.documentElement, { childList: true, subtree: true });

    return () => observer.disconnect();
  }, []);

  return element;
};

export const usePWAInstall = () => {
  const [canInstall, setCanInstall] = useState(false);
  const { isSupportInstallPWA, isPWA } = usePlatform();
  const element = usePWAInstallElement();

  useEffect(() => {
    if (isOnServerSide) return;
    pwaInstallHandler.addListener(setCanInstall);
    return () => {
      pwaInstallHandler.removeListener(setCanInstall);
    };
  }, []);

  const install = useCallback((): boolean => {
    // The custom element may not be mounted yet: treat the request as a no-op
    // and let the readiness state retry once it is.
    const pwa: any = getPWAInstallElement();
    if (!pwa) return false;
    pwa.externalPromptEvent = pwaInstallHandler.getEvent();
    pwa.showDialog?.(true);
    return true;
  }, []);

  const installCheck = () => {
    // Don't show install button when in PWA or environment that doesn't support PWA
    if (isPWA || !isSupportInstallPWA) return false;
    // Keep the install prompt pending until the lazy custom element exists.
    if (!element) return false;
    return canInstall;
  };

  return {
    canInstall: installCheck(),
    install,
  };
};
