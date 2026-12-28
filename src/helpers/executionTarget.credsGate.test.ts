import type { ExecutionPlan } from '@lobechat/types';
import { describe, expect, it } from 'vitest';

import { isCredsExecutionCapable } from './executionTarget';

const sandbox: ExecutionPlan = { kind: 'sandbox', target: 'sandbox' };
const none: ExecutionPlan = { kind: 'none', target: 'none' };
const device = (target: 'auto' | 'device' | 'local', deviceId = 'device-1'): ExecutionPlan => ({
  deviceId,
  kind: 'device',
  target,
});
const wakeable: ExecutionPlan = {
  deviceId: 'managed-1',
  kind: 'device-wakeable',
  target: 'device',
};
const unrouted = (target: 'auto' | 'device' | 'local'): ExecutionPlan => ({
  kind: 'device-unrouted',
  reason: 'no-bound-device',
  target,
});

describe('isCredsExecutionCapable', () => {
  describe('cloud sandbox', () => {
    it('allows the sandbox plan only on a Market deployment', () => {
      expect(
        isCredsExecutionCapable({ executionPlan: sandbox, sandboxProviderKind: 'market' }),
      ).toBe(true);
      expect(
        isCredsExecutionCapable({ executionPlan: sandbox, sandboxProviderKind: 'onlyboxes' }),
      ).toBe(false);
      expect(
        isCredsExecutionCapable({ executionPlan: sandbox, sandboxProviderKind: undefined }),
      ).toBe(false);
    });

    it('requires the Market sandbox to be available for the user', () => {
      expect(
        isCredsExecutionCapable({
          executionPlan: sandbox,
          sandboxAvailableForUser: false,
          sandboxProviderKind: 'market',
        }),
      ).toBe(false);
      expect(
        isCredsExecutionCapable({
          executionPlan: sandbox,
          sandboxAvailableForUser: true,
          sandboxProviderKind: 'market',
        }),
      ).toBe(true);
    });

    it('allows a device-unrouted run to degrade to a Market sandbox only', () => {
      for (const plan of [unrouted('device'), unrouted('auto'), unrouted('local')]) {
        expect(
          isCredsExecutionCapable({ executionPlan: plan, sandboxProviderKind: 'market' }),
        ).toBe(true);
        expect(
          isCredsExecutionCapable({ executionPlan: plan, sandboxProviderKind: 'onlyboxes' }),
        ).toBe(false);
      }
    });

    it('allows auto mode on a Market sandbox even when a self-connected device is routed', () => {
      const plan = device('auto');
      expect(
        isCredsExecutionCapable({
          activeDeviceId: 'device-1',
          deviceManaged: false,
          executionPlan: plan,
          sandboxProviderKind: 'market',
        }),
      ).toBe(true);
      expect(
        isCredsExecutionCapable({
          activeDeviceId: 'device-1',
          deviceManaged: false,
          executionPlan: plan,
          sandboxProviderKind: 'onlyboxes',
        }),
      ).toBe(false);
    });

    it('does not count auto + managed device as a managed-device target', () => {
      const plan = device('auto');
      expect(
        isCredsExecutionCapable({
          activeDeviceId: 'device-1',
          deviceManaged: true,
          executionPlan: plan,
          sandboxProviderKind: 'onlyboxes',
        }),
      ).toBe(false);
      expect(
        isCredsExecutionCapable({
          activeDeviceId: 'device-1',
          deviceManaged: true,
          executionPlan: plan,
          sandboxProviderKind: 'market',
        }),
      ).toBe(true);
    });
  });

  describe('managed cloud device', () => {
    it('allows a managed device targeted as device regardless of sandbox provider', () => {
      for (const sandboxProviderKind of ['market', 'onlyboxes', undefined]) {
        expect(
          isCredsExecutionCapable({
            activeDeviceId: 'device-1',
            deviceManaged: true,
            executionPlan: device('device'),
            sandboxProviderKind,
          }),
        ).toBe(true);
      }
    });

    it('does not gate a managed device on Market sandbox availability', () => {
      expect(
        isCredsExecutionCapable({
          activeDeviceId: 'device-1',
          deviceManaged: true,
          executionPlan: device('device'),
          sandboxAvailableForUser: false,
          sandboxProviderKind: 'market',
        }),
      ).toBe(true);
    });

    it('treats device-wakeable as a managed device', () => {
      for (const sandboxProviderKind of ['market', 'onlyboxes', undefined]) {
        expect(isCredsExecutionCapable({ executionPlan: wakeable, sandboxProviderKind })).toBe(
          true,
        );
      }
    });
  });

  describe('everything else is disabled', () => {
    it('rejects self-connected devices on every target', () => {
      for (const target of ['device', 'local'] as const) {
        for (const sandboxProviderKind of ['market', 'onlyboxes', undefined]) {
          expect(
            isCredsExecutionCapable({
              activeDeviceId: 'device-1',
              deviceManaged: false,
              executionPlan: device(target),
              sandboxProviderKind,
            }),
          ).toBe(false);
        }
      }
    });

    it('rejects a none plan even on a Market deployment', () => {
      expect(isCredsExecutionCapable({ executionPlan: none, sandboxProviderKind: 'market' })).toBe(
        false,
      );
    });
  });
});
