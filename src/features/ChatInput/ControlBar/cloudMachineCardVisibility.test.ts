import { describe, expect, it, vi } from 'vitest';

import { shouldShowCloudMachineCard } from './cloudMachineCardVisibility';

const visibility = vi.hoisted(() => ({ enabled: false }));

vi.mock('@lobechat/business-const', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  get ENABLE_BUSINESS_FEATURES() {
    return visibility.enabled;
  },
}));

describe('shouldShowCloudMachineCard', () => {
  const noCloudMachine = { hasCloudMachine: false, poolStatus: 'empty' as const };

  it('hides the card in a self-hosted build with no cloud machine', () => {
    expect(shouldShowCloudMachineCard(noCloudMachine)).toBe(false);
  });

  it('keeps the card when business features are enabled and the pool has no cloud machine', () => {
    visibility.enabled = true;

    expect(shouldShowCloudMachineCard(noCloudMachine)).toBe(true);
  });

  it('keeps the existing pool-status and cloud-machine behavior when enabled', () => {
    visibility.enabled = true;

    expect(shouldShowCloudMachineCard({ hasCloudMachine: true, poolStatus: 'devices' })).toBe(
      false,
    );
    expect(shouldShowCloudMachineCard({ hasCloudMachine: false, poolStatus: 'loading' })).toBe(
      false,
    );
    expect(shouldShowCloudMachineCard({ hasCloudMachine: false, poolStatus: 'error' })).toBe(false);
  });
});
