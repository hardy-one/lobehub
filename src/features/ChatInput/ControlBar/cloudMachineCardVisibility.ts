import { ENABLE_BUSINESS_FEATURES } from '@lobechat/business-const';

/**
 * Whether the "enable cloud machine" recommendation belongs in the execution
 * environment menu. A deployment without business features has no cloud
 * machine service, so the card would only lead to a dead-end settings page.
 */
export const shouldShowCloudMachineCard = ({
  hasCloudMachine,
  poolStatus,
}: {
  hasCloudMachine: boolean;
  poolStatus: 'devices' | 'empty' | 'error' | 'loading';
}) =>
  ENABLE_BUSINESS_FEATURES &&
  !hasCloudMachine &&
  poolStatus !== 'loading' &&
  poolStatus !== 'error';
