import { describe, expect, it, vi } from 'vitest';

import { shouldShowCloudMachineCard } from '../cloudMachineCardVisibility';

const state = vi.hoisted(() => ({ enableBusinessFeatures: false }));

vi.mock('@lobechat/business-const', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  get ENABLE_BUSINESS_FEATURES() {
    return state.enableBusinessFeatures;
  },
}));

describe('HeteroDeviceSwitcher cloud machine card visibility', () => {
  const emptyPool = { hasCloudMachine: false, poolStatus: 'empty' as const };

  it('does not render the cloud machine card when business features are disabled', () => {
    expect(shouldShowCloudMachineCard(emptyPool)).toBe(false);
  });

  it('renders the cloud machine card when business features are enabled', () => {
    state.enableBusinessFeatures = true;

    expect(shouldShowCloudMachineCard(emptyPool)).toBe(true);
  });
});
